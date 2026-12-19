#!/usr/bin/env bash
set -euo pipefail

export GOTOOLCHAIN=local
if [[ -z "${GO_BIN:-}" ]]; then
  if [[ -x "${HOME}/.local/go1.27.5/bin/go" ]]; then
    GO_BIN="${HOME}/.local/go1.27.5/bin/go"
  else
    GO_BIN="$(command -v go)"
  fi
fi
if ! command -v "$GO_BIN" >/dev/null 2>&1; then
  echo "FAIL: configured GO_BIN ($GO_BIN) not found" >&2
  exit 1
fi
GOFMT_BIN="$(dirname "$GO_BIN")/gofmt"
if [[ ! -x "$GOFMT_BIN" ]]; then
  GOFMT_BIN="$(command -v gofmt)"
fi

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== Gate 0: Toolchain, pinned MyGo version, replace hygiene, QA build-tag guard, and gofmt ==="
if [[ "${GOFLAGS:-}" == *"qa_visible_for_blackbox"* ]]; then
  echo "FAIL [Gate0]: qa_visible_for_blackbox build tag is forbidden in GOFLAGS" >&2
  exit 1
fi
if grep -rnE -- '-tags[= ]+.*qa_visible_for_blackbox' Makefile .github/workflows/release.yml scripts/package_* 2>/dev/null; then
  echo "FAIL [Gate0]: qa_visible_for_blackbox build tag MUST NEVER appear in Makefile, release.yml, or packaging scripts" >&2
  exit 1
fi
actual_go="$("$GO_BIN" env GOVERSION)"
if [[ "$actual_go" != "go1.27.5" ]]; then
  echo "FAIL: expected Go version go1.27.5, got $actual_go" >&2
  exit 1
fi

mygo_version="$("$GO_BIN" list -m -f '{{.Version}}' github.com/egoist/mygo)"
if [[ "$mygo_version" != "v1.0.0-beta.14" ]]; then
  echo "FAIL: expected github.com/egoist/mygo v1.0.0-beta.14, got $mygo_version" >&2
  exit 1
fi

mygo_replace="$("$GO_BIN" list -m -f '{{if .Replace}}{{.Replace}}{{end}}' github.com/egoist/mygo)"
if [[ -n "$mygo_replace" ]]; then
  echo "FAIL: unapproved replace directive on github.com/egoist/mygo: $mygo_replace" >&2
  exit 1
fi
if grep -E '^[[:space:]]*replace[[:space:]]' go.mod >/dev/null 2>&1; then
  echo "FAIL: unapproved replace directive found in go.mod" >&2
  exit 1
fi

unformatted="$("$GOFMT_BIN" -l .)"
if [[ -n "$unformatted" ]]; then
  echo "FAIL: unformatted Go files detected:" >&2
  echo "$unformatted" >&2
  exit 1
fi
echo "PASS: Go=$actual_go, MyGo=$mygo_version, no replace directives, gofmt clean."

# Fail-fast helper: never silently pass when go list fails or returns an empty graph.
check_forbidden_deps() {
  local label="$1"
  local pattern="$2"
  shift 2
  local deps
  if ! deps="$("$GO_BIN" list -deps "$@")"; then
    echo "FAIL [$label]: go list -deps failed" >&2
    return 1
  fi
  if [[ -z "$deps" ]]; then
    echo "FAIL [$label]: empty dependency graph" >&2
    return 1
  fi
  local matches rc=0
  matches="$(grep -E "$pattern" <<<"$deps")" || rc=$?
  if [[ "$rc" -eq 0 ]]; then
    echo "FAIL [$label]: forbidden transitive dependency detected:" >&2
    echo "$matches" >&2
    return 1
  elif [[ "$rc" -ne 1 ]]; then
    echo "FAIL [$label]: grep exited with unexpected code $rc" >&2
    return 1
  fi
}

# Positive allowlist check for ADR-0002 / ADR-0004 read-only cmd/dive internal packages.
# internal/ipc is permitted transitively ONLY via AST-audited internal/uiclient (direct imports of internal/ipc by cmd/dive or internal/ui are strictly forbidden below).
M1_DIVE_ALLOWLIST_RE='^github\.com/web-casa/divemakeup/internal/(buildflags|domain|dsl|control|decision|config|media|skills|ui|uiclient|ipc|telemetry|ports|privacy|platform/observe|engine/tutor|engine/realtime|adapters/realtime/(qwen|gemini|openai|doubao|custom|mock)|adapters/mygo)($|/)'

