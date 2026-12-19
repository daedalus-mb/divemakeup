# ADR-0006: Official CLI Subscription Bridge Trust Boundary (`cmd/dive-runtime` Only)

- **Status**: Accepted (`v0.3.0`, Phase 1; extended `v0.7.0` for Tier-1 + opt-in Tier-2 ACP bridges & Store exclusion)
- **Context**: Users with existing coding/AI subscriptions want optional zero-API-key planner access via officially installed CLI tools without violating vendor ToS or reverse-engineering private undocumented consumer endpoints. Supported engines are split into:
  - **Tier-1 (primary, read-only tool-disabled)**: `codex`, `opencode`, `claude`, `pi`.
  - **Tier-2 (opt-in ACP v1)**: `agy`, `kimi`, `cursor`, `copilot`, `gemini`, `qoder`, `codebuddy`, `qwen-code`.
- **Threat Model**: Screen content and window titles are **untrusted input** susceptible to indirect prompt injection. General-purpose coding CLIs ship with file-write, shell-execution, and web-access tools enabled by default. Passing untrusted desktop observations into an unconstrained CLI would convert prompt injection into arbitrary local code execution (RCE).

## Decision

1. **Strict Process, Binary & Store Compile-Time Isolation**:
   - All CLI subscription bridge code MUST reside exclusively in `./cmd/dive-runtime` (never inside `./cmd/dive`, `./internal/ui`, `./internal/config`, `./internal/media`, `./internal/decision`, or any `PURE_CORE_PATTERNS` package).
   - `./cmd/dive` MUST NEVER transitively import `os/exec` (enforced across every release target by Gate `Gate2-NoExec` in `scripts/check_gates.sh`).
   - All subprocess-spawning CLI bridge code in `./cmd/dive-runtime` MUST be gated behind `//go:build !mas && !msstore` (with fail-closed Store stubs for `mas` and `msstore`). Gate 7 (`Gate7-MAS-Runtime-NoExec` for `darwin/{arm64,amd64}` under `-tags="mygo_appstore,mas"` and `Gate7-MSStore-Runtime-NoExec` for `windows/{amd64,arm64}` under `-tags="msstore"`) builds `./cmd/dive-runtime` and verifies `os/exec` is absent from its transitive dependency graph.
   - Read-only UI requests reach the bridge solely via `RoleUI` -> `dive-launcher` (`ipc.MsgCLIBridge`, per `ADR-0004`) -> lazily spawned `dive-runtime -readonly-bridge` (zero write leases, zero `MsgTaskCreate`/`MsgActionProposal`, zero `internal/broker` link).
   - CLI bridges NEVER acquire OS write leases directly; they only propose structured text/action plans back into `cmd/dive-runtime`, which routes every OS write through `SafetyBroker` + independent `cmd/dive-approval`.

2. **Mandatory Tool-Disabling, ACP v1 Fail-Closed Denial & Capability Probes**:
   - **Tier-1 CLIs (`codex`, `opencode`, `claude`, `pi`)**:
     - **Codex CLI (`codex app-server --stdio`)**: Must launch with explicit read-only sandbox flags (`sandbox: "read-only"`, `web_search: "disabled"`, `features.shell_tool: false`, `features.apps: false`) and strip all API keys from the child environment.
     - **Claude CLI (`claude`)**: Before any invocation, `cmd/dive-runtime` MUST probe `claude --help` with boundary-aware token checks to confirm the installed binary supports ALL of `--tools`, `--permission-mode`, `--strict-mcp-config`, `--mcp-config`, and `--disable-slash-commands`. If any flag is unsupported or indeterminate, the bridge MUST **fail closed** and refuse to start. Invocations MUST pass `--print --tools "" --permission-mode plan --output-format json --strict-mcp-config --mcp-config <empty-mcp.json> --disable-slash-commands`.
     - **OpenCode & Pi (`opencode`, `pi`)**: Must launch with explicit read-only / tool-disabled configuration and pass fail-closed capability probing before sending untrusted observations.
   - **Tier-2 Opt-In ACP v1 CLIs (`agy`, `kimi`, `cursor`, `copilot`, `gemini`, `qoder`, `codebuddy`, `qwen-code`)**:
     - Disabled by default; require explicit user opt-in and local binary verification.
     - On any ACP v1 permission request, the bridge MUST answer `selected` using the protocol's reject `optionId` (or `cancelled` if no safe reject option is offered) and immediately **kill the child process on any violation**, unexpected tool execution attempt, or malformed protocol frame.
   - **Private Undocumented Endpoints Forbidden**: Calling reverse-engineered consumer endpoints (e.g., `chatgpt.com/realtime/sd` or `backend-api/codex/responses`) is strictly prohibited under Clean-Room & vendor-compliance policy.

3. **Prompt Transport, Screenshot Privacy Certification & Environment Hygiene**:
   - **Stdin/File-Only Prompt Passing**: Prompts and untrusted observations MUST be passed exclusively via child `stdin` or a private `0600` temporary file (cleaned up after completion). Passing prompt or proposal payloads via command-line argv (including rejecting `-proposal-json` argv flags) is strictly forbidden to prevent local process-listing disclosure and argument-length smuggling.
   - **M1 Privacy Pipeline Certification for Screenshots**: Any screenshot attached to a CLI bridge request MUST first pass the M1 privacy pipeline (own-window exclusion, sensitive-window/region redaction, and explicit certification state); uncertified or unredacted screenshots MUST be rejected fail-closed.
   - Child processes MUST be launched with `minimalChildEnv()` stripping all `*_API_KEY`, `*_TOKEN`, `*_SECRET`, `OPENAI_*`, `ANTHROPIC_*`, `GEMINI_*`, `QWEN_*`, and `CF_*` environment variables while retaining only minimal OS locale/home/path variables needed by the CLI's own authenticated session.
   - Child working directory MUST be set to a dedicated empty read-only directory (`0500` on Unix) so accidental relative-path writes fail at the OS layer.
   - Single-turn ephemeral CLI bridge invocations compute SHA-256 digests for bounded attachment integrity verification and audit (rather than skipping attachments across independent single-turn processes; `FrameDeduper` tracks the last digest within a single process only); child stdout/stderr are strictly length-bounded and parsed as structured JSON with zero raw secret logging.

## Consequences

- `cmd/dive` remains 100% pure read-only with zero `os/exec` transitive dependencies.
- Subscription CLI users gain a safe, vendor-compliant planner path while indirect prompt injection cannot escalate into shell or filesystem execution.
