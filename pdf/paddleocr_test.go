package pdf

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewPaddleOCRReaderAppliesOptions(t *testing.T) {
	reader := NewPaddleOCRReader(
		WithPaddleOCRPython("py", "-3"),
		WithPaddleOCRLanguage("da"),
		WithPaddleOCREngine("transformers"),
		WithPaddleOCRDevice("gpu:0"),
	)
	defer reader.Close()

	if reader.pythonCommand != "py" {
		t.Fatalf("python command = %q, want py", reader.pythonCommand)
	}
	if len(reader.pythonArgs) != 1 || reader.pythonArgs[0] != "-3" {
		t.Fatalf("python args = %#v, want [-3]", reader.pythonArgs)
	}
	if reader.language != "da" {
		t.Fatalf("language = %q, want da", reader.language)
	}
	if reader.engine != "transformers" {
		t.Fatalf("engine = %q, want transformers", reader.engine)
	}
	if reader.device != "gpu:0" {
		t.Fatalf("device = %q, want gpu:0", reader.device)
	}
}

func TestNewPaddleOCRReaderUsesDanishCPUDefaults(t *testing.T) {
	reader := NewPaddleOCRReader()
	defer reader.Close()

	if reader.language != "da" {
		t.Fatalf("language = %q, want da", reader.language)
	}
	if reader.engine != "paddle" {
		t.Fatalf("engine = %q, want paddle", reader.engine)
	}
	if reader.device != "cpu" {
		t.Fatalf("device = %q, want cpu", reader.device)
	}
}

func TestPaddleOCRReaderRejectsInvalidUseWithoutStartingPython(t *testing.T) {
	var reader *PaddleOCRReader
	if _, err := reader.Text("image.png"); err == nil || !strings.Contains(err.Error(), "nil") {
		t.Fatalf("nil reader error = %v, want nil-reader error", err)
	}

	reader = NewPaddleOCRReader(WithPaddleOCRPython("definitely-not-a-python-command"))
	if _, err := reader.Text(""); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty path error = %v, want empty-path error", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := reader.Text("image.png"); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("closed reader error = %v, want closed-reader error", err)
	}
}

func TestPaddleOCRReaderUsesPersistentJSONWorker(t *testing.T) {
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skipf("Python is not installed: %v", err)
	}

	fakeModule := `
class Result:
    @property
    def json(self):
        return {"res": {"rec_texts": ["Carlsberg", "18 x 33 cl"]}}

class PaddleOCR:
    def __init__(self, **kwargs):
        assert kwargs.get("lang") == "da"
        assert kwargs.get("engine") == "paddle"
        assert kwargs.get("device") == "cpu"
        print("initialization diagnostic")

    def predict(self, image_path):
        print("prediction diagnostic")
        return [Result()]
`
	fakeModuleDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeModuleDir, "paddleocr.py"), []byte(fakeModule), 0o644); err != nil {
		t.Fatalf("write fake PaddleOCR module: %v", err)
	}
	t.Setenv("PYTHONPATH", fakeModuleDir+string(os.PathListSeparator)+os.Getenv("PYTHONPATH"))

	reader := NewPaddleOCRReader(WithPaddleOCRPython(python))
	text, err := reader.Text("deal.png")
	if err != nil {
		t.Fatalf("Text() error = %v", err)
	}
	if text != "Carlsberg\n18 x 33 cl" {
		t.Fatalf("Text() = %q, want catalog text", text)
	}
	if reader.command == nil {
		t.Fatal("reader did not keep the worker alive after Text()")
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if reader.command != nil || reader.scriptPath != "" {
		t.Fatal("Close() did not release the worker process and script")
	}
}

func TestReadPaddleOCRLineHandlesSplitAndRejectsOversizeResponses(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("first\nsecond\n"))
	line, err := readPaddleOCRLine(reader)
	if err != nil {
		t.Fatalf("read first line: %v", err)
	}
	if string(line) != "first" {
		t.Fatalf("first line = %q, want first", line)
	}

	reader = bufio.NewReader(strings.NewReader(strings.Repeat("x", paddleOCRWorkerMaxLine+1) + "\n"))
	if _, err := readPaddleOCRLine(reader); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversize line error = %v, want size error", err)
	}
}

func TestPaddleOCRLogBufferKeepsRecentOutput(t *testing.T) {
	buffer := &paddleOCRLogBuffer{maxBytes: 5}
	if _, err := buffer.Write([]byte("123456789")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if got := buffer.String(); got != "... 56789" {
		t.Fatalf("buffer = %q, want ... 56789", got)
	}
}

func TestProcessorCloseClosesClosableOCRReader(t *testing.T) {
	reader := &closableOCRReader{}
	processor := NewProcessor(WithOCRReader(reader))
	if err := processor.Close(); err != nil {
		t.Fatalf("Processor.Close() error = %v", err)
	}
	if !reader.closed {
		t.Fatal("Processor.Close() did not close OCR reader")
	}
}

type closableOCRReader struct {
	closed bool
}

func (reader *closableOCRReader) Text(string) (string, error) {
	if reader.closed {
		return "", errors.New("closed")
	}
	return "", nil
}

func (reader *closableOCRReader) Close() error {
	reader.closed = true
	return nil
}
