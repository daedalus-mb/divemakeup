# Dive Makeup v1.0 — Platform Privacy, AI Data Disclosure & Store Compliance Reference

- **Product**: Dive Makeup (`MITNC-1.0` / `LicenseRef-MITNC-1.0` Source-Available, Clean-Room Go + MyGo Native GPU)
- **Public Website**: `https://dive.makeup`
- **Public Privacy Policy**: `https://dive.makeup/privacy`
- **Public Support Page**: `https://dive.makeup/support`
- **Source Repository**: `https://github.com/web-casa/divemakeup`
- **Distribution Channels**:
  - **Direct Distribution (`default`)**: Notarized macOS DMG, Windows Portable/MSIX, Linux `.deb`/`.rpm`/`.tar.gz` (full M1 Read-Only Tutor + opt-in M1.5 Controlled Execution + optional managed local `llama-server`).
  - **Mac App Store (`-tags=mygo_appstore,mas`)**: Single-process sandboxed M1 Read-Only Tutor (`CFBundleExecutable=dive`, Bundle ID `com.webcasa.divemakeup`, 3-key minimal App Sandbox: `app-sandbox`, `network.client`, `device.audio-input`). Strips all M1.5 execution binaries, disables external runtime binary downloads, disables in-app self-updates, and disables local TCP server listeners.
  - **Microsoft Store (`-tags=msstore`)**: Unsigned MSIX / `.msixbundle` (`53660AlanM.DiveMakeup`, Store ID `9NDRJ6LKX5BK`, `runFullTrust` + `microphone`, `mediumIL` / `packagedClassicApp`). Disables online downloading of external `llama-server.exe`/`.dll` binaries (Policy 10.2.7 Strategy A) and disables GitHub Releases self-update prompts.

---

## 1. Product Modes & Permission Scope

### 1.1 Default M1 Read-Only Screen Tutor (All Channels)
- **Read-Only Guarantee**: By default, Dive Makeup launches strictly as a read-only visual & voice tutoring companion (`cmd/dive`). It renders transparent, click-through visual annotations (`Spotlight`, `FocusBox`, `Arrow`, `Callout`, `StepBadge`) and **never** injects mouse clicks, keyboard strokes, focus changes, or system automation.
- **Minimal Permissions**:
  - **Screen Recording (macOS) / Desktop Capture (Windows DXGI)**: Required only when live desktop observation is explicitly enabled by the user. Never accessed during the 3 offline practice sandboxes.
  - **Microphone**: Strictly optional. Text input (`QuickInput`) and all 3 offline sandboxes work with zero microphone access. System audio loopback capture is blocked by compile-time AST gates (`Gate 2d`).
- **3 Offline Practice Sandboxes (Zero API Key, Zero Network)**:
  - `flyer_annotate`, `guide_finder`, and `mock_form` run 100% locally against synthetic fixtures so users and store reviewers can test the full visual annotation loop with zero account, zero API key, and zero OS capture permissions.

### 1.2 Opt-In M1.5 Controlled Execution (Windows Microsoft Store & Direct Channels Only — Stripped from MAS)
- **Explicit Two-Step Opt-In**: M1.5 controlled execution (`dive-broker`, `dive-approval`, `dive-supervisor`, `dive-runtime`, `dive-mcp`) is NEVER started on launch and is completely stripped from Mac App Store builds (`-tags=mygo_appstore,mas`).
- **Defense-in-Depth Safety**:
  - Authoritative OS peer-credential IPC (`SO_PEERCRED` / `LOCAL_PEERCRED` / `QueryFullProcessImageName` + HMAC tickets).
  - Independent high-risk approval process (`dive-approval`) with armed pointer-gesture confirmation and `SetContentProtection(true)`.
  - Fail-closed human takeover monitor (`WH_KEYBOARD_LL` / `WH_MOUSE_LL` on Windows; `CGEventTap` on direct macOS) that immediately halts automation the instant the user moves the mouse or presses a key.
  - Runs strictly at standard user privilege (`mediumIL`, zero UAC elevation, zero drivers, zero Windows services).

---

## 2. Outbound Data Disclosure, BYOK Providers & Per-Provider Consent Gate

### 2.1 Zero Developer Telemetry & No Dive Makeup Cloud Account
- Dive Makeup requires **no** Dive Makeup cloud account and transmits **zero** analytics, crash telemetry, screen frames, audio, or prompts to Dive Makeup / WebCasa servers.

