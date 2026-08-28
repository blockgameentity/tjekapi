package pdf

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	_ "embed"
)

const (
	defaultPaddleOCRPython     = "python"
	defaultPaddleOCRLanguage   = "da"
	defaultPaddleOCREngine     = "paddle"
	defaultPaddleOCRDevice     = "cpu"
	paddleOCRWorkerLogBytes    = 32 * 1024
	paddleOCRWorkerMaxLine     = 8 * 1024 * 1024
	paddleOCRWorkerStopTimeout = 5 * time.Second
)

//go:embed paddleocr_worker.py
var paddleOCRWorkerScript []byte

// PaddleOCROption customizes a PaddleOCRReader.
type PaddleOCROption func(*PaddleOCRReader)

// PaddleOCRReader implements OCRReader by keeping one PaddleOCR Python worker
// alive and exchanging newline-delimited JSON requests with it. Keeping the
// worker alive avoids loading the PaddleOCR models for every image.
//
// PaddleOCR itself is installed separately in a Python environment. The
// reader defaults to invoking "python" with the Danish language model, the
// Paddle inference engine, and CPU execution. It can be configured with
// WithPaddleOCRPython when another interpreter is required.
type PaddleOCRReader struct {
	pythonCommand string
	pythonArgs    []string
	language      string
	engine        string
	device        string

	mu     sync.Mutex
	closed bool

	command    *exec.Cmd
	stdin      io.WriteCloser
	stdout     *bufio.Reader
	stderr     *paddleOCRLogBuffer
	scriptPath string
}

// NewPaddleOCRReader creates a PaddleOCR-backed OCR reader.
//
// Construction is intentionally lazy. Python, PaddlePaddle, and the model
// files are checked and loaded on the first Text call, so applications that
// keep OCR optional do not need the Python runtime merely to create a PDF
// processor.
func NewPaddleOCRReader(options ...PaddleOCROption) *PaddleOCRReader {
	pythonCommand := strings.TrimSpace(os.Getenv("PADDLEOCR_PYTHON"))
	if pythonCommand == "" {
		pythonCommand = defaultPaddleOCRPython
	}

	reader := &PaddleOCRReader{
		pythonCommand: pythonCommand,
		language:      defaultPaddleOCRLanguage,
		engine:        defaultPaddleOCREngine,
		device:        defaultPaddleOCRDevice,
	}
	for _, option := range options {
		if option != nil {
			option(reader)
		}
	}
	if strings.TrimSpace(reader.pythonCommand) == "" {
		reader.pythonCommand = defaultPaddleOCRPython
	}
	if strings.TrimSpace(reader.language) == "" {
		reader.language = defaultPaddleOCRLanguage
	}
	if strings.TrimSpace(reader.engine) == "" {
		reader.engine = defaultPaddleOCREngine
	}
	if strings.TrimSpace(reader.device) == "" {
		reader.device = defaultPaddleOCRDevice
	}
	return reader
}

// WithPaddleOCRPython sets the Python executable and optional leading
// arguments used to start the worker. For example, Windows users can use
// WithPaddleOCRPython("py", "-3") when the Python launcher is required.
func WithPaddleOCRPython(command string, args ...string) PaddleOCROption {
	return func(reader *PaddleOCRReader) {
		reader.pythonCommand = strings.TrimSpace(command)
		reader.pythonArgs = append([]string(nil), args...)
	}
}

// WithPaddleOCRLanguage sets the PaddleOCR language/model family. The default
// is "da", which matches the Danish catalog text and its Latin-script pack
// sizes.
// See PaddleOCR's language list for other values.
func WithPaddleOCRLanguage(language string) PaddleOCROption {
	return func(reader *PaddleOCRReader) {
		reader.language = strings.TrimSpace(language)
	}
}

// WithPaddleOCREngine selects PaddleOCR's inference engine, such as "paddle"
// or "transformers".
func WithPaddleOCREngine(engine string) PaddleOCROption {
	return func(reader *PaddleOCRReader) {
		reader.engine = strings.TrimSpace(engine)
	}
}

