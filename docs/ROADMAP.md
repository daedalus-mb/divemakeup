# Dive Makeup Product Roadmap

> **Positioning**: 100% Clean-Room Apache-2.0 open-source Skydive alternative built with pure Go (`1.27.5`, `CGO_ENABLED=0` across 6 release architectures) + MyGo native GPU UI (zero Electron, zero WebView), strict read-only Tutor isolation (`ADR-0002`), and isolated controlled execution (`ADR-0003` / `ADR-0004`).

---

## Shipped Baselines

- **`v0.2.0` – `v0.2.5`**: Unified multi-process launcher (`ADR-0004`), M1 Read-Only Tutor (`ADR-0002`), M1.5 Controlled Execution & `SafetyBroker` (`ADR-0003`), M2/M3 SQLite WAL + VFS + Official MCP stdio server, Glacier Ceramic & Liquid Glass native UI ([DESIGN.md](DESIGN.md)), one-click `doctor_ping`, Go Fuzzing, and Apple Developer ID signing & notarization pipeline.
- **`v0.3.0` – `v0.4.2`**: Multi-tier model architecture (Primary Realtime/Multimodal + L1 Decision + L2 Visual Grounding + L3 General Planner + Standalone STT/TTS + Fallback), 8-language native UI (`zh`, `en`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`) with OS locale auto-follow, native read-only AX/UIA observation (`ADR-0005`), and Dual-Column Master Control Center (`920×640`).
- **`v0.5.0` – `v0.5.2`**:
  - **Built-in Local Engine**: Embedded `llama-server` lifecycle management (1-click runtime & curated GGUF vision model downloads with SHA-256 verification, HF mirror switching, hop-by-hop asset host allowlist, and port-bound ephemeral loopback token), unified with external Ollama (`:11434`) and LM Studio (`:1234`).
  - **Model & Protocol Ecosystem**: Official Volcengine **Doubao-Seed-Realtime-1.0** (`wss://openspeech.bytedance.com/api/v3/realtime`), OpenAI `/v1/responses` (`store: false`), `Jev` & `OpenAI /v1/decisions` L1 backends, and 6-architecture release packaging (`darwin/windows/linux` × `amd64/arm64` Thin + Bundled).
  - **Visual & Usability Polish**: Single-source curated model catalog (`internal/config/model_catalog.go`), uniform Tier-1/Tier-2 chip geometry, unified Local Engine selector across Primary / Grounding / Decision / Planner, clean vector Display Topology Picker, and 8-language 2× Retina screenshot parity.

---

## Current Milestone — `v0.5.3` (Local Ecosystem, Protocol Hardening & Precision Perception)

| Workstream | Delivered Capabilities | Architectural Guardrail |
| :--- | :--- | :--- |
| **1. 5-Backend Unified Local Engine** ([Issue #6](https://github.com/web-casa/divemakeup/issues/6)) | Added **AMD Lemonade Server** (`:13305`, automatic `/v1` → `/api/v1` probe & dynamic base URL propagation, plus STT/TTS presets) and **Apple Silicon oMLX** (`:8000`) alongside Embedded / Ollama / LM Studio; isolated Keychain local token slots (`local.lemonade.api_key`, `local.omlx.api_key`) with port-conflict validation. | Loopback endpoints NEVER receive cloud API keys (including `cmd/dive-runtime`); zero cross-origin redirect following; strict loopback host/port validation. |
| **2. Safety & OS Correctness** | macOS `primary+tab` → `Ctrl+Tab` (preventing accidental `⌘+Tab` app switching) + explicit `cmd+tab`/`alt+tab` elevated to `RiskL3HighRisk`; fail-closed 3-state `ScreenLockState` (`CGSessionCopyCurrentDictionary` on macOS, `SPI_GETSCREENSAVERRUNNING` on Windows); broker-authoritative `CoordinateLess` scroll resolution before approval digest; strict post-approval observation freshness & `inflightCancel` on all write paths; user-home path redaction (`~/`) across diagnostics. | Zero OS write/focus symbols in `observe` (AST Gate 2b); fail-closed on `LockStateUnknown`; zero secret/username leakage (`AGENTS.md §3.10`). |
| **3. Protocol & Prompt Cache Reliability** | Qwen single-transaction tool-call reconciliation (bounded delta buffers + deferred-reject recovery on `output_item.done` / `response.done` before response retirement); opt-in budgeted Classic Planner `SendImage` (`MaxImagesPerTask` / `MaxImageBytesPerTask`, blocked in `ax_only`); universal static-prefix-first prompt ordering; official-host-only `cache_control` / `prompt_cache_key`; atomic turn-pair block-pruning with byte ceiling. | Never sends vendor-specific cache extensions to third-party compatible endpoints; strictly at-most-once `function_call_output` dispatch. |
| **4. Precision Perception** | Multi-frame temporal `A -> B -> A` caret-flicker oscillation filter scoped strictly to `WaitForScreenSettle` (never touching `VerifyDoneClaim`); pure-Go `inspect` 2× bilinear zoom-crop (`CropAndZoomJPEG` + `ZoomTransform.MapCropToFull`) wired into `classic.Engine` and `OpenAICompatVLMResolver`. | Gate 2c pure-Go stdlib; fail-closed `ErrInspectSensitiveROI` if ROI intersects `SensitiveRects` (including HiDPI-scaled bounds); zero OS writes on `inspect`. |
| **5. Voice & Visual Dodge** | Fixed empty/noise STT silent prompt-injection bug (`IsEmptyOrNoiseTranscript`); added opt-in `SpeechConfig.ConfirmShortUtterance` QuickInput confirmation (strictly exempting emergency stop words); added `ComputeDodgePositionForAction` (with Liang-Barsky drag-segment crossing) wired into `OverlayManager` for LiveBar visual anti-occlusion. | Short-utterance guard runs before LLM call on batch STT path; LiveBar dodge is explicitly a visual anti-occlusion helper (never claims cross-process broker locking). |
| **6. CI & Windows Unicode Verification** | Weekly scheduled `catalog-verify.yml` separating offline catalog invariants from live CDN hop probing; native Windows Chinese-username E2E test (`v053_unicode_windows_test.go`) covering `config.Store`, SQLite WAL, `AF_UNIX` IPC, and verbatim paths; updated `ci.yml` to reflect 6-Target Cross-Build. | No unsafe shared `ProgramData`/`SystemRoot\Temp` fallback on Windows; owner-private `0700` runtime dirs only. |

---

## Upcoming Milestones

### `v0.5.4` — Zero-Cursor Accessibility & Cross-OS Event Streams (`P0`)

Deferred deliberately from `v0.5.3` so every low-level OS contract receives dedicated security design and native hardware ABI verification:

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P0** | **Opaque Observer-Issued `ActionPressRef` (Zero-Cursor AX/UIA Press) + Electron `AXManualAccessibility`** | Click buttons, menus, and Electron/VS Code/Chromium controls directly via native Accessibility / UI Automation without hijacking the user's mouse cursor, with automatic fallback when an element is non-actionable. | Never accept raw model `TargetName` strings in Executor; Observer issues short-lived opaque refs bound to `(ProcessStartIdentity, WindowID, ObsRevision, UniqueElement)` verified inside `SafetyBroker`. Windows COM UIA runs on a dedicated `runtime.LockOSThread` MTA worker with native `amd64` + `arm64` ABI tests. `AXUIElementPerformAction` / `AXUIElementSetAttributeValue` live exclusively in `internal/executor` (never in M1 `observe`, preserving AST Gate 2b). |
| **P0** | **Linux AT-SPI2 Accessibility Tree Observation** | Bring structured element-tree grounding (`ax_then_vlm` / `ax_only`) and password-field detection parity to Linux desktops (GNOME / KDE / Wayland+X11). | Evaluate pure-Go `CGO_ENABLED=0`, license-compatible D-Bus transport (e.g. BSD-2-Clause `godbus/dbus/v5`) with full endianness, bounded tree-walk deadlines, disconnect handling, and strict distinction between `ROLE_PASSWORD_TEXT` vs `STATE_SENSITIVE` (interactive). |
| **P1** | **Global Double-Tap Modifier Shortcut (M1.5 Event Stream)** | Let users invoke Dive Makeup effortlessly by double-tapping a modifier key (e.g. double-`⌘` / double-`Ctrl` / double-`Option`) without conflicting with `⌘+C` / `⌘+V`. | Implemented strictly inside M1.5 `internal/platform/takeover` real event streams (zero M1 Input Monitoring polling and zero UIPI `GetAsyncKeyState==0` false triggers). |

---

### `v0.6+` — Differentiated Interactions & Ecosystem (`P1` / `P2`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P1** | **Compact Floating Orb LiveBar Mode** | Optional ultra-minimal floating Living Glacier Orb mode that expands smoothly into the full `520×66` LiveBar on hover/hotkey — ideal for full-screen creative apps, IDEs, and presentations. | Pure MyGo native GPU window with `DisableFocus` + `Panel`; zero focus stealing; instant expand/collapse respecting `ReduceMotion`. |
| **P1** | **LAN WebRTC Phone Mic & Remote Companion** | Use a smartphone on the same local Wi-Fi as a low-latency wireless microphone, push-to-talk remote, and live transcript display without installing cloud relay services. | Strictly LAN-bound opt-in pairing with short-lived authenticated QR/PIN handshake; zero cloud TURN/relay leakage by default; respects the same M1.5 `SafetyBroker` read-only / approval boundaries. |
| **P2** | **MyGo Ecosystem & Community Showcase (`awesomemygo.dev`)** | Publish Dive Makeup as a reference pure-Go + MyGo native GPU desktop application (`CGO_ENABLED=0`, 6 architectures, 8 languages) and contribute upstream ergonomics feedback. | Strictly Apache-2.0 clean-room; pinned upstream `github.com/egoist/mygo` releases with zero unapproved forks. |
| **P2** | **Controlled Execution Visual Target Reticle Preview** | Paint a crisp read-only targeting reticle at the exact `(x, y)` coordinate on the transparent Overlay whenever `cmd/dive-approval` requests user confirmation. | Reticle rendered strictly on read-only Overlay; `cmd/dive-approval` stays isolated with zero Overlay/DSL imports (`Gate 3`) and fresh armed pointer confirmation. |
| **P2** | **Visual Per-App Privacy Exclusions Picker & Live Cost/Latency Micro-Indicator** | Toggle excluded apps visually in Control Center Privacy & view optional real-time turn latency (`ms`) and session spend against budget caps. | Password managers, lock screen, and Secure Input remain non-disableable hard floors (`internal/privacy`); zero telemetry/secret leakage. |
