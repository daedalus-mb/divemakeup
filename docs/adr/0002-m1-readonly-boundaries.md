# ADR-0002: M1 Read-Only Boundaries, Dependency Allowlist & Minimal Permissions

- **Status**: Accepted (Extended by `ADR-0004` for narrow read-only `internal/uiclient`)
- **Date**: 2026-12-16
- **Supersedes / Extends**: Extends `ADR-0001` M1 packaging & dependency rules and `AGENTS.md` §2.2

## Context

M0 completed real-OS verification on both `macOS 14.8.9` (`darwin/amd64`) and `Windows 11 Build 26100` (`windows/amd64`) with all 4-target `CGO_ENABLED=0` dependency isolation gates passing. Moving into **M1 (Read-Only Real-Time Tutor MVP)** requires adding read-only configuration, pure-Go audio DSP, real-time Tutor/session orchestration, cloud WebSocket adapters, and a thin MyGo audio/secrets/permission adapter layer without weakening our zero-write guarantee or Zero-MyGo core architecture.

## Decisions

### 1. Formal M1 Three-Layer Security Guarantee
Rather than overclaiming "zero focus symbols anywhere inside upstream GUI binaries", M1 enforces and audits three distinct, verifiable layers:
1. **Package Isolation (4-Target CI Gate 1 & Gate 2)**:
   - Default M1 builds of `./cmd/dive` MUST NOT transitively import `./internal/broker`, `./internal/platform/takeover`, `./internal/input`, or `./internal/executor`.
   - Default M1 builds of `./cmd/dive` may ONLY import internal packages within the explicit ADR-0002 allowlist:
     - Core read-only & M0 packages: `domain`, `dsl`, `control`, `decision`, `ports`, `privacy`, `telemetry`, `platform/observe`, `ui`
     - Approved M1 read-only extensions: `config`, `media`, `engine/tutor`, `engine/realtime`, `adapters/realtime/qwen`, `adapters/realtime/gemini`, `adapters/realtime/mock`, `adapters/mygo`
   - **Zero-MyGo Core (`Gate 1`)** expands to additionally forbid `github.com/egoist/mygo` in `./internal/config/...`, `./internal/media/...`, `./internal/engine/...`, and `./internal/adapters/realtime/...`.
   - Only `./internal/ui` and `./internal/adapters/mygo` may import `github.com/egoist/mygo`.
2. **Pure-Core & Read-Only FFI Capability Gate (`Gate 2b` & `Gate 2c`)**:
   - `./internal/platform/observe` and `./internal/privacy` remain subject to AST positive FFI allowlisting (`Gate 2b`).
   - Pure-Go M1 core packages (`config`, `media`, `decision`, `dsl`, `control`, `engine/...`, `adapters/realtime/...`) are checked by AST `pure-core` mode (`Gate 2c`), forbidding direct `os/exec`, `unsafe`, `syscall`, `github.com/ebitengine/purego`, and `golang.org/x/sys/...` imports.
   - `./internal/adapters/mygo` is restricted to Dive Makeup-owned credential storage (Settings provisioning via `SecretStore`; runtime/engine/provider adapters receive read-only `SecretReader`), microphone capture (`SystemAudio` disabled), audio playback, and M1-only permission guidance (`ScreenRecording` + `Microphone`).
3. **Application & UI Boundary**:
   - Models, `TutorEngine`, and real-time adapters hold ZERO write-execution handles and cannot focus or control third-party windows.
   - UI focus operations are limited exclusively to user-initiated interactions with Dive Makeup's own explicit windows (e.g., clicking to open `QuickInput` or `Settings`).

### 2. M1 Minimal Permission Policy
- **macOS M1**: Request ONLY **Screen Recording** (required for visual guidance) and optional **Microphone** (voice PTT; refusing mic still allows text QuickInput and offline sandboxes).
- **Windows M1**: Optional **Microphone** only; screen capture runs under standard Medium-integrity user privileges (DXGI Desktop Duplication + GDI fallback).
- **Deferred to M1.5**: `Accessibility`, `Input Monitoring`, and `Apple Events` are strictly excluded from M1 and requested only when the user explicitly opts into controlled execution in M1.5 with fresh informed consent.

### 3. Share Scope, Stop Semantics & Privacy Honesty
- **Explicit `ShareMode`**: Zero value is `ShareDisabled` (fail-closed). Default start policy is `SharePinnedDisplay` (locks the active display at session start); unchecking the last authorized display immediately halts sharing.
- **Single-Window Capture**: Disabled/marked "Coming Soon" in M1 UI until native single-window capture is implemented (never silently degrades to full-screen upload).
- **Unified Stop Semantics**: Separate "Interrupt current reply" (`Paused`) from "End sharing session" (`Stopped`) and "Safety pause" (`StoppedForSafety`). Global voice shortcut uses toggle-to-talk (due to MyGo `GlobalShortcut` press-only callback); LiveBar button retains hold-to-talk.
- **Privacy Tiering**: M1 enforces application/window-class blocking, `SecureInput`/Secure Desktop fail-closed pausing, background sensitive-window masking, secret-store isolation, and log redaction. Arbitrary in-document plaintext OCR secret scanning is explicitly out of M1 scope.

### 4. Phased Delivery & Clean-Room Hygiene
- Execute **M1 Step 0** falsification spike before full M1 feature buildout, then land a single-display PTT + Mock vertical slice, followed by **Qwen3.8-Omni-Flash-Realtime** (official verified regional `wss://` endpoints, on-demand frames bound to user turns), then **Gemini 4 Live**, then multi-display / optional hands-free / remaining sandboxes.
- Maintain strict physical Clean-Room separation: external research repositories remain read-only; all specifications and code in this repository are authored independently (originally under Apache-2.0 for historical releases `v0.2.0`–`v0.7.6`; subsequently relicensed under `MIT + NO CLAUDE License (MITNC-1.0)` / `LicenseRef-MITNC-1.0`, Source-Available).
