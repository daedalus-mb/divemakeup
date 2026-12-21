# ADR-0001: Dive Makeup Architecture Baseline (v2.4)

- **Status**: Accepted (M0 Baseline)
- **Date**: 2026-12-16
- **Module**: `github.com/web-casa/divemakeup` (originally Apache-2.0 at M0; relicensed to `MIT + NO CLAUDE License (MITNC-1.0)` / `LicenseRef-MITNC-1.0`, Source-Available, for releases after `v0.7.6`)

## Summary of Core Decisions

1. **Language & UI**: Go 1.27.5 + MyGo `v1.0.0-beta.13` 100% Native GPU UI (Zero WebView), `CGO_ENABLED=0` default release builds + `CGO_ENABLED=1 go test -race` dual-track CI. Native minimal helper components are allowed only if M0 falsification proves a critical OS API unreliable in pure Go.
2. **Phased Process Isolation**:
   - **M1 (Read-Only Tutor MVP)**: Single desktop binary `cmd/dive` physically excluding write-execution packages (`go list -deps` enforced).
   - **M1.5+ (Controlled Execution & MCP)**: Split into `cmd/dive` (UI) + `cmd/dive-approval` (isolated minimal approval window) + `cmd/dive-broker` (sole trusted `Safety Broker` & `InputExecutor` owner) + `cmd/dive-supervisor` (minimal watchdog releasing only `OwnedKeys` on crash) + `cmd/dive-runtime` + `cmd/dive-mcp`.
3. **Security & Consistency Control Plane**:
   - Monotonic atomic execution `Epoch` revoking stale proposals, annotations, approvals, and tool callbacks on any interruption, mode change, reconnect, lock, or topology shift.
   - Strong local IPC authentication (per-session secret + per-message nonce/HMAC + peer identity verification; never trust client-claimed `PrincipalID`).
   - `InputLedger` tracking only app-owned held keys/buttons (never blindly releasing user-held modifiers).
   - Multi-tile floating-point `CompositionLayout` geometry (`ModelToCompositionTile -> TileToDisplay -> DisplayToDesktop -> DesktopToOverlay`).
   - Six-state `Outcome` (`NotStarted/Rejected/Submitted/Verified/Failed/Unknown`); irreversible `Unknown` actions are never auto-retried.
4. **Streaming DSL, Four-Mode Model Matrix & DecisionEngine**:
   - Line-based streaming DSL (`internal/dsl`) separating read-only annotations (`circle/rect/line/polyline/arc/label/platter/clear` with `id` updates) from controlled execution actions.
   - Cloud M1 dual primaries: `Qwen3.8-Omni-Flash-Realtime` (196,608 input tokens, Workspace regional endpoint, cloud MCP disabled for writes) + `Gemini 4 Live` (1 FPS, `ContextWindowCompression`, 10-min `GoAway` rotation).
   - Audio M1: PTT default (server VAD disabled) + EnergyVAD & pure-Go `EchoGate` for headset/hands-free.
   - `DecisionEngine`: batched `Predicate/Choice/Score` with `Refusal` Fail-Closed upgrade semantics (`L0` local heuristics default).
5. **Privacy & Distribution**:
   - Active-display default with persistent border + explicit per-display opt-in for secondary thumbnails; unapproved displays physically cropped out.
   - macOS 14+ (`arm64`/`amd64`) via `web-casa` isolated Apple notarization CI; Windows 10 2004+/11 (`amd64`/`arm64`) self-signed for M0/M1 internal builds, planning Microsoft Store MSIX (`runFullTrust`) + CA-signed fallback.
