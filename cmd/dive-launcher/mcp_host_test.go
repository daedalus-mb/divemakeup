package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrintMCPConfigHostFlagsCLI(t *testing.T) {
	binName := "dive-launcher"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	bin := filepath.Join(t.TempDir(), binName)
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build dive-launcher failed: %v\n%s", err, string(out))
	}

	runCLI := func(args ...string) (string, string, error) {
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(bin, args...)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	// Default flagless output must remain valid JSON.
	out, stderr, err := runCLI("--print-mcp-config")
	if err != nil {
		t.Fatalf("--print-mcp-config failed: %v stderr=%s", err, stderr)
	}
	var def map[string]any
	if err := json.Unmarshal([]byte(out), &def); err != nil {
		t.Fatalf("default output not valid JSON: %v\n%s", err, out)
	}
	if _, ok := def["mcpServers"]; !ok {
		t.Fatalf("default output missing mcpServers: %s", out)
	}

	for _, host := range []string{"antigravity", "agy", "claude", "cursor", "opencode", "all"} {
		out, stderr, err := runCLI("--print-mcp-config", "--mcp-host", host)
		if err != nil {
			t.Fatalf("--mcp-host %s failed: %v stderr=%s", host, err, stderr)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(out), &obj); err != nil {
			t.Fatalf("--mcp-host %s invalid JSON: %v\n%s", host, err, out)
		}
		if host == "all" {
			for _, k := range []string{"antigravity", "claude_desktop", "cursor", "codex_toml", "opencode"} {
				if _, ok := obj[k]; !ok {
					t.Fatalf("--mcp-host all missing key %q: %s", k, out)
				}
			}
		}
		if host == "opencode" {
			if _, ok := obj["mcp"]; !ok {
				t.Fatalf("--mcp-host opencode missing mcp key: %s", out)
			}
		}
	}

	out, stderr, err = runCLI("--print-mcp-config", "--mcp-host", "codex")
	if err != nil {
		t.Fatalf("--mcp-host codex failed: %v stderr=%s", err, stderr)
	}
	if !strings.Contains(out, "[mcp_servers.divemakeup]") {
		t.Fatalf("codex output missing TOML header:\n%s", out)
	}

	if _, _, err := runCLI("--print-mcp-config", "--mcp-host", "bogus"); err == nil {
		t.Fatal("expected invalid --mcp-host to exit non-zero")
	}
}
