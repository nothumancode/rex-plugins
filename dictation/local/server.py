"""Local speech-to-text for rex-dictate.

Serves the OpenAI transcription API on 127.0.0.1, so rex-dictate talks to it
the same way it talks to OpenAI:

    POST /v1/audio/transcriptions   multipart: file, model?, language?, prompt?
    GET  /health

rex-dictate starts it with `uv run --with <package> server.py --backend B`:

    mlx             Apple silicon: parakeet-mlx for Parakeet, else mlx-whisper
    onnx            anywhere: Parakeet on ONNX Runtime, with onnx-asr
    faster-whisper  anywhere: Whisper on CTranslate2, on CPU or CUDA

The model loads once and stays in memory until the server has been idle
for --idle-minutes.
"""

import argparse
import concurrent.futures
import email.parser
import email.policy
import io
import json
import os
import sys
import tempfile
import threading
import time
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import numpy as np

ARGS = None
MODEL = None
READY = threading.Event()
LOAD_ERROR = None
# MLX keeps its streams per thread, so the model loads and runs on one
# worker thread, which also serializes requests (for every backend).
WORKER = concurrent.futures.ThreadPoolExecutor(max_workers=1)
BUSY = 0
LAST_USED = time.monotonic()


def log(*parts):
    print(time.strftime("%H:%M:%S"), *parts, file=sys.stderr, flush=True)


def is_parakeet(name):
    return "parakeet" in name.lower()


def read_wav(data):
    """Returns 16 kHz mono float32 samples from a 16-bit PCM WAV file."""
    with wave.open(io.BytesIO(data)) as w:
        channels, width, rate = w.getnchannels(), w.getsampwidth(), w.getframerate()
        frames = w.readframes(w.getnframes())
    if width != 2:
        raise ValueError("only 16-bit PCM WAV is supported")
    samples = np.frombuffer(frames, dtype="<i2").astype(np.float32) / 32768.0
    if channels > 1:
        samples = samples.reshape(-1, channels).mean(axis=1)
    if rate != 16000:
        n = int(len(samples) * 16000 / rate)
        samples = np.interp(np.linspace(0, len(samples) - 1, n), np.arange(len(samples)), samples).astype(np.float32)
    return samples


def load_model():
    global MODEL, LOAD_ERROR
    name = ARGS.model
    started = time.monotonic()
    try:
        if ARGS.backend == "onnx":
            import onnx_asr

            MODEL = onnx_asr.load_model(name, quantization=ARGS.quantization or None)
        elif ARGS.backend == "faster-whisper":
            import ctranslate2
            from faster_whisper import WhisperModel

            cuda = ctranslate2.get_cuda_device_count() > 0
            MODEL = WhisperModel(name, device="cuda" if cuda else "cpu", compute_type="float16" if cuda else "int8")
        elif is_parakeet(name):
            from parakeet_mlx import from_pretrained

            MODEL = from_pretrained(name)
        else:
            import mlx_whisper  # noqa: F401  (the model loads on first use)

            MODEL = name
        # One short run compiles the kernels, so the first dictation is fast.
        transcribe(np.zeros(16000, dtype=np.float32), None, None)
        log(f"loaded {name} in {time.monotonic() - started:.1f}s")
    except Exception as e:
        LOAD_ERROR = f"cannot load {name}: {e}"
        log(LOAD_ERROR)
    finally:
        READY.set()


def transcribe(samples, language, prompt):
    if ARGS.backend == "onnx":
        return MODEL.recognize(samples, sample_rate=16000).strip()
    if ARGS.backend == "faster-whisper":
        segments, _ = MODEL.transcribe(
            samples, language=language or None, initial_prompt=prompt or None, condition_on_previous_text=False
        )
        return "".join(s.text for s in segments).strip()
    if is_parakeet(ARGS.model):
        import mlx.core as mx
        from parakeet_mlx.audio import get_logmel

        seconds = len(samples) / 16000
        if seconds > 120:
            # Long audio goes through the library's own chunking, which
            # reads a file.
            with tempfile.NamedTemporaryFile(suffix=".wav") as f:
                with wave.open(f.name, "wb") as w:
                    w.setnchannels(1)
                    w.setsampwidth(2)
                    w.setframerate(16000)
                    w.writeframes((np.clip(samples, -1, 1) * 32767).astype("<i2").tobytes())
                return MODEL.transcribe(f.name, chunk_duration=120, overlap_duration=15).text.strip()
        audio = mx.array(samples.astype(np.float32))
        mel = get_logmel(audio, MODEL.preprocessor_config)
        return MODEL.generate(mel)[0].text.strip()

    import mlx_whisper

    result = mlx_whisper.transcribe(
        samples,
        path_or_hf_repo=MODEL,
        language=language or None,
        initial_prompt=prompt or None,
        condition_on_previous_text=False,
        verbose=None,
    )
    return result["text"].strip()


