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

- **`v0.5.4`** ([Issues #7–#10](https://github.com/web-casa/divemakeup/issues)): macOS `CGSessionCopyCurrentDictionary()` session-lock key hotfix (`kCGSSessionOnConsoleKey`, fail-closed `LockStateUnknown`), Linux Wayland GlobalShortcuts decoupling + reverse-DNS `com.webcasa.divemakeup.desktop`, Apple oMLX `DisableThinking` routing + strict-loopback `omlx_base_url`, Qwen 256 KiB Base64 auto-downscale, `RedactUserHomePath` hardening, monotonic Windows `SendInput` double-click timestamps, and `ubuntu-24.04` CI pinning.
- **`v0.6.0`**: **Desktop Skills Ecosystem** (`dive.makeup/skills`, 13 official Apache-2.0 read-only `guide_only`/`L0` zero-script visual packs with offline Ed25519 signing, monotonic `release_seq`, in-memory SHA-256 verification, `agentskills.io` `SKILL.md` compatibility, interactive **Record a Skill**, bidirectional step navigation + Dry-Run preview), plus **Dual-Store Compliance & Packaging** (third-party cloud AI consent gate with one-click revoke, MAS `-tags=mygo_appstore,mas` 0-SPI gate, and Microsoft Store `-tags=msstore` PerMonitorV2 DPI + WACK 24/24 verified pipeline).

---

## Current Release — `v0.7.6` (AI Auto-Operate Defaults, One-Click Mode Switchers & Hardened Execution)

- **`v0.7.6`**:
  - **Direct Builds Default to AI Auto-Operate Mode**: Launches straight into `controlled_exec` + `ApprovalTierRelaxedSafe` while keeping `SafetyBroker` non-bypassable hard floors (passwords, payments, delete/send, window-close, terminal Enter, live mouse takeover, `Esc` emergency stop); MAS App Store builds stay strictly Read-Only.
  - **Prominent One-Click Mode Switchers Everywhere**: Compact LiveBar & QuickInput mode badge, QuickSettings 3-segment switcher (`AI Auto` / `Approval` / `Read-Only`), and Control Center `Execution Mode & Safety` card (persisted across restarts without silently relaxing `strict`/`standard` tiers).
  - **Automatic Screenshot Support in Execution Mode**: `vendor_fallback` and `config.provider.custom` automatically send screenshots when targeting loopback local inference or when capability-scoped `<provider>:screen` consent is granted (no redundant `Planner.SendImage` toggle; `ax_only` remains strictly respected).
  - **One-Click macOS Accessibility & Input Monitoring Prompts**: Actionable banners across LiveBar, QuickInput, QuickSettings, and Control Center jump straight to macOS System Settings (`Privacy_Accessibility` / `Privacy_ListenEvent`) via allowlisted `dive-launcher` IPC with instant retry.
  - **Security & Hardening**: Atomic `policyRevision` handoff before `executor.Execute`, fail-closed config corruption recovery, `--mcp-stdio` honors saved `approval_tier`, `reconcileBrokerTier` on hot-switch errors, shared `ClassifyRemoteAIProviderID` single source of truth, and Windows `AF_UNIX` reparse-point-safe owner-only DACL hardening (Fixes [#16](https://github.com/web-casa/divemakeup/issues/16)).

---

## Previous Releases — `v0.7.0` – `v0.7.5`

- **`v0.7.5`** (LiveBar Controlled Execution E2E, Qwen Realtime Tooling & Pure-Transparent macOS UI):
  - **LiveBar Controlled Execution End-to-End**: Launches `dive-runtime` with `-stdin-bootstrap`, wires durable approval continuation via `MsgActionResult`, and adds automatic Vendor Chat/VL fallback so controlled execution completes reliably from the LiveBar.
  - **Qwen3.8-Omni-Flash-Realtime Tooling & Overlay-Commit Ack**: Nested `tools` schema alignment, real `ApplyResultCh` overlay-commit acknowledgements, and anti-hallucination prompts ensure spoken guidance reflects committed annotations only.
  - **Instant Local Model Download Cancel**: `LocalLLMManager.CancelDownload` aborts active downloads immediately with `downloadGen` generation fencing and chunked progress updates.
  - **8-Locale Offline Sandboxes, Pure-Transparent macOS LiveBar & Control Center UX**: All 8 locales deliver offline sandboxes with zero 25px offset, pure-transparent macOS LiveBar & QuickInput (zero grey vibrancy backdrop), and a clickable Control Center mode pill.

- **`v0.7.4`** (Logo-Echoing AI Action Cursor & 270° Guidance Ring):
  - **Logo-Echoing AI Action Cursor & 270° Guidance Ring**: Unified brand-derived vector cursor dart + 270° open-quadrant guidance ring shared between M1 read-only Tutor / Desktop Skills ghost cues and M1.5 real-time execution visual feedback (`SafetyBroker` → sanitized `uiclient.ActionVisualFeedback` → `OverlayManager`).
  - **Zero-Plaintext Typing & Localized Micro-Badges**: Action feedback never renders raw typed plaintext or secrets — `type` actions strictly display a localized `Typing` badge; state badges (`Pending`, `Not approved`, `You took over`), action verbs (`Click`, `Double`, `Right`, `Drag`, `Scroll`, `Focus`), and safe hotkey badges localize across all 8 UI languages (`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`).
  - **4-Level Motion Intensity**: `Follow system` / `Full` / `Subtle` / `Off` selector in Control Center → General and instant-apply cycle control in Quick Settings, plus bounded terminal TTL clearing and immediate `0ms` clear on Stop / emergency stop.

- **`v0.7.3`** (Native Linux M1 Capture, Idle Mic Auto-Start, Proxy & Reasoning Fixes):
  - **Linux M1 Read-Only Live Tutor (Issue #14, `CGO_ENABLED=0` via `purego`)**: Native Wayland (`org.freedesktop.portal.ScreenCast` + PipeWire + persistent `restore_token` + D-Bus ScreenSaver lock check) and X11 (`libX11` + `libXrandr` + own-window/sensitive-window masking) screen capture. Linux release packages keep the `-preview` suffix; **Linux M1.5 Controlled Execution / Takeover is Preview / Planned** (macOS & Windows have full M1.5 controlled execution).
  - **Full-Platform Idle Mic Auto-Start**: Pressing Mic while idle starts the session cleanly instead of showing misleading `"Sensitive Settings Changed"`.
  - **Proxy, Security & Reasoning-Model Fixes**: `http.ProxyFromEnvironment` on OpenAI / Custom / Doubao HTTP transports; Hangul filler (`U+115F`/`U+1160`/`U+3164`/`U+FFA0`) escaping in `cmd/dive-approval` and rejection in workflow variables; reasoning-model `max_tokens` headroom in `TurnJudge` (`512` when thinking isn't disabled, `128` when disabled) and OpenAI-compat VLM grounding (`512`); UTF-8 BOM tolerance in strict config JSON parsing; Gemini Live `mediaResolution: "MEDIA_RESOLUTION_HIGH"` when screen sharing is allowed; GitHub release check rate-limit detection + unauthenticated HTML redirect fallback; and `cloudflare/circl v1.6.3`.

---

## Previous Release — `v0.7.0` – `v0.7.2` (Floating Island, 1+3 AI Setup, CLI Bridges & 8-Locale Reliability)

| Pillar | Delivered Capabilities | Architectural Guardrail |
| :--- | :--- | :--- |
| **1. Redesigned Floating Island & 8-Row Quick Settings** | Always-accessible `260×44` non-focusing floating LiveBar (collapses to `44×44` mini-orb, snaps smoothly to screen edges, hides cleanly when `IslandSheet` expands for zero double-bar overlap), focusable `368px` frosted-glass `IslandSheet` with dynamic reply height, 8-row instant-apply Quick Settings drawer (`Your AI`, `Desktop Skills`, `Voice & Sound`, `Safety`, `Access`, `Shortcut`, `Show in / Open at login`, `More` with live `Custom Instructions` & `What you can say`), **13 zero-latency (`0ms`) M1-safe local commands** (EN/ZH), and a deduplicated native system tray / menu bar menu. | Zero focus stealing on LiveBar (`DisableFocus` + `Panel`); local commands stay read-only inside M1. |
| **2. 4-Step Cinematic Onboarding & 1+3 AI Setup** | `720×596` Deep-Dive Gauge linear 4-stage onboarding: `Welcome` (simulated preview & 3s offline Sandbox CTA) → `Permissions` (Finder reveal & Text-Only mode) → `Choose your AI` 1+3 picker (locale-aware Hero card: Alibaba Cloud Bailian for ZH / Google Gemini 4 Live for EN+, background Local model download, **10-platform API Key Registry**, and **Zero-Key CLI Subscription Bridges**) → `Practice` coach card & unified `CmdOrCtrl+Shift+Space` shortcut. | Safe offline entry requires zero API key; explicit third-party cloud consent preserved. |
| **3. 10-Platform Single-Key Registry & Read-Only CLI Bridges (`!mas && !msstore`)** | Unified transactional **10-platform API key registry** (`Bailian/DashScope`, `Google Gemini`, `OpenAI`, `Volcengine Doubao` with honest dual-key separation, `DeepSeek`, `Zhipu BigModel`, `ModelScope`, `OpenRouter`, `Vercel AI Gateway`, and `Custom/LAN` with opt-in `AllowLANPlaintextHTTP` excluding IPv6 IMDS). Out-of-process read-only CLI subscription bridges inside `cmd/dive-runtime` (`Codex App-Server`, `OpenCode ACP`, `Claude Code`, `Pi RPC`, plus Tier-2 ACP bridges). | Strictly isolated behind `MsgCLIBridge` (`RoleUI` only); compiled out of Mac App Store (`-tags=mygo_appstore,mas`) & Microsoft Store (`-tags=msstore`) builds (Gate 7: zero `os/exec` in store binaries). |
| **4. Real-Time Audio RMS, Echo-Safe Earcons & Next-Gen Overlay Motion** | Lock-free atomic audio RMS side-tap driving a 9-state expressive Mascot & live waveform; echo-safe audio earcons (`PlayCueFloat32`) gated behind `EchoGate`; WCAG AA (`>= 4.5:1`) contrast-verified theme tokens & OS-native radii/vibrancy; click-through inverse Spotlight scrim, dual-stroke progressive annotations, WCAG-adaptive numbered badges (`1/2/3`), ghost cursor + click ripples, and two-stage `Esc` control. | 100% read-only M1 overlay (`Alpha==0` click-through, respects `ReduceMotion`); two-stage `Esc` keeps terminal stop intact. |
| **5. Security, 8-Locale Tutoring & macOS Display Reliability ([Issues #11 & #12](https://github.com/web-casa/divemakeup/issues))** | Hardened `cmd/dive-approval` with single-point bounded Unicode control/bidi/`U+2028`/`U+2029` escaping, fail-closed truncation, `OnShow`-only arming, and full **8-language localization**. **Issue #11**: default AI Tutor replies now follow the active system/UI language across all 8 locales (`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`), alongside Onboarding, Quick Settings, Tray, and `dive-approval`. **Issue #12**: auto-prunes stale disconnected `CGDirectDisplayID` ghost entries on display toggle/Save (with transparent warning), fixes `ShareFollowActive` fallback, replaces silent ScreenCaptureKit empty-display drops with actionable Screen Recording diagnostics, and upgrades `--doctor` to report exact authorized/missing display IDs. | Preserves `cmd/dive-approval` isolation (Gate 3), AST Gate 2b read-only checks, and zero secret leakage (`AGENTS.md §3.10`). |

---

## Upcoming Milestones (`v0.8` → `v1.0`)

### `v0.8` — Task-Scoped Context Memory & Native Control Expansion (`P1`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P1** | **Task-Scoped Desktop Context Memory** | Remember active task goals, completed steps, and application state within explicitly authorized sessions (e.g., *"which Nginx step did we leave unfinished?"*) without ever becoming an always-on screen recorder. | Extends zero-free-text `SessionLedger` with opt-in local encrypted TTL storage; sensitive windows & raw screenshots/audio are excluded by default. |
| **P1** | **Opaque Observer-Issued `ActionPressRef` (Zero-Cursor AX/UIA) & Linux AT-SPI2** | Click buttons/menus/Electron controls via native AX/UIA without hijacking the user's cursor, and bring structured element-tree grounding + password-field detection to Linux (GNOME / KDE / Wayland+X11). | Never accept raw model `TargetName` strings in Executor; exclude List/Tree items from blind `InvokePattern`; distinguish `not_pressed` vs `outcome_unknown` and `set_value` vs `type_text`; `AXUIElementPerformAction` strictly inside `internal/executor` (AST Gate 2b). |
| **P1** | **Adaptive `Before / After` Step Verification & `Region Follow`** | Automatically verify post-step visual state changes and anchor annotations to moving windows across Desktop Skills sessions. | Strictly read-only M1 observation; respects privacy exclusions and self-pollution guards. |

---

### `v0.9` — Developer Ecosystem (`Dive Runtime`) & Public Evaluation (`Dive Benchmark`) (`P1`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P1** | **`Dive Runtime` (Headless Desktop Layer for AI Harnesses)** | Formalize `cmd/dive-runtime` + `cmd/dive-mcp` (`observe: true`, strict cross-task isolation) + clean **Go SDK** so Claude Code, Codex, OpenCode, Cursor, and custom agents share one safe, cross-platform desktop perception/annotation/execution runtime. | Inherits exact `SafetyBroker`, `TargetVerifier`, IPC identity verification, and `RedactUserHomePath` boundaries. |
| **P1** | **`Dive Benchmark` (`bench.dive.makeup`)** | Extend offline `replay` harness into a reproducible CLI benchmark + public leaderboard measuring real-time screen understanding, GUI grounding accuracy, voice/turn latency, safety refusal precision, and task cost across cloud & local model stacks. | Lightweight reproducible corpus + deterministic scoring (incorporating `OmniInteract`, `Full-Duplex-Bench`, and `ScreenSpot-Pro` dimensions) without brittle VM farm lock-in. |

---

### `v1.0` — Stable Cross-Platform Release (`P1` / `P2`)

- Cross-platform quality certification (macOS arm64/amd64, Windows amd64/arm64, Linux amd64/arm64), stable `SKILL.md` / `Dive Runtime` / MCP contracts, third-party security audit, and complete package distribution (Microsoft Store, Mac App Store, Homebrew Cask, WinGet, Scoop, Flathub, AUR, AppImage, Sigstore attestations).