check_dive_allowlist_selftest() {
  local bad_pkgs=(
    "github.com/web-casa/divemakeup/internal/broker"
    "github.com/web-casa/divemakeup/internal/platform/takeover"
    "github.com/web-casa/divemakeup/internal/input"
    "github.com/web-casa/divemakeup/internal/executor"
    "github.com/web-casa/divemakeup/internal/store"
    "github.com/web-casa/divemakeup/internal/mcpserver"
    "github.com/web-casa/divemakeup/internal/launcher"
    "github.com/web-casa/divemakeup/internal/adapters/realtime/unapproved"
    "modernc.org/sqlite"
  )
  for p in "${bad_pkgs[@]}"; do
    if grep -Eq "$M1_DIVE_ALLOWLIST_RE" <<<"$p"; then
      echo "FAIL [Gate2-Allowlist-SelfTest]: disallowed package $p matched M1 allowlist!" >&2
      return 1
    fi
  done
}

check_dive_internal_allowlist() {
  local label="$1"
  local deps
  if ! deps="$("$GO_BIN" list -deps ./cmd/dive)"; then
    echo "FAIL [$label]: go list -deps ./cmd/dive failed" >&2
    return 1
  fi
  local internal_deps
  internal_deps="$(grep -E '^github\.com/web-casa/divemakeup/internal/' <<<"$deps" || true)"
  if [[ -z "$internal_deps" ]]; then
    echo "FAIL [$label]: cmd/dive has no internal packages (unexpected)" >&2
    return 1
  fi
  local disallowed rc=0
  disallowed="$(grep -Ev "$M1_DIVE_ALLOWLIST_RE" <<<"$internal_deps")" || rc=$?
  if [[ "$rc" -eq 0 ]]; then
    echo "FAIL [$label]: cmd/dive links internal package outside ADR-0002 M1 read-only allowlist:" >&2
    echo "$disallowed" >&2
    return 1
  elif [[ "$rc" -ne 1 ]]; then
    echo "FAIL [$label]: grep exited with unexpected code $rc" >&2
    return 1
  fi
}

echo "=== Gate 2b/2c/2d: AST allowlist, pure-core, UI capability & M1 allowlist self-tests ==="
"$GO_BIN" run ./scripts/check_readonly_ast.go -self-test
check_dive_allowlist_selftest
echo "PASS: Gate 2b/2c/2d AST & ADR-0002 M1 allowlist self-tests passed."

ZERO_MYGO_PKGS=(
  ./internal/buildflags/...
  ./internal/domain/...
  ./internal/dsl/...
  ./internal/ports/...
  ./internal/decision/...
  ./internal/control/...
  ./internal/skills/...
  ./internal/ipc/...
  ./internal/uiclient/...
  ./internal/launcher/...
  ./internal/broker/...
  ./internal/executor/...
  ./internal/store/...
  ./internal/mcpserver/...
  ./internal/telemetry/...
  ./internal/privacy/...
  ./internal/platform/...
  ./cmd/dive-launcher
  ./cmd/dive-broker
  ./cmd/dive-supervisor
  ./cmd/dive-runtime
  ./cmd/dive-mcp
)
for opt_pkg in ./internal/config ./internal/media ./internal/engine ./internal/adapters/realtime; do
  if [[ -d "$opt_pkg" ]]; then
    ZERO_MYGO_PKGS+=("${opt_pkg}/...")
  fi
done

