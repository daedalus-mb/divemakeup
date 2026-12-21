# ADR-0004: Unified Process Launcher (`cmd/dive-launcher`), Narrow Read-Only `uiclient`, and Packaging Boundaries

- **Status**: Accepted
- **Date**: 2026-12-17
- **Extends**: `ADR-0002` (M1 Read-Only Boundaries), `ADR-0003` (M1.5 Controlled Execution & SafetyBroker)

## Context

`ADR-0002` and `ADR-0003` established strict process and package isolation between the read-only desktop companion (`cmd/dive`) and the controlled execution stack (`cmd/dive-broker`, `cmd/dive-approval`, `cmd/dive-supervisor`, `cmd/dive-runtime`, `cmd/dive-mcp`). To deliver a single double-clickable desktop application on macOS (`DiveMakeup.app`) and Windows (`Dive Makeup`) that boots in 100% read-only Tutor mode by default, lets users opt into controlled execution after fresh explicit consent, surfaces read-only task Replay inside the native GPU UI, and provides zero-friction emergency stop without weakening write isolation, Dive Makeup introduces an independent zero-MyGo orchestrator (`cmd/dive-launcher`) and a narrowly typed read-only UI client package (`internal/uiclient`).

## Architectural Decisions

### 1. Narrow Read-Only Client (`internal/uiclient`) — `cmd/dive` Remains Zero-Write
- `./cmd/dive` and `./internal/ui` MUST STILL NEVER directly import `internal/ipc`, `internal/broker`, `internal/executor`, `internal/input`, `internal/platform/takeover`, `internal/store`, `internal/mcpserver`, `internal/launcher`, or `modernc.org/sqlite`.
- `./internal/uiclient` is added to the ADR-0002/0004 read-only allowlist (and is itself in `ZERO_MYGO_PKGS` Gate 1). It wraps `internal/ipc` internally to expose **exclusively** typed read-only, emergency-stop, user-confirmed scoped data cleanup, and launcher mode-intent methods:
  - Broker surface (`RoleUI`): `BrokerStatus`, `ListTasks`, `ListTaskSteps` (paginated & schema-validated), `ReadVFS`, `EmergencyStop`, `ClearDataScope` (`MsgDataClear`, requires explicit `UserConfirmed: true` and strict `ClearScope` enum allowlist; never allows arbitrary SQL or file writes).
  - Launcher control surface (`RoleUI`): `RequestEnableExecution(consentAck)`, `RequestDisableExecution()`, `LauncherStatus()`, `RevealAppInFinder` (`MsgUserIntent` with `reveal_app_in_finder` for macOS `.app` bundle self-reveal via `dive-launcher`, keeping `cmd/dive` zero `os/exec` and zero `mygo.Shell`), controlled user-triggered task intents (`run_exec_task`, `exec_task_status`, `cancel_exec_task` via `MsgUserIntent`, strictly when `controlled_exec` mode is active and double-confirmed by the user), and narrow read-only `CLIBridge` (`MsgCLIBridge`, wire `"cli.bridge"`).