// WithPaddleOCRDevice selects the PaddleOCR device, for example "cpu" or a
// configured GPU device. The default is "cpu".
func WithPaddleOCRDevice(device string) PaddleOCROption {
	return func(reader *PaddleOCRReader) {
		reader.device = strings.TrimSpace(device)
	}
}

// Text recognizes text in imagePath using PaddleOCR.
func (reader *PaddleOCRReader) Text(imagePath string) (string, error) {
	if reader == nil {
		return "", errors.New("PaddleOCR reader is nil")
	}
	if imagePath == "" {
		return "", errors.New("PaddleOCR image path is empty")
	}

	reader.mu.Lock()
	defer reader.mu.Unlock()

	if reader.closed {
		return "", errors.New("PaddleOCR reader is closed")
	}
	if err := reader.ensureStartedLocked(); err != nil {
		return "", err
	}

	request := paddleOCRRequest{ImagePath: imagePath}
	if err := json.NewEncoder(reader.stdin).Encode(request); err != nil {
		stderr := reader.stderr
		workerErr := reader.resetProcessLocked()
		return "", workerFailure("write PaddleOCR request", err, workerErr, stderr)
	}

	line, err := readPaddleOCRLine(reader.stdout)
	if err != nil {
		stderr := reader.stderr
		workerErr := reader.resetProcessLocked()
		return "", workerFailure("read PaddleOCR response", err, workerErr, stderr)
	}

	var response paddleOCRResponse
	if err := json.Unmarshal(bytes.TrimSpace(line), &response); err != nil {
		stderr := reader.stderr
		workerErr := reader.resetProcessLocked()
		return "", workerFailure("decode PaddleOCR response", err, workerErr, stderr)
	}
	if !response.OK {
		if response.Error == "" {
			return "", errors.New("PaddleOCR worker returned an unsuccessful response")
		}
		return "", fmt.Errorf("PaddleOCR worker: %s", response.Error)
	}
	return response.Text, nil
}

// Close stops the worker process and releases its temporary worker script.
// It is safe to call Close more than once.
func (reader *PaddleOCRReader) Close() error {
	if reader == nil {
		return nil
	}

	reader.mu.Lock()
	defer reader.mu.Unlock()
	if reader.closed {
		return nil
	}
	reader.closed = true
	return reader.resetProcessLocked()
}

func (reader *PaddleOCRReader) ensureStartedLocked() error {
	if reader.command != nil {
		return nil
	}

	script, err := os.CreateTemp("", "tjekapi-paddleocr-*.py")
	if err != nil {
		return fmt.Errorf("create PaddleOCR worker script: %w", err)
	}
	scriptPath := script.Name()
	if _, err := script.Write(paddleOCRWorkerScript); err != nil {
		_ = script.Close()
		_ = os.Remove(scriptPath)
		return fmt.Errorf("write PaddleOCR worker script: %w", err)
	}
	if err := script.Close(); err != nil {
		_ = os.Remove(scriptPath)
		return fmt.Errorf("close PaddleOCR worker script: %w", err)
	}

	args := append([]string(nil), reader.pythonArgs...)
	args = append(args, "-u", scriptPath, "--lang", reader.language, "--engine", reader.engine)
	if reader.device != "" {
		args = append(args, "--device", reader.device)
	}

	command := exec.Command(reader.pythonCommand, args...)
	stderr := &paddleOCRLogBuffer{maxBytes: paddleOCRWorkerLogBytes}
	command.Stderr = stderr
	stdin, err := command.StdinPipe()
	if err != nil {
		_ = os.Remove(scriptPath)
		return fmt.Errorf("create PaddleOCR worker stdin: %w", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		_ = os.Remove(scriptPath)
		return fmt.Errorf("create PaddleOCR worker stdout: %w", err)
	}
	if err := command.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = os.Remove(scriptPath)
		return workerFailure("start PaddleOCR worker", err, nil, stderr)
	}

	reader.command = command
	reader.stdin = stdin
	reader.stdout = bufio.NewReader(stdout)
	reader.stderr = stderr
	reader.scriptPath = scriptPath

	line, err := readPaddleOCRLine(reader.stdout)
	if err != nil {
		stderr := reader.stderr
		workerErr := reader.resetProcessLocked()
		return workerFailure("initialize PaddleOCR worker", err, workerErr, stderr)
	}
	var ready paddleOCRResponse
	if err := json.Unmarshal(bytes.TrimSpace(line), &ready); err != nil {
		stderr := reader.stderr
		workerErr := reader.resetProcessLocked()
		return workerFailure("decode PaddleOCR worker readiness", err, workerErr, stderr)
	}
	if !ready.Ready {
		stderr := reader.stderr
		workerErr := reader.resetProcessLocked()
		if ready.Error == "" {
			return workerFailure("initialize PaddleOCR worker", errors.New("worker did not report readiness"), workerErr, stderr)
		}
		return workerFailure("initialize PaddleOCR worker", errors.New(ready.Error), workerErr, stderr)
	}
	return nil
}