# Relational gate (Pi P1-5): Fail closed if ANY top-level package directory under ./internal/
# (other than explicitly UI-bound ./internal/ui and ./internal/adapters) is missing from ZERO_MYGO_PKGS.
check_internal_pkg_coverage() {
  local d base covered pkg
  for d in ./internal/*; do
    [[ -d "$d" ]] || continue
    base="$(basename "$d")"
    case "$base" in
      ui|adapters) continue ;;
    esac
    covered=0
    for pkg in "${ZERO_MYGO_PKGS[@]}"; do
      if [[ "$pkg" == "./internal/${base}/..." || "$pkg" == "./internal/${base}" ]]; then
        covered=1
        break
      fi
    done
    if [[ "$covered" -ne 1 ]]; then
      echo "FAIL [Gate1-Coverage]: ./internal/${base} is not registered in ZERO_MYGO_PKGS (fail-closed relational check)" >&2
      return 1
    fi
  done
  for d in ./internal/adapters/*; do
    [[ -d "$d" ]] || continue
    base="$(basename "$d")"
    [[ "$base" == "mygo" ]] && continue
    covered=0
    for pkg in "${ZERO_MYGO_PKGS[@]}"; do
      if [[ "$pkg" == "./internal/adapters/${base}/..." || "$pkg" == "./internal/adapters/${base}" ]]; then
        covered=1
        break
      fi
    done
    if [[ "$covered" -ne 1 ]]; then
      echo "FAIL [Gate1-Coverage]: ./internal/adapters/${base} is not registered in ZERO_MYGO_PKGS (fail-closed relational check)" >&2
      return 1
    fi
  done
}
check_internal_pkg_coverage

PURE_CORE_PATTERNS=(
  ./internal/buildflags/...
  ./internal/dsl/...
  ./internal/control/...
  ./internal/decision/...
  ./internal/skills/...
)
for opt_dir in ./internal/config ./internal/media ./internal/engine ./internal/adapters/realtime; do
  if [[ -d "$opt_dir" ]]; then
    PURE_CORE_PATTERNS+=("${opt_dir}/...")
  fi
done

TARGETS=(
  "darwin/arm64"
  "darwin/amd64"
  "windows/amd64"
  "windows/arm64"
  "linux/amd64"
  "linux/arm64"
)

EXPECTED_CMDS=(
  "dive"
  "dive-launcher"
  "dive-approval"
  "dive-broker"
  "dive-supervisor"
  "dive-runtime"
  "dive-mcp"
)

BUILD_DIR="$(mktemp -d)"
trap 'rm -rf -- "$BUILD_DIR"' EXIT

run_target_isolation_and_build() {
  local target="$1"
  local target_os="$2"
  local target_arch="$3"
  export GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0
  check_forbidden_deps "Gate1:${target}" '^github\.com/egoist/mygo($|/)' "${ZERO_MYGO_PKGS[@]}"
  check_forbidden_deps "Gate2:${target}" '^(github\.com/web-casa/divemakeup/internal/(broker|input|executor|store|mcpserver|launcher|platform/takeover)|modernc\.org/sqlite)($|/)' ./cmd/dive
  check_dive_internal_allowlist "Gate2-Allowlist:${target}"
  # ADR-0004 (Codex P2-14) + ADR-0006 (Pi P1-5): Verify across the ENTIRE transitive dependency graph of ./cmd/dive that:
  # (a) ZERO project packages under github.com/web-casa/divemakeup/ directly import os/exec;
  # (b) the ONLY package with a direct import of internal/ipc is the AST-audited internal/uiclient gateway!
  local dive_graph_edges project_exec_importers ipc_importers dive_imports direct_mygo ui_go_files out_dir ext cmd built_count
  if ! dive_graph_edges="$("$GO_BIN" list -deps -f '{{.ImportPath}} -> {{range .Imports}}{{.}} {{end}}' ./cmd/dive)"; then
    echo "FAIL [Gate2-ADR0004:${target}]: go list dependency edges for ./cmd/dive failed" >&2
    exit 1
  fi
  if [[ -z "$dive_graph_edges" ]]; then
    echo "FAIL [Gate2-ADR0004:${target}]: empty dependency edge graph for ./cmd/dive" >&2
    exit 1
  fi
  project_exec_importers="$(awk '/^github\.com\/web-casa\/divemakeup\/.* -> .* os\/exec( |$)/ { print $1 }' <<<"$dive_graph_edges" | sort -u)"
  if [[ -n "$project_exec_importers" ]]; then
    echo "FAIL [Gate2-NoExec:${target}]: Dive Makeup packages linked into ./cmd/dive MUST NEVER import os/exec:" >&2
    echo "$project_exec_importers" >&2
    exit 1
  fi
  ipc_importers="$(awk '/ -> .*github\.com\/web-casa\/divemakeup\/internal\/ipc(\/|[[:space:]]|$)/ { print $1 }' <<<"$dive_graph_edges" | sort -u)"
  if [[ "$ipc_importers" != "github.com/web-casa/divemakeup/internal/uiclient" ]]; then
    echo "FAIL [Gate2-ADR0004:${target}]: internal/ipc MUST be directly imported ONLY by internal/uiclient; actual importers:" >&2
    echo "$ipc_importers" >&2
    exit 1
  fi
  # Gate 2e (Codex P1-6 & P2-6 & ADR-0004): Proposers & Launcher NEVER link broker/executor/input/takeover, internal/store, or modernc.org/sqlite directly.
  check_forbidden_deps "Gate2e-Proposer:${target}" '^(github\.com/web-casa/divemakeup/internal/(broker|input|executor|store|platform/takeover)|modernc\.org/sqlite)($|/)' ./cmd/dive-launcher ./internal/launcher/... ./cmd/dive-runtime ./cmd/dive-mcp ./internal/engine/classic/... ./internal/mcpserver/...
  # Verify cmd/dive never directly imports github.com/egoist/mygo (must route through Gate2d-checked internal/ui).
  if ! dive_imports="$("$GO_BIN" list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./cmd/dive)"; then
    echo "FAIL [Gate2d:${target}]: go list imports for ./cmd/dive failed" >&2
    exit 1
  fi
  direct_mygo="$(grep -E '^github\.com/egoist/mygo($|/)' <<<"$dive_imports" || true)"
  if [[ -n "$direct_mygo" ]]; then
    echo "FAIL [Gate2d:${target}]: cmd/dive directly imports MyGo (route via internal/ui): $direct_mygo" >&2
    exit 1
  fi
  check_forbidden_deps "Gate3:${target}" '^(github\.com/web-casa/divemakeup/internal/(dsl|skills|ui|uiclient|launcher|broker|ports|privacy|platform|executor|store|mcpserver)|modernc\.org/sqlite)($|/)' ./cmd/dive-approval
  ui_go_files="$("$GO_BIN" list -f '{{range .GoFiles}}{{.}}{{"\n"}}{{end}}' ./internal/ui)"
  if grep -qx "content_protection_qa.go" <<<"$ui_go_files"; then
    echo "FAIL [Gate3-QATag:${target}]: content_protection_qa.go leaked into default build of ./internal/ui" >&2
    exit 1
  fi

  out_dir="${BUILD_DIR}/${target_os}-${target_arch}"
  mkdir -p "$out_dir"
  if [[ "$target_os" == "windows" ]]; then
    "$GO_BIN" build -ldflags="-H=windowsgui" -o "${out_dir}/" ./cmd/dive ./cmd/dive-approval ./cmd/dive-launcher
    "$GO_BIN" build -o "${out_dir}/" ./cmd/dive-broker ./cmd/dive-supervisor ./cmd/dive-runtime ./cmd/dive-mcp
  else
    "$GO_BIN" build -o "${out_dir}/" ./cmd/...
  fi

  ext=""
  if [[ "$target_os" == "windows" ]]; then
    ext=".exe"
  fi
  for cmd in "${EXPECTED_CMDS[@]}"; do
    if [[ ! -f "${out_dir}/${cmd}${ext}" ]]; then
      echo "FAIL [Gate4:${target}]: missing expected binary ${cmd}${ext}" >&2
      exit 1
    fi
  done
  built_count="$(find "$out_dir" -maxdepth 1 -type f | wc -l | tr -d ' ')"
  if [[ "$built_count" -ne "${#EXPECTED_CMDS[@]}" ]]; then
    echo "FAIL [Gate4:${target}]: expected ${#EXPECTED_CMDS[@]} binaries, found ${built_count}" >&2
    exit 1
  fi
}

echo "=== Gates 1-4: Per-target dependency isolation (incl. Gate 2e proposer isolation), AST check + CGO_ENABLED=0 6-arch build ==="
for target in "${TARGETS[@]}"; do
  target_os="${target%/*}"
  target_arch="${target#*/}"
  echo "  -> checking isolation, AST allowlist, pure-core & building for ${target_os}/${target_arch} (CGO_ENABLED=0)"
  # Checked variable capture (no unchecked process substitution) so any go list failure fails fast (Codex P2).
  readonly_out="$(GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0 "$GO_BIN" list -f '{{.Dir}}' ./internal/platform/observe/... ./internal/privacy/...)"
  mapfile -t readonly_dirs <<<"$readonly_out"
  if [[ -z "$readonly_out" || "${#readonly_dirs[@]}" -eq 0 ]]; then
    echo "FAIL [Gate2b:${target}]: empty readonly-ffi package list" >&2
    exit 1
  fi
  pure_core_out="$(GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0 "$GO_BIN" list -f '{{.Dir}}' "${PURE_CORE_PATTERNS[@]}")"
  mapfile -t pure_core_dirs <<<"$pure_core_out"
  if [[ -z "$pure_core_out" || "${#pure_core_dirs[@]}" -eq 0 ]]; then
    echo "FAIL [Gate2c:${target}]: empty pure-core package list" >&2
    exit 1
  fi
  ui_mygo_out="$(GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0 "$GO_BIN" list -f '{{.Dir}}' ./internal/ui/... ./internal/adapters/mygo/... ./cmd/dive)"
  mapfile -t ui_mygo_dirs <<<"$ui_mygo_out"
  if [[ -z "$ui_mygo_out" || "${#ui_mygo_dirs[@]}" -eq 0 ]]; then
    echo "FAIL [Gate2d:${target}]: empty ui/mygo package list" >&2
    exit 1
  fi
  uiclient_out="$(GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0 "$GO_BIN" list -f '{{.Dir}}' ./internal/uiclient/...)"
  mapfile -t uiclient_dirs <<<"$uiclient_out"
  if [[ -z "$uiclient_out" || "${#uiclient_dirs[@]}" -eq 0 ]]; then
    echo "FAIL [Gate2d-uiclient:${target}]: empty uiclient package list" >&2
    exit 1
  fi
  "$GO_BIN" run ./scripts/check_readonly_ast.go -mode readonly-ffi -goos "$target_os" -goarch "$target_arch" "${readonly_dirs[@]}"
  "$GO_BIN" run ./scripts/check_readonly_ast.go -mode pure-core -goos "$target_os" -goarch "$target_arch" "${pure_core_dirs[@]}"
  "$GO_BIN" run ./scripts/check_readonly_ast.go -mode mygo-ui-allowlist -goos "$target_os" -goarch "$target_arch" "${ui_mygo_dirs[@]}"
  "$GO_BIN" run ./scripts/check_readonly_ast.go -mode uiclient-readonly -goos "$target_os" -goarch "$target_arch" "${uiclient_dirs[@]}"
  (run_target_isolation_and_build "$target" "$target_os" "$target_arch")
