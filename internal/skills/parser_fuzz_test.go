package skills

import (
	"testing"
)

// FuzzParseSkillMarkdown ensures arbitrary malformed YAML, deep nesting, BiDi runes,
// invalid UTF-8, and oversized payloads NEVER panic or cause unbounded allocation.
func FuzzParseSkillMarkdown(f *testing.F) {
	f.Add([]byte(minimalValidSkill))
	f.Add([]byte("---\nname: a\n---\n# body"))
	f.Add([]byte("---\na: &x [1, *x]\n---\n"))
	f.Add([]byte("---\na: {b: {c: {d: {e: {f: {g: 1}}}}}}}\n---\n"))
	f.Add([]byte("---\nname: \"\\u202eabc\"\n---\n"))
	f.Add([]byte("---\n<<: *merge\n---\n"))
	f.Add([]byte("\x00\xff\xfe---\n"))

	if starters, err := LoadBuiltinStarterSkills(); err == nil {
		for _, doc := range starters {
			if raw, rerr := builtinStarterFS.ReadFile("starter/" + doc.Name + "/SKILL.md"); rerr == nil {
				f.Add(raw)
			}
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := ParseSkillMarkdown(data, TrustWorkspaceUntrusted)
		if err != nil {
			return
		}
		// Any successfully parsed skill MUST also satisfy Validate() and produce safe quarantine output.
		if verr := doc.Validate(); verr != nil {
			t.Fatalf("parsed skill failed subsequent Validate(): %v", verr)
		}
		block, _ := FormatUntrustedPromptBlock(doc, 0, 2)
		if block == "" {
			t.Fatalf("expected non-empty quarantine block for valid parsed skill")
		}
	})
}