### 2.2 Explicit Per-Provider Third-Party AI Consent & One-Click Revocation
- **Compliance Alignment**: Apple App Review Guidelines `5.1.2(i)` & `5.1.1(ii)` and Microsoft Store Policy `10.5`.
- **Consent Gate (`internal/ui/ai_consent.go`)**: Before transmitting screen captures, microphone audio, or text prompts to **any** remote third-party cloud provider, Dive Makeup displays a clear, non-coercive consent prompt naming the exact provider(s), listing the transmitted data types (privacy-filtered screen captures, optional microphone audio, and/or text prompts), linking `https://dive.makeup/privacy`, and offering **Agree & Continue** / **Cancel**.
- **Per-Provider Persistence & Instant Revocation**: Consented provider identifiers are stored locally in `config.json` (`privacy.consented_ai_providers`). Users can click **Revoke Third-Party AI Consents** in **Control Center → Privacy & Budget** at any time; revocation immediately terminates any active remote cloud session and blocks future cloud transmission while keeping offline sandboxes and local loopback models fully usable.

### 2.3 Complete Inventory of User-Selectable Optional Endpoints
1. **Remote BYOK Cloud Providers (Consent Required Before Any Transmission)**:
   - **Alibaba Cloud Qwen (Model Studio)**: `wss://{WorkspaceId}.{cn-beijing|ap-southeast-1}.maas.aliyuncs.com/api-ws/v1/realtime` and DashScope `wss://dashscope*.aliyuncs.com/api-ws/v1/realtime`
   - **Google Gemini (AI Studio / Gemini Live)**: `wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent` and Gemini HTTPS REST endpoints
   - **OpenAI**: `wss://api.openai.com/v1/realtime`, `wss://api.openai.com/v1/responses`, and OpenAI HTTPS API endpoints (`api.openai.com`)
   - **ByteDance Doubao (Volcengine)**: `wss://openspeech.bytedance.com/api/v3/realtime`
   - **DeepSeek**: `https://api.deepseek.com/v1` (OpenAI-compatible Primary / L1 Decision / L3 Planner)
   - **Anthropic Claude**: `https://api.anthropic.com/v1` (Anthropic Messages API Primary / L3 Planner)
   - **OpenRouter**: `https://openrouter.ai/api/v1` (OpenAI-compatible Primary / L1 Decision / L3 Planner)
   - **Groq**: `https://api.groq.com/openai/v1` (OpenAI-compatible / STT)
   - **SiliconFlow**: `https://api.siliconflow.cn/v1` / `https://api.siliconflow.com/v1` (OpenAI-compatible / Vision Grounding)
   - **Cloudflare Workers AI (Clef)**: `https://api.cloudflare.com/client/v4/accounts/{AccountId}/ai/run/...` (L1 Decision)
   - **User-Configured Custom Remote HTTPS Endpoints**: Explicitly named by hostname in the consent dialog (`Custom AI (<hostname>)`)
2. **On-Device Local Loopback Inference (100% Local, Exempt from Cloud Consent)**:
   - **Ollama** (`http://127.0.0.1:11434/v1`)
   - **LM Studio** (`http://127.0.0.1:1234/v1`)
   - **Apple Silicon oMLX** (`http://127.0.0.1:8000/v1`, configurable loopback port)
   - **AMD Lemonade Server** (`http://127.0.0.1:13305/api/v1` or `/v1`)
   - **Managed Embedded `llama-server`** (Direct distribution & optional statically bundled packages only; online runtime binary downloads are disabled in `-tags=mas` and `-tags=msstore` builds).

---

## 3. Non-Disableable Privacy Hard Floors & Recording Transparency
- **Automatic Safety Pause**: Outbound screen capture and microphone capture halt immediately (`SafetyStop`) whenever a password manager, OS lock/authentication/UAC/SecureInput screen, or protected terminal window is active.
- **Explicit Multi-Display Opt-In**: Only displays explicitly checked by the user are captured. Removing or unchecking the last authorized display fails closed to `ShareDisabled`.
- **Own-Window Exclusion & Self-Pollution Detection**: All Dive Makeup windows are excluded from capture (`ScreenCaptureKit` `SCContentFilter` exact WindowID exclusion on macOS; `WDA_EXCLUDEFROMCAPTURE` on Windows 10 2004+), verified by automated self-pollution health checks.
- **Clear Recording Indicators**: LiveBar renders an explicit animated status orb, live audio waveform when listening, clear status text, and a one-click **Stop** button alongside OS system indicators. Optional external-meeting overlay hiding is transparently labeled *"Hide overlay from external screen sharing (best-effort)"*.

---

## 4. Credential & Local Storage Hygiene
- API keys are stored exclusively in the OS credential store (macOS Keychain / Windows Credential Manager) under service ID `com.webcasa.divemakeup`.
- `config.json` and `onboarding.json` use atomic `0600` writes (inside the macOS App Sandbox container on MAS) and reject inline secret/key/token fields fail-closed.
- No raw screenshots or raw audio recordings are persisted to disk by default.
