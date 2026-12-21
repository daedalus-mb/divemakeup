# Clean-Room Provenance & Compliance Statement

Dive Makeup is an independent **`MIT + NO CLAUDE License (MITNC-1.0)`** (`LicenseRef-MITNC-1.0`, **Source-Available**) Go + MyGo implementation of a real-time AI Computer Use Companion and Agent Harness. Historical releases `v0.2.0`–`v0.7.6` remain under their original Apache-2.0 license; third-party dependencies retain their own permissive open-source licenses in [`THIRD_PARTY_NOTICES.md`](../THIRD_PARTY_NOTICES.md).

## 1. Clean-Room Boundaries

1. **Zero Copied Code**: Every Go source file, SQL schema, IPC protocol frame, DSL parser, OS FFI binding (`purego` / `golang.org/x/sys`), packaging script, and CI workflow in this repository was written from scratch in pure Go / shell / PowerShell. No source code was copied from AGPL-3.0, GPL-3.0, unlicensed, or proprietary desktop software.
2. **Zero Copied Assets**:
   - Canonical pure vector SVG brand logos ([`packaging/assets/logo.svg`](../packaging/assets/logo.svg), [`packaging/assets/logo-mark.svg`](../packaging/assets/logo-mark.svg), and [`packaging/assets/logo-monochrome.svg`](../packaging/assets/logo-monochrome.svg)) and packaged raster icons (`AppIcon.icns`, `icon-1024.png`, `StoreLogo.png`, `Square44x44Logo.png`, `Square150x150Logo.png`, `Wide310x150Logo.png`) are 100% original Dive Makeup vector geometry (`MITNC-1.0`) authored cleanly from scratch and deterministically rendered by [`scripts/gen_icons.go`](../scripts/gen_icons.go).
   - The macOS/Windows system tray icon is procedurally generated at runtime in [`internal/ui/tray.go`](../internal/ui/tray.go) matching `logo-monochrome.svg`.
   - No proprietary or third-party icons, fonts, sound effects, video clips, or brand artwork are bundled. (Upstream MIT-licensed `github.com/egoist/mygo` embeds its own open-source Metal/D3D11 rendering shaders as part of the UI framework; all third-party module licenses are documented in [`THIRD_PARTY_NOTICES.md`](../THIRD_PARTY_NOTICES.md) and distributed alongside every macOS `.app` and Windows ZIP/MSIX package.)
3. **Zero Copied Prompts, Copy, or Proprietary Protocols**:
   - Dive Makeup does not replicate proprietary WebRTC signaling protocols, private account/billing endpoints, telemetry SDKs, or LaunchAgent/XPC helper architectures.
   - All user-facing bilingual (ZH/EN) UI strings, onboarding guidance, error/issue banners, and offline practice sandboxes (`Community Coffee Workshop Flyer`, `Quick Guide Finder`, `Expense Entry Mock Form`) are original Dive Makeup compositions.

## 2. Behavioral Specification Provenance

Like any modern Computer Use harness, Dive Makeup draws high-level behavioral and UX inspiration from publicly documented real-time desktop agents and open-source tools (such as minimal permission onboarding, human-takeover preemption, durable task queues with safe crash pause, and structured read-only screen annotations) while implementing its own architecture, security model, and code:

| Area | Behavioral Pattern | Dive Makeup Independent Implementation |
| :--- | :--- | :--- |
| Crash Recovery Pause | Never auto-resume unattended write tasks after an unexpected crash/exit | Fenced SQLite WAL recovery in `internal/store/sqlite_store.go` using Dive Makeup's original note (`"Paused automatically after unexpected exit; explicit user confirmation is required to resume"` — explicitly audited and rewritten from an earlier draft string prior to release). |
| Sandboxed Markdown VFS | Human-inspectable Markdown files (`notes.md`, `memory.md`, `preferences.md`, `shared/memory.md`, `task<N>/notes.md`) and scope-separated cleanup (`ClearScope`) | Implemented independently in pure Go + SQLite WAL (`internal/store/vfs.go`) with broker-enforced per-principal ACLs, CAS revision checks, and zero IPC permanent-memory write authority. |
| Bounded Spoken Summary | 512 UTF-8 byte cap on `spoken_summary` field for concise voice status | Independent pure-Go UTF-8 boundary truncation in `internal/store/vfs.go` (`TruncateUTF8Bytes`). |
| Offline Practice Sandboxes | Built-in zero-risk local practice exercises (`flyer_annotate`, `guide_finder`, `mock_form`) | 100% original synthetic scenes, targets, copy, and deterministic geometric annotation verifiers in `internal/engine/tutor/`. |
| Permission Hygiene | Request minimal OS permissions per mode | M1 read-only `cmd/dive` requests only Screen Recording + optional Microphone (enforced by static AST Gates 2b/2c/2d); `packaging/macos/Info.plist.tmpl` omits unused `NSAppleEventsUsageDescription`. |

## 3. Approved Third-Party Dependencies

All third-party Go modules are declared explicitly in [`go.mod`](../go.mod) under permissive open-source licenses (MIT, BSD, ISC, Apache-2.0):

- `github.com/egoist/mygo v1.0.0-beta.14` (MIT) — native GPU UI framework
- `github.com/ebitengine/purego` (Apache-2.0) — zero-CGO native library bindings
- `github.com/coder/websocket` (ISC) — WebSocket client
- `github.com/modelcontextprotocol/go-sdk` (MIT) — official Go MCP SDK
- `modernc.org/sqlite` (BSD-3-Clause) — pure-Go SQLite engine
- `golang.org/x/sys` (BSD-3-Clause) — OS syscalls

## 4. Release Integrity & Code Signing

Official macOS releases are signed with Apple Developer ID and notarized via Apple Notary Service; Windows signing status (unsigned until a commercial/organization Authenticode certificate or Microsoft Store signing is configured, since `MITNC-1.0` is source-available rather than OSI-approved open source) and checksum verification procedures are published in [`CODE_SIGNING_POLICY.md`](CODE_SIGNING_POLICY.md).