done
echo "PASS: All ${#TARGETS[@]} targets passed isolation gates, AST read-only allowlist, and produced all 7 CGO_ENABLED=0 binaries."

echo "=== Gate 5a: Unit tests (CGO_ENABLED=0) ==="
CGO_ENABLED=0 "$GO_BIN" test -count=1 ./...

echo "=== Gate 5b: Race detector tests (CGO_ENABLED=1 -race) ==="
CGO_ENABLED=1 "$GO_BIN" test -race -count=1 ./...

echo "=== Gate 6: go vet ==="
"$GO_BIN" vet ./...

echo "=== Gate 7: Store channel verification (-tags=mygo_appstore,mas 0-SPI + -tags=msstore + mutual-exclusion) ==="
if CGO_ENABLED=0 "$GO_BIN" build -tags="mas,msstore" ./internal/buildflags >/dev/null 2>&1; then
  echo "FAIL [Gate7-Mutex]: combining mas and msstore build tags MUST fail compilation" >&2
  exit 1
fi
run_mas_gate7_arch() {
  local mas_arch="$1"
  local mas_out="${BUILD_DIR}/mas-darwin-${mas_arch}"
  export GOOS=darwin GOARCH="$mas_arch" CGO_ENABLED=0
  check_forbidden_deps "Gate7-MAS-Gate1:darwin/${mas_arch}" '^github\.com/egoist/mygo($|/)' -tags="mygo_appstore,mas" "${ZERO_MYGO_PKGS[@]}"
  check_forbidden_deps "Gate7-MAS-Gate2:darwin/${mas_arch}" '^(github\.com/web-casa/divemakeup/internal/(broker|input|executor|store|mcpserver|launcher|platform/takeover)|modernc\.org/sqlite)($|/)' -tags="mygo_appstore,mas" ./cmd/dive
  check_forbidden_deps "Gate7-MAS-Runtime-NoExec:darwin/${mas_arch}" '^os/exec($|/)' -tags="mygo_appstore,mas" ./cmd/dive-runtime
  mkdir -p "$mas_out"
  "$GO_BIN" build -trimpath -tags="mygo_appstore,mas" -o "${mas_out}/dive" ./cmd/dive
  "$GO_BIN" build -trimpath -tags="mygo_appstore,mas" -o "${mas_out}/dive-runtime" ./cmd/dive-runtime
  GO_BIN="$GO_BIN" python3 - "${mas_out}/dive" <<'PY'
import os, re, subprocess, sys
go_bin = os.environ["GO_BIN"]
mygo_dir = subprocess.check_output([go_bin, "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo"], text=True).strip()
spi_names = re.findall(r'=\s*"([^"]+)"', open(os.path.join(mygo_dir, "internal/darwin/spi.go"), encoding="utf-8").read())
extra = [
    "CGSMainConnectionID", "SLSMainConnectionID", "CGSSet", "SLSSet",
    "CGSGet", "SLSGet", "SkyLight", "PrivateFrameworks", "_cornerMask",
    "NSViewCornerRadii", "CGWindowListCreateImage", "CGDisplayCreateImage",
]
blob = open(sys.argv[1], "rb").read()
hits = [n for n in spi_names + extra if n.encode("utf-8") in blob]
if hits:
    print(f"FAIL [Gate7-MAS-SPI]: {len(hits)} private/forbidden SPI hits in {sys.argv[1]}: {hits[:10]}", file=sys.stderr)
    sys.exit(1)
print(f"     0-SPI verified ({len(spi_names) + len(extra)} symbols scanned, 0 hits)")
PY
}

