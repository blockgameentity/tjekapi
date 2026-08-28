"""Small JSON-lines adapter around PaddleOCR's Python API.

The Go package embeds this file and runs it as a long-lived subprocess. Keep
stdout reserved for the protocol. PaddleOCR's diagnostic output is redirected
to stderr so it cannot corrupt a response line.
"""

import argparse
import contextlib
import json
import sys
import traceback


def _materialize(value):
    """Turn PaddleX/PaddleOCR result wrappers into ordinary Python values."""
    if isinstance(value, str):
        try:
            return json.loads(value)
        except (TypeError, ValueError):
            return value

    for attribute in ("json", "to_json"):
        try:
            candidate = getattr(value, attribute)
        except (AttributeError, TypeError):
            continue
        try:
            candidate = candidate() if callable(candidate) else candidate
        except Exception:
            continue
        if candidate is not value:
            return _materialize(candidate)

    if hasattr(value, "tolist"):
        try:
            return value.tolist()
        except Exception:
            pass
    return value


def _field(value, name):
    value = _materialize(value)
    if isinstance(value, dict) and name in value:
        return value[name]
    try:
        return value[name]
    except (KeyError, IndexError, TypeError):
        pass
    try:
        return getattr(value, name)
    except (AttributeError, TypeError):
        return None


def _text_values(value):
    value = _materialize(value)
    if value is None:
        return []
    if isinstance(value, str):
        return [value]
    if isinstance(value, (list, tuple)):
        return [str(item) for item in value if item is not None]
    return [str(value)]


def _extract_texts(value):
    """Extract recognized text from PaddleOCR 3.x and 2.x result shapes."""
    value = _materialize(value)

    for name in ("res", "ocr_res"):
        nested = _field(value, name)
        if nested is not None:
            texts = _extract_texts(nested)
            if texts:
                return texts

    for name in ("rec_texts", "rec_text", "texts", "text"):
        field = _field(value, name)
        if field is not None:
            texts = _text_values(field)
            if texts:
                return texts

    if isinstance(value, (list, tuple)):
        # PaddleOCR 2.x uses [box, (text, score)] for each recognized line.
        if len(value) >= 2 and isinstance(value[1], (list, tuple)) and value[1]:
            candidate = value[1][0]
            if isinstance(candidate, str):
                return [candidate]

        texts = []
        for item in value:
            texts.extend(_extract_texts(item))
        return texts

    return []


def _create_pipeline(arguments):
    from paddleocr import PaddleOCR

    options = {
        "lang": arguments.lang,
        "engine": arguments.engine,
        "use_doc_orientation_classify": False,
        "use_doc_unwarping": False,
        "use_textline_orientation": False,
    }
    if arguments.device:
        options["device"] = arguments.device
    return PaddleOCR(**options)


def _predict(pipeline, image_path):
    if hasattr(pipeline, "predict"):
        result = pipeline.predict(image_path)
    else:
        # Compatibility fallback for PaddleOCR 2.x installations.
        result = pipeline.ocr(image_path, cls=False)
    if not isinstance(result, (list, tuple)):
        result = list(result)
    return "\n".join(_extract_texts(result))


def _emit(payload):
    print(json.dumps(payload, ensure_ascii=False), flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--lang", default="da")
    parser.add_argument("--engine", default="paddle")
    parser.add_argument("--device", default="cpu")
    arguments = parser.parse_args()

    # Model initialization can be noisy. Keep all non-protocol output off
    # stdout, which the Go side reads as JSON lines.
    with contextlib.redirect_stdout(sys.stderr):
        pipeline = _create_pipeline(arguments)
    _emit({"ready": True})

    for raw_request in sys.stdin:
        if not raw_request.strip():
            continue
        try:
            request = json.loads(raw_request)
            image_path = request.get("image_path", "")
            if not image_path:
                raise ValueError("image_path is required")
            with contextlib.redirect_stdout(sys.stderr):
                text = _predict(pipeline, image_path)
            _emit({"ok": True, "text": text})
        except Exception as error:
            print("PaddleOCR request failed:", file=sys.stderr)
            traceback.print_exc(file=sys.stderr)
            _emit({"ok": False, "error": f"{type(error).__name__}: {error}"})


if __name__ == "__main__":
    main()