def parse_multipart(content_type, body):
    msg = email.parser.BytesParser(policy=email.policy.HTTP).parsebytes(
        b"Content-Type: " + content_type.encode() + b"\r\n\r\n" + body
    )
    fields, file = {}, None
    for part in msg.iter_parts():
        name = part.get_param("name", header="content-disposition")
        if part.get_filename() is not None:
            file = part.get_payload(decode=True)
        elif name:
            fields[name] = part.get_payload(decode=True).decode("utf-8", "replace")
    return fields, file


class Handler(BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):
        pass

    def reply(self, code, obj):
        data = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path.rstrip("/") in ("/health", "/v1/health"):
            self.reply(200, {"ok": LOAD_ERROR is None, "model": ARGS.model, "backend": ARGS.backend, "ready": READY.is_set() and LOAD_ERROR is None, "error": LOAD_ERROR})
        elif self.path.rstrip("/") == "/v1/models":
            self.reply(200, {"object": "list", "data": [{"id": ARGS.model, "object": "model"}]})
        else:
            self.reply(404, {"error": {"message": "not found"}})

    def do_POST(self):
        global LAST_USED, BUSY
        if self.path.rstrip("/") != "/v1/audio/transcriptions":
            self.reply(404, {"error": {"message": "not found"}})
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            fields, data = parse_multipart(self.headers.get("Content-Type", ""), self.rfile.read(length))
            if not data:
                raise ValueError("no file in the request")
            samples = read_wav(data)
            if not READY.wait(900):
                raise RuntimeError(f"{ARGS.model} is still loading")
            if LOAD_ERROR:
                raise RuntimeError(LOAD_ERROR)
            started = time.monotonic()
            BUSY += 1
            try:
                text = WORKER.submit(transcribe, samples, fields.get("language"), fields.get("prompt")).result()
            finally:
                BUSY -= 1
                LAST_USED = time.monotonic()
            log(f"{len(samples) / 16000:.1f}s of audio in {time.monotonic() - started:.2f}s")
            self.reply(200, {"text": text})
        except Exception as e:  # report every failure to the client as JSON
            log("error:", repr(e))
            self.reply(400, {"error": {"message": str(e)}})


def idle_watch(server):
    while True:
        time.sleep(30)
        if ARGS.idle_minutes > 0 and BUSY == 0 and time.monotonic() - LAST_USED > ARGS.idle_minutes * 60:
            log("idle, exiting")
            server.shutdown()
            return


def main():
    global ARGS
    p = argparse.ArgumentParser()
    p.add_argument("--model", required=True)
    p.add_argument("--host", default="127.0.0.1")
    p.add_argument("--port", type=int, default=8765)
    p.add_argument("--idle-minutes", type=float, default=30)
    p.add_argument("--backend", choices=["mlx", "onnx", "faster-whisper"], default="mlx")
    p.add_argument("--quantization", default="int8", help="for onnx: int8, or empty for full precision")
    ARGS = p.parse_args()
    server = ThreadingHTTPServer((ARGS.host, ARGS.port), Handler)
    log(f"listening on http://{ARGS.host}:{ARGS.port}, pid {os.getpid()}, loading {ARGS.model} with {ARGS.backend}")
    WORKER.submit(load_model)
    threading.Thread(target=idle_watch, args=(server,), daemon=True).start()
    server.serve_forever()


if __name__ == "__main__":
    main()