run_msstore_gate7_arch() {
  local ms_arch="$1"
  local ms_out="${BUILD_DIR}/msstore-windows-${ms_arch}"
  export GOOS=windows GOARCH="$ms_arch" CGO_ENABLED=0
  check_forbidden_deps "Gate7-MSStore-Gate1:windows/${ms_arch}" '^github\.com/egoist/mygo($|/)' -tags="msstore" "${ZERO_MYGO_PKGS[@]}"
  check_forbidden_deps "Gate7-MSStore-Gate2:windows/${ms_arch}" '^(github\.com/web-casa/divemakeup/internal/(broker|input|executor|store|mcpserver|launcher|platform/takeover)|modernc\.org/sqlite)($|/)' -tags="msstore" ./cmd/dive
  check_forbidden_deps "Gate7-MSStore-Gate2e:windows/${ms_arch}" '^(github\.com/web-casa/divemakeup/internal/(broker|input|executor|store|platform/takeover)|modernc\.org/sqlite)($|/)' -tags="msstore" ./cmd/dive-launcher ./internal/launcher/... ./cmd/dive-runtime ./cmd/dive-mcp ./internal/engine/classic/... ./internal/mcpserver/...
  check_forbidden_deps "Gate7-MSStore-Runtime-NoExec:windows/${ms_arch}" '^os/exec($|/)' -tags="msstore" ./cmd/dive-runtime
  check_forbidden_deps "Gate7-MSStore-Gate3:windows/${ms_arch}" '^(github\.com/web-casa/divemakeup/internal/(dsl|skills|ui|uiclient|launcher|broker|ports|privacy|platform|executor|store|mcpserver)|modernc\.org/sqlite)($|/)' -tags="msstore" ./cmd/dive-approval
  mkdir -p "$ms_out"
  "$GO_BIN" build -trimpath -tags="msstore" -ldflags="-H=windowsgui" -o "${ms_out}/" ./cmd/dive ./cmd/dive-approval ./cmd/dive-launcher
  "$GO_BIN" build -trimpath -tags="msstore" -o "${ms_out}/" ./cmd/dive-broker ./cmd/dive-supervisor ./cmd/dive-runtime ./cmd/dive-mcp
}

for mas_arch in arm64 amd64; do
  echo "  -> checking MAS build & 0-SPI byte-scan for darwin/${mas_arch} (-tags=mygo_appstore,mas)"
  (run_mas_gate7_arch "$mas_arch")
done
for ms_arch in amd64 arm64; do
  echo "  -> checking Microsoft Store build for windows/${ms_arch} (-tags=msstore)"
  (run_msstore_gate7_arch "$ms_arch")
done
echo "  -> running store-channel unit tests (-tags=mas and -tags=msstore)"
CGO_ENABLED=0 "$GO_BIN" test -tags="mas" -count=1 ./internal/buildflags ./internal/config ./internal/media/speech ./internal/launcher
CGO_ENABLED=0 "$GO_BIN" test -tags="msstore" -count=1 ./internal/buildflags ./internal/config ./internal/media/speech ./internal/launcher
echo "PASS: Store channel builds, 0-SPI scan, mutual-exclusion, and store unit tests passed."

echo "=== ALL M0-M3 + ADR-0004 + STORE GATES (0-7 + 2b/2c/2d/2e) PASSED ==="
