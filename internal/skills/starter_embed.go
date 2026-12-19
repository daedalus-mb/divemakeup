package skills

import (
	"embed"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed starter/*/SKILL.md
var builtinStarterFS embed.FS

// LoadBuiltinStarterSkills parses and returns all curated Apache-2.0 Desktop Skills
// embedded inside the Dive Makeup binary (TrustBuiltinVerified).
func LoadBuiltinStarterSkills() ([]*SkillDocument, error) {
	entries, err := fs.Glob(builtinStarterFS, "starter/*/SKILL.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(entries)
	out := make([]*SkillDocument, 0, len(entries))
	for _, relPath := range entries {
		raw, err := builtinStarterFS.ReadFile(relPath)
		if err != nil {
			return nil, err
		}
		doc, err := ParseSkillMarkdown(raw, TrustBuiltinVerified)
		if err != nil {
			return nil, err
		}
		dirName := path.Base(path.Dir(relPath))
		if doc.Name != dirName {
			return nil, ErrDirNameMismatch
		}
		doc.SourcePath = "builtin://" + strings.TrimPrefix(relPath, "starter/")
		out = append(out, doc)
	}
	return out, nil
}
