//go:build !mas && !msstore

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestS17MinimalChildEnvStripsAllSecretsAndFrameDeduper(t *testing.T) {
	rawEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/alice",
		"LANG=en_US.UTF-8",
		"OPENAI_API_KEY=sk-proj-secret123",
		"ANTHROPIC_API_KEY=sk-ant-secret456",
		"GEMINI_API_KEY=AIzaSecret789",
		"QWENAI_DIVE_KEY=sk-qwen-secret",
		"CF_API_TOKEN=cf-secret",
		"GITHUB_TOKEN=ghp_secret",
		"CUSTOM_SECRET=topsecret",
	}
	clean := MinimalChildEnv(rawEnv)
	joined := strings.Join(clean, "\n")
	for _, forbidden := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "QWENAI_DIVE_KEY", "CF_API_TOKEN", "GITHUB_TOKEN", "CUSTOM_SECRET", "sk-proj-", "sk-ant-", "AIza"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("S17 FAIL: secret env leaked into MinimalChildEnv: %q", forbidden)
		}
	}
	if !strings.Contains(joined, "PATH=/usr/bin:/bin") || !strings.Contains(joined, "HOME=/home/alice") {
		t.Fatalf("expected baseline PATH/HOME preserved, got %q", joined)
	}

	// Verify Codex read-only flags explicitly lock sandbox + disable shell/web/apps.
	args := strings.Join(CodexReadOnlyArgs(), " ")
	for _, must := range []string{`sandbox_mode="read-only"`, `web_search="disabled"`, `features.shell_tool=false`, `features.apps=false`} {
		if !strings.Contains(args, must) {
			t.Fatalf("S17 FAIL: CodexReadOnlyArgs missing mandatory safety flag %q", must)
		}
	}

	// Verify SHA-256 frame deduplication.
	ded := &FrameDeduper{}
	h1, dup1 := ded.CheckAndMark([]byte("frame-A"))
	h2, dup2 := ded.CheckAndMark([]byte("frame-A"))
	h3, dup3 := ded.CheckAndMark([]byte("frame-B"))
	if dup1 || !dup2 || dup3 || h1 != h2 || h2 == h3 {
		t.Fatalf("unexpected deduper behavior: dup=(%v,%v,%v)", dup1, dup2, dup3)
	}
}

func TestS18ClaudeCLIBridgeFailsClosedWithoutToolLockAndRunsReadOnlyWhenSupported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub test runs on Unix/Linux/macOS")
	}
	dir := t.TempDir()

	// 1. Unsafe CLI lacking --tools flag MUST fail closed!
	unsafeBin := filepath.Join(dir, "fake-claude-unsafe")
	if err := os.WriteFile(unsafeBin, []byte("#!/bin/sh\necho 'usage: claude --print'\n"), 0o755); err != nil {
		t.Fatalf("write unsafe stub: %v", err)
	}
	unsafeBridge := &ClaudeCLIBridge{BinaryPath: unsafeBin}
	if _, err := unsafeBridge.PlanOnce(context.Background(), "hello"); !errors.Is(err, ErrCLIToolLockUnsupported) {
		t.Fatalf("S18 FAIL: expected ErrCLIToolLockUnsupported for CLI without --tools, got %v", err)
	}

	// 2. Safe CLI supporting all mandatory read-only lock flags MUST succeed with stripped env & 0500 cwd!
	safeBin := filepath.Join(dir, "fake-claude-safe")
	script := `#!/bin/sh
if [ "$1" = "--help" ]; then
  echo "usage: claude --print --tools <list> --permission-mode <mode> --strict-mcp-config --mcp-config <file> --disable-slash-commands --output-format json"
  exit 0
fi
if [ -n "$OPENAI_API_KEY" ]; then
  echo "LEAKED_ENV" >&2
  exit 9
fi
# Ensure --tools "", --strict-mcp-config, --mcp-config, and --disable-slash-commands were passed
found_empty_tools=0
found_strict=0
found_noslash=0
mcp_file=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "--tools" ] && [ -z "$arg" ]; then
    found_empty_tools=1
  fi
  if [ "$prev" = "--mcp-config" ]; then
    mcp_file="$arg"
  fi
  if [ "$arg" = "--strict-mcp-config" ]; then
    found_strict=1
  fi
  if [ "$arg" = "--disable-slash-commands" ]; then
    found_noslash=1
  fi
  prev="$arg"
done
if [ "$found_empty_tools" -ne 1 ] || [ "$found_strict" -ne 1 ] || [ "$found_noslash" -ne 1 ] || [ -z "$mcp_file" ]; then
  echo "MISSING_MANDATORY_FLAGS" >&2
  exit 8
fi
# Ensure prompt arrived strictly via stdin (never argv; Pi P1-4)
STDIN_DATA="$(cat)"
if [ "$STDIN_DATA" != "--dangerous-flag summarize window" ]; then
  echo "MISSING_STDIN_PROMPT: $STDIN_DATA" >&2
  exit 7
fi
echo '{"result":"readonly plan ok"}'
`
	if err := os.WriteFile(safeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write safe stub: %v", err)
	}
	t.Setenv("OPENAI_API_KEY", "sk-proj-must-not-leak")
	safeBridge := &ClaudeCLIBridge{BinaryPath: safeBin}
	out, err := safeBridge.PlanOnce(context.Background(), "--dangerous-flag summarize window")
	if err != nil || out != "readonly plan ok" {
		t.Fatalf("S18 FAIL: expected clean read-only plan result, got out=%q err=%v", out, err)
	}
}