- **Authoritative Server-Side Enforcement**:
  - `RoleUI` in `internal/ipc/auth.go` and `internal/broker/ipc_daemon.go` is strictly read-only + emergency-stop + user-confirmed scoped cleanup (`MsgBrokerStatus`, `MsgTaskList`, `MsgTaskSteps`, `MsgVFSRead`, `MsgEmergencyStop`, `MsgDataClear`). All task-mutation, desktop-execution, action-result polling (`MsgActionResult`), and VFS-patch privileges remain forbidden for `RoleUI` (Codex P0-3).
  - `MsgUserIntent` (including `reveal_app_in_finder`, `run_exec_task`, `exec_task_status`, and `cancel_exec_task`) and `MsgCLIBridge` (`"cli.bridge"`) are accepted ONLY by `cmd/dive-launcher`'s local control server strictly from `RoleUI` (never from `RoleRuntime`, `RoleApproval`, or `RoleMCP`, and never by `SafetyBroker`).
  - Controlled task execution intents (`run_exec_task`, `exec_task_status`, `cancel_exec_task`) are strictly refused unless `dive-launcher` is already in `controlled_exec` mode after explicit user double-confirmation. `dive-launcher` spawns `dive-runtime -stdin-bootstrap` asynchronously (single active generation-bound job, passing the PID-bound `RoleRuntime` ticket path and prompt strictly over an inherited stdin pipe — never in argv or logs), keeping all OS write execution isolated exclusively inside `dive-broker` + `cmd/dive-approval`. Task prompts submitted via `run_exec_task` are persisted in the broker-owned durable SQLite task record (`tasks` table) for Replay/resume disclosure and remain removable via user-confirmed `MsgDataClear`.
  - On non-Store builds (`!mas && !msstore`), `cmd/dive-launcher` forwards `MsgCLIBridge` requests exclusively to a lazily spawned read-only `dive-runtime -readonly-bridge` helper (zero write leases, zero `MsgTaskCreate`/`MsgActionProposal`, and zero `internal/broker` link). On Store builds (`mas` / `msstore`), CLI bridge subprocess spawning is compiled out fail-closed (verified by Gate 7).
- **Positive AST Verification**: `scripts/check_readonly_ast.go` enforces that `internal/uiclient` only invokes allowlisted read-only/emergency/intent message constants (`MsgUserIntent`, `MsgBrokerStatus`, `MsgTaskList`, `MsgTaskSteps`, `MsgVFSRead`, `MsgEmergencyStop`, `MsgDataClear`, `MsgCLIBridge`) and NEVER references `MsgActionResult`, `MsgActionProposal`, `MsgTaskCreate`, or any write-lease, approval, provisioning, step-write, or VFS-patch constants.

### 2. Authenticated Process Orchestration (`cmd/dive-launcher` & `RoleLauncher`)
- **`cmd/dive-launcher`** and **`internal/launcher`** are zero-MyGo (Gate 1) and forbidden from importing `internal/broker`, `internal/executor`, `internal/input`, `internal/store`, `internal/platform/takeover`, or `modernc.org/sqlite` (Gate 2e).
- **Default M1 Read-Only Launch**: Launching `dive-launcher` starts ONLY `cmd/dive` in M1 read-only Tutor mode plus `dive-launcher`'s own short-path AF_UNIX control socket. `dive-broker`, `dive-approval`, and `dive-supervisor` are NOT spawned until the user explicitly confirms execution consent (GUI double confirmation or CLI `--accept-execution-consent`).
- **Inherited Pipe Bootstrap (Zero Disk Bootstrap Ticket — Codex P0-1)**:
  - When starting `dive-broker -serve`, `dive-launcher` creates a private anonymous pipe passing a 32-byte CSPRNG secret + launcher identity metadata directly over `stdin` (`-launcher-stdin-bootstrap`). `dive-broker` reads and zeroes the bootstrap payload once, independently verifies its actual OS parent process / peer identity, and registers that parent as the sole `domain.RoleLauncher`.
- **Strict Role-to-Executable Provisioning (`MsgProvisionPeer` — Codex P0-2)**:
  - Only the sole authenticated `RoleLauncher` may invoke `MsgProvisionPeer`.
  - `SafetyBroker` enforces an exact **Role → sibling executable basename** allowlist (`RoleApproval -> dive-approval`, `RoleSupervisor -> dive-supervisor`, `RoleUI -> dive`, `RoleRuntime -> dive-runtime`, `RoleMCP -> dive-mcp`), verifies that the executable lives in the exact trusted sibling binary directory (no symlinks/reparse points), assigns the `PrincipalID` server-side, enforces singleton `RoleApproval`, and writes an exclusive (`O_CREATE|O_EXCL`, `0600`, TTL-bounded) ticket file inside a broker-owned private session directory (never returning raw secrets over IPC).
- **Mutual HMAC Authentication**: `ipc.Server` signs responses with the principal's session secret bound to `RequestID`; `ipc.Client` verifies response HMACs before trusting status, readiness, or shutdown acknowledgements.
- **Short AF_UNIX Paths**: Runtime directories are validated to keep every socket path `<= 96` UTF-8 bytes (safely below Darwin's 103-byte and Windows' 107-byte `sun_path` limits).

