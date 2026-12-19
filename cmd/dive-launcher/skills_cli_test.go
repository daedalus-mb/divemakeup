package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSkillsCLI_ListAndValidate(t *testing.T) {
	if rc := runSkillsListCLI(true); rc != 0 {
		t.Fatalf("runSkillsListCLI(json) returned %d, want 0", rc)
	}
	if rc := runSkillsListCLI(false); rc != 0 {
		t.Fatalf("runSkillsListCLI(table) returned %d, want 0", rc)
	}

	// Validate a real starter skill directory cleanly.
	starterDir := filepath.Join("..", "..", "internal", "skills", "starter", "photoshop-export-transparent-png")
	if rc := runSkillsValidateCLI(starterDir, true); rc != 0 {
		t.Fatalf("runSkillsValidateCLI(%s) returned %d, want 0", starterDir, rc)
	}

	// Invalid skill file MUST exit non-zero (CI PR gate).
	tmp := t.TempDir()
	badFile := filepath.Join(tmp, "SKILL.md")
	if err := os.WriteFile(badFile, []byte("---\nname: bad\nanchor: &x [1, *x]\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if rc := runSkillsValidateCLI(badFile, true); rc == 0 {
		t.Fatalf("expected non-zero exit code for invalid skill YAML")
	}
}