func (reader *PaddleOCRReader) resetProcessLocked() error {
	command := reader.command
	stdin := reader.stdin
	scriptPath := reader.scriptPath

	reader.command = nil
	reader.stdin = nil
	reader.stdout = nil
	reader.stderr = nil
	reader.scriptPath = ""

	if stdin != nil {
		_ = stdin.Close()
	}

	var waitErr error
	if command != nil {
		done := make(chan error, 1)
		go func() {
			done <- command.Wait()
		}()

		timer := time.NewTimer(paddleOCRWorkerStopTimeout)
		select {
		case waitErr = <-done:
			if waitErr != nil {
				var exitErr *exec.ExitError
				if errors.As(waitErr, &exitErr) && exitErr.ExitCode() == 0 {
					waitErr = nil
				}
			}
		case <-timer.C:
			if command.Process != nil {
				_ = command.Process.Kill()
			}
			waitErr = <-done
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
	if scriptPath != "" {
		_ = os.Remove(scriptPath)
	}
	return waitErr
}

func workerFailure(operation string, err, waitErr error, stderr *paddleOCRLogBuffer) error {
	if waitErr != nil {
		err = fmt.Errorf("%w; worker exit: %v", err, waitErr)
	}
	if stderr != nil {
		if logText := stderr.String(); logText != "" {
			err = fmt.Errorf("%w; worker stderr: %s", err, logText)
		}
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func readPaddleOCRLine(reader *bufio.Reader) ([]byte, error) {
	line := make([]byte, 0, 256)
	for {
		fragment, isPrefix, err := reader.ReadLine()
		if err != nil {
			return nil, err
		}
		if len(line)+len(fragment) > paddleOCRWorkerMaxLine {
			return nil, fmt.Errorf("PaddleOCR worker response exceeds %d bytes", paddleOCRWorkerMaxLine)
		}
		line = append(line, fragment...)
		if !isPrefix {
			return line, nil
		}
	}
}

type paddleOCRRequest struct {
	ImagePath string `json:"image_path"`
}

type paddleOCRResponse struct {
	Ready bool   `json:"ready"`
	OK    bool   `json:"ok"`
	Text  string `json:"text"`
	Error string `json:"error"`
}

type paddleOCRLogBuffer struct {
	mu       sync.Mutex
	data     []byte
	maxBytes int
}

func (buffer *paddleOCRLogBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()

	buffer.data = append(buffer.data, data...)
	if len(buffer.data) > buffer.maxBytes {
		buffer.data = append([]byte("... "), buffer.data[len(buffer.data)-buffer.maxBytes:]...)
	}
	return len(data), nil
}

func (buffer *paddleOCRLogBuffer) String() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return strings.TrimSpace(string(buffer.data))
}