### 3. Latched Drain, Ordered Cross-Platform Shutdown & Crash Safety
- **Latched Draining State**: `SafetyBroker.BeginDrainAndShutdown` latches `draining = true` permanently (rejecting all new leases, proposals, and peer provisioning), revokes the active epoch, cancels in-flight OS dispatch, confirms `InputLedger` cleanup, and exits cleanly upon `MsgBrokerShutdown` (or immediately if `RoleLauncher` disconnects).
- **Cross-Platform Shutdown Ordering**: Never relies on `SIGTERM` on Windows. Order:
  1. Stop untrusted proposers (`dive-runtime` / `dive-mcp`).
  2. Send authenticated `MsgBrokerShutdown` to `dive-broker` and wait for latched drain + clean exit.
  3. Keep `dive-supervisor` alive throughout broker exit so any broker crash triggers automatic `InputLedger` recovery; stop `dive-approval` and `dive-supervisor` only after broker exit and clean ledger state are confirmed.
- **Orphan Protection**: Windows attaches UI/approval/proposer children (NOT `dive-supervisor`) to a `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` Job Object; Unix children monitor parent liveness and exit cleanly if orphaned.
- **Persistent Approval & Capture Exclusion**: `cmd/dive-approval` handles repeated sequential challenges across the execution session, and `dive-launcher` propagates the live `dive-approval` PID to `cmd/dive` so capture-side own-window exclusion covers the approval window too.

### 4. Reproducible Packaging & CI/Release Policy
- Clean-Room procedurally generated icons (`scripts/gen_icons.go`), macOS `.app`/`.dmg` bottom-up signing (`scripts/package_macos.sh`, never `--deep`, `-dev-adhoc` suffix when unsigned), Windows portable `.zip` + MSIX (`AppxManifest.xml` with 4-part version, `runFullTrust` + `microphone`, single `dive-launcher.exe` Start Menu entry), and GitHub Actions CI/Release with protected `release` environment signing secrets.

## v0.7.6 Amendment

- **Direct-Build Controlled Execution Default**: Non-MAS builds (`!buildflags.DisableControlledExecution`) default to `Execution.StartupMode = "auto"` (`controlled_exec`) and `ApprovalTierRelaxedSafe` (`"relaxed_safe"`), while keeping all non-disableable hard-floor checks active across every tier (no `"never"` bypass tier exists).
- **User-Selectable Mode & Tier**: Users can switch startup mode (`"auto"`, `"approval"`, `"readonly"`) and approval tier (`"relaxed_safe"`, `"standard"`, `"strict"`) from Control Center, QuickSettings, and LiveBar. Empty v0.7.5 `execution` fields migrate to `"auto"` + `"relaxed_safe"` (or `"standard"` when `startup_mode` is `"approval"`).
- **RoleLauncher-Only Tier Switching (`MsgSetApprovalTier`)**: `broker.set_approval_tier` (`ipc.MsgSetApprovalTier`) is restricted strictly to the sole authenticated `domain.RoleLauncher` principal. `RoleUI`, `RoleRuntime`, `RoleMCP`, `RoleApproval`, and `RoleSupervisor` are denied fail-closed. Forbidden tiers (including `"never"`) and updates while draining are rejected. `dive-broker -approval-tier=relaxed_safe` is permitted only with `-serve` and `-launcher-stdin-bootstrap=true`.
- **Allowlisted OS Execution Settings Intent**: `open_os_execution_settings` is strictly allowlisted inside `cmd/dive-launcher` (never arbitrary shell execution from `cmd/dive`), preserving the zero-`os/exec` guarantee on `cmd/dive`.
- **MAS Read-Only Guarantee**: Mac App Store builds (`buildflags.DisableControlledExecution == true`) remain strictly Read-Only; `ExecutionConfig.EffectiveStartupMode()` unconditionally returns `ExecutionModeReadOnly`.
