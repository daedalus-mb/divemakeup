package skills

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestAllOfficialCatalogSkills(t *testing.T) {
	starterRoot, err := filepath.Abs("starter")
	if err != nil {
		t.Fatalf("Abs(starter): %v", err)
	}
	catalogRoot, err := filepath.Abs(filepath.Join("..", "..", "catalog", "skills"))
	if err != nil {
		t.Fatalf("Abs(catalog/skills): %v", err)
	}
	starterDirs := listSkillSubdirs(t, starterRoot)
	catalogDirs := listSkillSubdirs(t, catalogRoot)

	if len(starterDirs) != 6 {
		t.Fatalf("expected 6 starter skills, got %d (%v)", len(starterDirs), starterDirs)
	}
	if len(catalogDirs) != 7 {
		t.Fatalf("expected 7 catalog skills, got %d (%v)", len(catalogDirs), catalogDirs)
	}

	allDirs := append(append([]string(nil), starterDirs...), catalogDirs...)
	if len(allDirs) != 13 {
		t.Fatalf("expected 13 total official skills, got %d", len(allDirs))
	}

	canvas := domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900}
	seenNames := make(map[string]string, len(allDirs))

	for _, dir := range allDirs {
		rawSkillBytes, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			t.Errorf("ReadFile(%q/SKILL.md) failed: %v", dir, err)
			continue
		}
		for _, r := range string(rawSkillBytes) {
			if unicode.Is(unicode.Han, r) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) {
				t.Errorf("official skill %q contains forbidden Han/CJK rune %q (U+%04X)", filepath.Base(dir), r, r)
				break
			}
		}

		doc, err := ParseSkillDir(dir, TrustRegistrySigned)
		if err != nil {
			t.Errorf("ParseSkillDir(%q) failed: %v", dir, err)
			continue
		}
		if prev, dup := seenNames[doc.Name]; dup {
			t.Errorf("duplicate skill name %q in %q and %q", doc.Name, prev, dir)
		}
		seenNames[doc.Name] = dir

		if doc.License != "LicenseRef-MITNC-1.0" {
			t.Errorf("skill %q: license=%q, want LicenseRef-MITNC-1.0", doc.Name, doc.License)
		}
		if doc.HasScriptsDir {
			t.Errorf("skill %q: HasScriptsDir=true, want false", doc.Name)
		}
		if doc.IsStandardFallback() {
			t.Errorf("skill %q: IsStandardFallback()=true, want false", doc.Name)
		}
		if doc.Desktop.ExecutionMode != ExecModeGuideOnly {
			t.Errorf("skill %q: execution_mode=%q, want guide_only", doc.Name, doc.Desktop.ExecutionMode)
		}
		if doc.Desktop.RiskCeiling != RiskL0 {
			t.Errorf("skill %q: risk_ceiling=%q, want L0", doc.Name, doc.Desktop.RiskCeiling)
		}
		if doc.Metadata == nil || strings.TrimSpace(doc.Metadata["version"]) == "" {
			t.Errorf("skill %q: missing metadata.version", doc.Name)
		}

		for i, step := range doc.Desktop.Steps {
			target := domain.Rect{X: 120, Y: 120, Width: 240, Height: 120}
			if step.AnchorStrategy.RelativeROI != nil {
				projected, err := step.AnchorStrategy.RelativeROI.ProjectToRect(canvas)
				if err != nil {
					t.Errorf("skill %q step[%d] (%s): ProjectToRect failed: %v", doc.Name, i, step.ID, err)
					continue
				}
				target = projected
			}
			cmds, err := BuildVisualCue(step, i, len(doc.Desktop.Steps), target, canvas, nil, nil)
			if err != nil {
				t.Errorf("skill %q step[%d] (%s): BuildVisualCue failed: %v", doc.Name, i, step.ID, err)
				continue
			}
			if len(cmds) == 0 {
				t.Errorf("skill %q step[%d] (%s): BuildVisualCue returned zero commands", doc.Name, i, step.ID)
			}
		}
	}
}

func listSkillSubdirs(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", root, err)
	}
	var out []string
	for _, ent := range entries {
		if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		out = append(out, filepath.Join(root, ent.Name()))
	}
	sort.Strings(out)
	return out
}
