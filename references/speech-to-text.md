# Speech to text

Providers and models the dictation plugin (`dictation/`) can use, and what was
learned testing them (December 2026).

## Cloud

- OpenAI transcription API (`POST /v1/audio/transcriptions`, multipart) - https://developers.openai.com/api/docs/guides/speech-to-text
  - `gpt-transcribe` (July 2026) is the newest file model - https://developers.openai.com/api/docs/models/gpt-transcribe
    - It takes context fields: `prompt` (free-form description of the recording), `keywords[]` (literal terms) and `languages[]` (replaces the single `language`) - https://developers.openai.com/cookbook/examples/migrating_from_whisper_to_gpt_transcribe
    - A keyword with a line break, `<` or `>` makes the API reject the whole request.
    - In tests, keywords fixed "Thomas" to "Tomas". It also kept a spoken "Email mode" at the start, without needing the mode names in the prompt.
    - On one clip it heard "client" as "cloud" each time, where `gpt-4o-mini-transcribe` got it right.
    - It takes about 0.5 to 1.4 s for 4 to 15 s of speech. It costs $0.0045 a minute.
  - `gpt-live-transcribe` streams over WebSocket or WebRTC only: `/v1/audio/transcriptions` answers 404 for it - https://developers.openai.com/api/docs/models/gpt-live-transcribe
  - With the older models (`gpt-4o-mini-transcribe`, `whisper-1`), the `prompt` reads as earlier speech. A bare word list there made them drop a spoken "email mode" at the start; naming the modes in the prompt ("Modes: email mode, …") fixed it.
- OpenRouter serves the same multipart endpoint, with models such as `openai/gpt-transcribe`.
  - `openai/gpt-transcribe` worked there, but wrote "Thomas" despite the keyword, so OpenRouter may not pass `keywords[]` on.
  - The regional hosts (`eu.openrouter.ai`) need a Business plan; use `https://openrouter.ai/api/v1`.
- Vercel AI Gateway lists `openai/gpt-transcribe` and `openai/gpt-live-transcribe`.
  - It transcribes on its own endpoint, not `/v1/audio/transcriptions`: `POST https://ai-gateway.vercel.sh/v4/ai/transcription-model`, with the model in the `ai-model-id` header and base64 audio in JSON - https://vercel.com/docs/ai-gateway/modalities/speech-to-text
  - Its chat completions endpoint rejects `input_audio` - https://vercel.com/docs/ai-gateway/inputs-and-tools/audio-input

## Cleanup models

- `gpt-6.2-sol` (November 2026) accepts `reasoning_effort` low, medium, high and xhigh. It refuses "none" with a 400 that lists the supported values.
  - At "low", a cleanup takes about 1.2 to 2 s.
  - It is available on OpenRouter and Vercel as `openai/gpt-6.2-sol`.
- `gpt-5.4-mini` with `reasoning_effort: none` takes about 0.6 s.

## Local

- parakeet-mlx (NVIDIA Parakeet on MLX), for Apple silicon - https://github.com/senstella/parakeet-mlx
  - `mlx-community/parakeet-tdt-0.6b-v3`: 25 European languages, about 0.1 s for 15 s of speech on an M3 Ultra, about 1.2 GB.
  - Feed `get_logmel` float32 samples: it views the STFT through the input dtype, so bfloat16 input fails with a matmul shape error.
  - MLX streams are per thread: load and run the model on one thread.
  - No prompt or vocabulary biasing; the cleanup model fixes spellings instead.
- onnx-asr, for Parakeet anywhere else (Linux, Windows, Intel Macs) - https://github.com/istupakov/onnx-asr
  - Install it as `onnx-asr[cpu,hub]`. `load_model("nemo-parakeet-tdt-0.6b-v3", quantization="int8")` fetches about 650 MB.
  - `recognize(float32_array, sample_rate=16000)` takes 0.4 s for 15 s of speech on an M3 Ultra's CPU, after a 0.9 s first run.
- faster-whisper (CTranslate2) for Whisper models on CPU or CUDA - https://github.com/SYSTRAN/faster-whisper
  - Use `WhisperModel(name, device=..., compute_type="int8")`, then `transcribe(array, initial_prompt=...)`.
- mlx-whisper - https://github.com/ml-explore/mlx-examples/tree/main/whisper - `mlx-community/whisper-large-v3-turbo`; accepts numpy audio and `initial_prompt`.
- Other OpenAI-compatible local servers: whisper.cpp `whisper-server` (https://github.com/ggml-org/whisper.cpp), WhisperKit `whisperkit-cli serve` (https://github.com/argmaxinc/WhisperKit).

## Microphone capture

- malgo (Go bindings for miniaudio) - https://github.com/gen2brain/malgo
  - It captures 16 kHz mono from CoreAudio, WASAPI, PulseAudio or ALSA, starting in milliseconds.
  - On Linux it loads the audio libraries at run time. On NixOS they are not on the default search path, so it finds no backend.
  - Leave the null backend out of the backend list. Otherwise a machine with no working audio reports a "NULL Capture Device" as a microphone.
- Cross-compiling cgo for Linux and Windows works with `zig cc -target x86_64-linux-gnu.2.28` (and `aarch64-…`, `…-windows-gnu`). The Linux binaries expect `/lib64/ld-linux-x86-64.so.2`, which NixOS lacks, so build there natively.
- Rex Server's `Info.plist` declares `NSMicrophoneUsageDescription`, so programs in Rex panes can ask for the microphone. A Mac Studio has no built-in microphone.

## Rex facts that shaped the design

- Rex for Mac and Windows run actions on their own bundled server, even for remote sessions. Rex for iOS has none, so its actions run on the session's server.
- `client.list` gives each client's `info.platform` (`macos`, `ios`, …) and `principal.kind` (`peer` for a local socket, `tailscale` over the network).
- `rex send` without `--submit` types text as keystrokes, so every newline is Enter.
  - To paste, call `com.superlogical.terminal.input` with `{"parts": [{"paste": …}, {"key": "enter"}]}`. Call it by its full name, not through `block.method`.
  - Older servers lack that method. Use `block.event` with `{"type": "paste", "payload": {"text": …}}`, then a `key` event `{"action": "press"|"release", "key": "enter"}`.
- Rex sets `REX_BIN_DIR` for the programs its terminals run.
