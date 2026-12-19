# Dive Makeup Product Roadmap

> **Positioning**: **Dive Makeup — The Open-Source Desktop AI Companion.**  
> *See your screen. Guide your work. Stay in control.*  
> 100% Clean-Room Apache-2.0, built with pure Go (`1.27.5`, `CGO_ENABLED=0` across 6 release architectures) + MyGo native GPU UI (zero Electron, zero WebView), strict read-only Tutor isolation (`ADR-0002`), and isolated controlled execution (`ADR-0003` / `ADR-0004`).

---

## Shipped Baselines

- **`v0.2.0` – `v0.2.5`**: Unified multi-process launcher (`ADR-0004`), M1 Read-Only Tutor (`ADR-0002`), M1.5 Controlled Execution & `SafetyBroker` (`ADR-0003`), M2/M3 SQLite WAL + VFS + Official MCP stdio server, Glacier Ceramic & Liquid Glass native UI ([DESIGN.md](DESIGN.md)), one-click `doctor_ping`, Go Fuzzing, and Apple Developer ID signing & notarization pipeline.
- **`v0.3.0` – `v0.4.2`**: Multi-tier model architecture (Primary Realtime/Multimodal + L1 Decision + L2 Visual Grounding + L3 General Planner + Standalone STT/TTS + Fallback), 8-language native UI (`zh`, `en`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`) with OS locale auto-follow, native read-only AX/UIA observation (`ADR-0005`), and Dual-Column Master Control Center (`920×640`).
- **`v0.5.0` – `v0.5.3`**:
  - **5-Backend Unified Local Engine**: Embedded managed `llama-server` (1-click runtime & SHA-256 verified GGUF vision models), Ollama (`:11434`), LM Studio (`:1234`), **AMD Lemonade Server** (`:13305`, auto `/v1` → `/api/v1` probe + STT/TTS presets), and **Apple Silicon oMLX** (`:8000`) with isolated Keychain local token slots.
  - **Protocol & Precision Perception**: Volcengine **Doubao-Seed-Realtime-1.0**, OpenAI `/v1/responses` (`store: false`), `Jev` & `OpenAI /v1/decisions` L1 backends, Qwen single-transaction tool-call reconciliation, static-prefix prompt caching, `A -> B -> A` caret-flicker settling filter, pure-Go 2× `inspect` zoom-crop, LiveBar visual anti-occlusion dodge, and Windows Unicode E2E verification.

---

## Current Hotfix — `v0.5.4` (Critical OS Fixes & Protocol Hardening)

| Workstream | Delivered Fixes & Hardening | Architectural Guardrail |
| :--- | :--- | :--- |
| **1. macOS Session Lock P0 Hotfix** ([Issue #8](https://github.com/web-casa/divemakeup/issues/8)) | Fixed `CGSessionCopyCurrentDictionary()` key typo (`"kCGSessionOnConsoleKey"` → Apple's macro expansion `"kCGSSessionOnConsoleKey"`), added defensive `CFNumber` 0/1 integer support alongside `CFBoolean`, and added `//go:build darwin` live session dictionary regression tests. | Preserves strict fail-closed `LockStateUnknown` for NULL/missing/malformed values and AST Gate 2b read-only symbol allowlist. |
| **2. Linux Wayland Config Save & Reverse-DNS Desktop Entry** ([Issue #7](https://github.com/web-casa/divemakeup/issues/7)) | Decoupled non-fatal OS/Wayland GlobalShortcuts portal refusals from `config.json` and API key persistence; added localized 8-language `ErrHotkeyBindFailed` mapping; renamed Linux desktop entry to reverse-DNS `com.webcasa.divemakeup.desktop` with `BAMF_DESKTOP_FILE_HINT` propagation from `dive-launcher` + `libsecret-1-0` `.deb` recommendation. | Keeps transactional rollback when user changes hotkeys on supporting OSes and persistence fails; zero M1 boundary drift. |
| **3. Apple oMLX Thinking Control & Custom Loopback Port** ([Issue #9](https://github.com/web-casa/divemakeup/issues/9), [Issue #10](https://github.com/web-casa/divemakeup/issues/10)) | Routed `DisableThinking` by backend capability (`chat_template_kwargs: {"enable_thinking": false}` for oMLX/MLX/vLLM/llama.cpp/LM Studio/Lemonade; `"think": false` for Ollama; skipped on strict `api.openai.com`; bounded 1-shot HTTP 400 compatibility retry) in both `custom/provider.go` and `turn_judge.go`; added strict-loopback `local_llm.omlx_base_url` with port-conflict validation, Control Center UI, isolated token slot clearing on port change, and Decision L1/L2 `LocalLLMConfig` forwarding. | Loopback endpoints NEVER receive cloud API keys; changing oMLX port clears stale local token so tokens never cross loopback ports. |
| **4. Cross-Platform Protocol & Privacy Hardening** | Pure-Go `media.FitJPEGToBase64Limit` auto-downscale for Qwen 256 KiB Base64 ceiling + deferred early `response.cancel` race guard; patched 3 `RedactUserHomePath` leaks (apostrophes, multi-path Windows lines, UNC & `OneDrive - <Name>`); explicit monotonic `GetTickCount` timestamps for Windows `SendInput` double-clicks; Ollama `:cloud` / `remote_host` filtering + `Proxy: nil` loopback probes; `dodge_motion` aligned to `240×108` patch half-extents (`120×54`); GNU gettext `LANGUAGE` precedence; CI pinned to `ubuntu-24.04`. | Pure-Go stdlib (Gate 2c); zero secret or OS username leakage (`AGENTS.md §3.10`). |

---

## Upcoming Milestones (`v0.5.5` → `v1.0`)

### `v0.5.5` — Official Store Distribution & Compliance (`P0`)

| Priority | Deliverable | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P0** | **Microsoft Store MSIX & Mac App Store (MAS) Release Pipeline** | Native one-click install and trusted updates via Microsoft Store (`9NDRJ6LKX5BK`) and Mac App Store (`com.webcasa.divemakeup`) alongside GitHub Releases. | Separate Store build tags (`-tags=mygo_appstore`, store-mode updater disable, no external executable runtime downloads), explicit per-provider AI data-sharing consent + revoke controls, `dive.makeup/privacy` & `/support`, and transparent memory-footprint disclosure. |

---

### `v0.6` — **Desktop Skills Ecosystem (`SKILL.md` + `Record a Skill`) & First-Run Reliability** (`P0` Flagship)

> **Strategic Moat**: Move **Desktop Skills** forward as Dive Makeup's core community platform — bringing the composability of Coding Agent `SKILL.md` packs to real desktop software (Photoshop, Excel, Blender, VS Code, Proxmox VE, WordPress), backed by deterministic safety invariants and out-of-the-box reliability.

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P0** | **Desktop `SKILL.md` Runtime & Curated Starter Pack** | Load reusable app-aware software guidance & workflow Skills (`~/.dive-makeup/skills/`, workspace `.dive/skills/`, and curated built-in packs for Photoshop, Excel, Blender, VS Code, Proxmox VE, WordPress) with progressive disclosure and `skills.dive.makeup` registry manifest. | Pure-Go deterministic YAML/Markdown parser (`internal/skills`, zero `mygo`/`os/exec`/`unsafe`); **strict `SafetyBroker` supremacy** — NO Skill may ever bypass risk tiers, approval challenges, or sensitive-ROI blocks; read-only guide Skills run 100% inside M1 & MAS Sandbox. |
| **P0** | **`Record a Skill` (Demonstrate Once → Reusable `SKILL.md`)** | Let users demonstrate a workflow once (screen keyframes + read-only AX/UIA anchors + optional voice narration explaining intent), scrub sensitive regions automatically, review/edit the generated `SKILL.md`, and run it immediately in interactive Tutor or confirmed assisted mode. | Hard privacy floor during recording (password managers, lock screen, `SensitiveRects`, password fields, clipboard secrets, and home paths are NEVER recorded); human diff review required before saving. |
| **P0** | **Adaptive Model Routing Presets & PVE Compatibility Lab** | Replace complex multi-tier tuning with 4 intuitive user modes (**Speed / Privacy / Cost / Quality**) plus hardware-aware local model recommendations, confidence-gated escalation, circuit-breaker failover, and automated macOS/Windows/Linux PVE release gates (first-run success rate, P95 latency, Win11 4ch mic check, Homebrew / WinGet / Scoop). | Local Privacy mode NEVER silently escalates to cloud endpoints; every SLA metric is reproducible via automated harnesses. |
| **P0** | **Opaque Observer-Issued `ActionPressRef` (Zero-Cursor AX/UIA) & Linux AT-SPI2** | Click buttons/menus/Electron controls via native AX/UIA without hijacking the user's cursor, and bring structured element-tree grounding + password-field detection to Linux (GNOME / KDE / Wayland+X11). | Never accept raw model `TargetName` strings in Executor; exclude List/Tree items from blind `InvokePattern`; distinguish `not_pressed` vs `outcome_unknown` and `set_value` vs `type_text`; `AXUIElementPerformAction` strictly inside `internal/executor` (AST Gate 2b). |

---

### `v0.7` — Next-Gen Visual Software Tutor & Task-Scoped Context Memory (`P1`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P1** | **`Ghost Cursor` + `Step Guide` + `Before / After` Verification** | Upgrade read-only overlay tutoring from static highlights to animated virtual-cursor path previews, anchored next-step cards, automatic post-step state verification, and window-following annotations (`Region Follow`), supercharging Desktop Skills execution. | 100% read-only M1 overlay (`Alpha==0` click-through, `DisableFocus` + `Panel`, respects `ReduceMotion`), zero focus stealing, MAS Sandbox compatible. |
| **P1** | **Task-Scoped Desktop Context Memory** | Remember active task goals, completed steps, and application state within explicitly authorized sessions (e.g., *"which Nginx step did we leave unfinished?"*) without ever becoming an always-on screen recorder. | Extends zero-free-text `SessionLedger` with opt-in local encrypted TTL storage; sensitive windows & raw screenshots/audio are excluded by default. |
| **P1** | **Compact Floating Orb LiveBar & `LiveSteeringQueue` UI** | Optional Living Glacier Orb mode for full-screen creative/IDE work plus mid-flight live steering input and recoverable lightweight-takeover pause. | Pure MyGo native GPU window; explicit `Esc` / emergency stop remains non-recoverable terminal stop. |

---

### `v0.8` – `v0.9` — Developer Ecosystem (`Dive Runtime`) & Public Evaluation (`Dive Benchmark`) (`P1`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P1** | **`Dive Runtime` (Headless Desktop Layer for AI Harnesses)** | Formalize `cmd/dive-runtime` + `cmd/dive-mcp` (`observe: true`, strict cross-task isolation) + clean **Go SDK** so Claude Code, Codex, OpenCode, Cursor, and custom agents share one safe, cross-platform desktop perception/annotation/execution runtime. | Inherits exact `SafetyBroker`, `TargetVerifier`, IPC identity verification, and `RedactUserHomePath` boundaries. |
| **P1** | **`Dive Benchmark` (`bench.dive.makeup`)** | Extend offline `replay` harness into a reproducible CLI benchmark + public leaderboard measuring real-time screen understanding, GUI grounding accuracy, voice/turn latency, safety refusal precision, and task cost across cloud & local model stacks. | Lightweight reproducible corpus + deterministic scoring (incorporating `OmniInteract`, `Full-Duplex-Bench`, and `ScreenSpot-Pro` dimensions) without brittle VM farm lock-in. |

---

### `v1.0` — Stable Cross-Platform Release (`P1` / `P2`)

- Cross-platform quality certification (macOS arm64/amd64, Windows amd64/arm64, Linux amd64/arm64), stable `SKILL.md` / `Dive Runtime` / MCP contracts, third-party security audit, and complete package distribution (Microsoft Store, Mac App Store, Homebrew Cask, WinGet, Scoop, Flathub, AUR, AppImage, Sigstore attestations).
