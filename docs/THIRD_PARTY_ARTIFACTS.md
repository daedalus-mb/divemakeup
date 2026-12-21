# Third-Party On-Demand External Artifacts

Dive Makeup core binaries are distributed under **MITNC-1.0** (`LicenseRef-MITNC-1.0`, Source-Available) and **do not bundle** third-party inference runtimes or model weights in default Thin or Store builds.

On **Direct** builds only (disabled in Mac App Store `-tags=mas` and Microsoft Store `-tags=msstore` builds), `dive-launcher` supports opt-in, SHA-256-verified HTTPS downloads of the external artifacts cataloged below into the user's local cache directory.

---

## 1. Local Vision / Planner Runtime (`llama.cpp`)

- **Tag:** `b13435`
- **License:** `MIT`
- **Source:** `https://github.com/ggml-org/llama.cpp/releases/tag/b13435`
- **Catalog definition:** `internal/config/local_llm.go`

| Target | Archive | SHA-256 |
| --- | --- | --- |
| `darwin/arm64` | `llama-b13435-bin-macos-arm64.tar.gz` | `b8fc9481304339d3cc5f65765c15a586ac23685a889e7f1c0d72a2e3218240b4` |
| `windows/amd64` | `llama-b13435-bin-win-vulkan-x64.zip` | `3944d9c22ea564b768eff65086dd701686912b9d4c4f88306dff6fe9c35fffc4` |
| `windows/arm64` | `llama-b13435-bin-win-vulkan-arm64.zip` | `b8fa762e2f71820b6a65097eb5a9cdef511e2dc034b1e46863fc2bdb7da24d2d` |
| `linux/amd64` | `llama-b13435-bin-ubuntu-vulkan-x64.tar.gz` | `ee501b9984abf969c13f98bf05b71046f8d15020fcf7049af11bc17769afc2e4` |
| `linux/arm64` | `llama-b13435-bin-ubuntu-vulkan-arm64.tar.gz` | `3b9613b5b50d0c5ee24569d3d41596fb12e646ced50109d9040982dc6a529394` |

### Curated Local Vision / Planner GGUF Models

| Model ID | Display Name | License | Approx. Size | Files |
| --- | --- | --- | --- | --- |
| `qwen3-vl-4b-q4` | Qwen3-VL 4B Instruct (Q4_K_M + mmproj) | `Apache-2.0` | 2.95 GB | `Qwen3VL-4B-Instruct-Q4_K_M.gguf`, `mmproj-Qwen3VL-4B-Instruct-Q8_0.gguf` |
| `gemma4-e4b-q4` | Gemma 4 E4B Vision (Q4_0 + mmproj) | `Apache-2.0` | 5.15 GB | `gemma-4-E4B-it-Q4_0.gguf`, `mmproj-gemma-4-E4B-it-Q8_0.gguf` |
| `qwen3-vl-8b-q4` | Qwen3-VL 8B Instruct (Q4_K_M + mmproj) | `Apache-2.0` | 5.78 GB | `Qwen3VL-8B-Instruct-Q4_K_M.gguf`, `mmproj-Qwen3VL-8B-Instruct-Q8_0.gguf` |

Full SHA-256 digests and official Hugging Face / mirror URLs are enforced in `internal/config/local_llm.go`.

---

## 2. Local Zero-Port STT Runtime (`sherpa-onnx`)

- **Tag:** `v2.0.4`
- **License:** `Apache-2.0`
- **Source:** `https://github.com/k2-fsa/sherpa-onnx/releases/tag/v2.0.4`
- **Catalog definition:** `internal/config/local_stt.go`
- **Allowed download hosts:** `github.com`, `objects.githubusercontent.com`, `release-assets.githubusercontent.com` (HTTPS only)

| Target | Binary | Size (bytes) | Archive | SHA-256 |
| --- | --- | ---: | --- | --- |
| `darwin/arm64` | `sherpa-onnx-offline` | `32212661` | `sherpa-onnx-v2.0.4-osx-arm64-shared.tar.bz2` | `c90764fa60b1a9df34e67e2770a41d1f55e7e412c0f8a38cf43415b5ab8e028e` |
| `darwin/amd64` | `sherpa-onnx-offline` | `36139889` | `sherpa-onnx-v2.0.4-osx-x64-shared.tar.bz2` | `c4b5c47486516affccd26200e14dd0c4553fee1e8239bce901dac4e9948d7bf5` |
| `linux/amd64` | `sherpa-onnx-offline` | `45551496` | `sherpa-onnx-v2.0.4-linux-x64-shared.tar.bz2` | `941e4d2617bd6cc7a57c0b5db13d1066cecaf1972c500e885bbfd754d441f4d0` |
| `linux/arm64` | `sherpa-onnx-offline` | `43867763` | `sherpa-onnx-v2.0.4-linux-aarch64-shared-cpu.tar.bz2` | `e17a7c8a8871863f7d6ea5521d33b1ac9700dbf5ee131772834fbe17a1eced4e` |
| `windows/amd64` | `sherpa-onnx-offline.exe` | `27600878` | `sherpa-onnx-v2.0.4-win-x64-shared-MD-Release-no-tts.tar.bz2` | `1499cb2ef70798fec2cd9061ef7d632b4cd437bb6505d253d19f8fa4156bba24` |
| `windows/arm64` | `sherpa-onnx-offline.exe` | `26469289` | `sherpa-onnx-v2.0.4-win-arm64-shared-MD-Release-no-tts.tar.bz2` | `45dc04df60957f4385dddea2fa55695381a03641305955788db768b7d62fb206` |

---

## 3. Local Zero-Port STT Model (`SenseVoice-Small int8`)

| Field | Value |
| --- | --- |
| Model ID | `sensevoice-small-int8` |
| Display Name | `SenseVoice-Small int8` |
| License | `FunASR Model License` |
| Languages | `zh`, `en`, `ja`, `ko`, `yue` |
| Archive Format | `tar.bz2` |
| Size (bytes) | `165783878` (~166 MB) |
| Download URL | `https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2025-09-09.tar.bz2` |
| SHA-256 | `7305f7905bfcf77fa0b39388a313f3da35c68d971661a65475b56fb2162c8e63` |
| Required Files | `model.int8.onnx`, `tokens.txt` |

> **Security & Store Policy Note:** All external archives are verified against exact byte sizes and SHA-256 digests before extraction, extracted with strict anti-symlink/anti-traversal/bomb limits, and served exclusively over authenticated loopback (`127.0.0.1:0`) with per-start 256-bit Bearer tokens. Mac App Store (`-tags=mas`) and Microsoft Store (`-tags=msstore`) builds compile out external runtime downloads completely.
