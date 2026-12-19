package skills

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const (
	localStateFilename = ".local-state.json"
	maxLocalStateBytes = 256 * 1024
)

// LocalSkillState records dry-run verification status outside SKILL.md so SKILL.md hashes remain immutable.
type LocalSkillState struct {
	VerifiedAtUTC      string `json:"verified_at_utc,omitempty"`
	VerifiedOS         string `json:"verified_os,omitempty"`
	VerifiedAppVersion string `json:"verified_app_version,omitempty"`
	VerifiedSHA256     string `json:"verified_sha256,omitempty"`
}

type localStateFile struct {
	SchemaVersion int                        `json:"schema_version"`
	Skills        map[string]LocalSkillState `json:"skills"`
}

// RegistryOptions configures the 3-tier skill discovery roots (builtin, user, workspace).
type RegistryOptions struct {
	IncludeBuiltin bool   // Defaults to true via DefaultRegistryOptions()
	UserDir        string // e.g. ~/.dive-makeup/skills
	WorkspaceDir   string // e.g. <cwd>/.dive/skills
}

// DefaultRegistryOptions returns standard 3-tier discovery paths for the current OS user & working directory.
func DefaultRegistryOptions() RegistryOptions {
	var userDir string
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		userDir = filepath.Join(home, ".dive-makeup", "skills")
	}
	var workspaceDir string
	if cwd, err := os.Getwd(); err == nil && strings.TrimSpace(cwd) != "" {
		workspaceDir = filepath.Join(cwd, ".dive", "skills")
	}
	return RegistryOptions{
		IncludeBuiltin: true,
		UserDir:        userDir,
		WorkspaceDir:   workspaceDir,
	}
}

// LoadError records a non-fatal per-directory parse/security failure during registry discovery.
type LoadError struct {
	Path string
	Err  error
}

// Registry maintains a thread-safe, deterministic catalog of loaded Desktop Skills across
// builtin (embed.FS), user-local (~/.dive-makeup/skills), and workspace (.dive/skills) tiers.
type Registry struct {
	mu         sync.RWMutex
	opts       RegistryOptions
	skills     map[string]*SkillDocument
	localState map[string]LocalSkillState
	loadErrors []LoadError
}

// NewRegistry constructs and loads a Desktop Skills registry.
func NewRegistry(opts RegistryOptions) (*Registry, error) {
	r := &Registry{
		opts:       opts,
		skills:     make(map[string]*SkillDocument),
		localState: make(map[string]LocalSkillState),
	}
	if err := r.Reload(); err != nil {
		return nil, err
	}
	return r, nil
}

// Reload rescans all configured tiers with deterministic precedence:
//  1. Built-in embedded starter pack (TrustBuiltinVerified)
//  2. User directory ~/.dive-makeup/skills (TrustUserLocal — may override built-in)
//  3. Workspace directory .dive/skills (TrustWorkspaceUntrusted — NEVER shadows user or built-in)
func (r *Registry) Reload() error {
	loaded := make(map[string]*SkillDocument)
	var loadErrs []LoadError

	if r.opts.IncludeBuiltin {
		builtins, err := LoadBuiltinStarterSkills()
		if err != nil {
			return fmt.Errorf("skills: load builtin starter pack: %w", err)
		}
		for _, doc := range builtins {
			loaded[doc.Name] = doc
		}
	}

	stateMap := make(map[string]LocalSkillState)
	if strings.TrimSpace(r.opts.UserDir) != "" {
		if st, err := readLocalStateFile(r.opts.UserDir); err == nil {
			stateMap = st
		}
		docs, errs := scanSkillsRootDir(r.opts.UserDir, TrustUserLocal)
		loadErrs = append(loadErrs, errs...)
		for _, doc := range docs {
			// User-local skills always remain Unverified=true until a matching SourceSHA256
			// dry-run record exists in .local-state.json (Codex B4).
			doc.Unverified = true
			if st, ok := stateMap[doc.Name]; ok && st.VerifiedSHA256 != "" && strings.EqualFold(st.VerifiedSHA256, doc.SourceSHA256) {
				doc.Unverified = false
			}
			// User-local skills take precedence over built-in starter pack of the same name.
			loaded[doc.Name] = doc
		}
	}

	if strings.TrimSpace(r.opts.WorkspaceDir) != "" {
		docs, errs := scanSkillsRootDir(r.opts.WorkspaceDir, TrustWorkspaceUntrusted)
		loadErrs = append(loadErrs, errs...)
		for _, doc := range docs {
			// Security invariant (T4): workspace_untrusted skills NEVER shadow built-in or user skills!
			if existing, exists := loaded[doc.Name]; exists && existing.Trust != TrustWorkspaceUntrusted {
				loadErrs = append(loadErrs, LoadError{
					Path: doc.SourcePath,
					Err:  fmt.Errorf("%w: workspace skill %q cannot shadow %s skill", ErrInvalidSkill, doc.Name, existing.Trust),
				})
				continue
			}
			doc.Unverified = true
			loaded[doc.Name] = doc
		}
	}

	r.mu.Lock()
	r.skills = loaded
	r.localState = stateMap
	r.loadErrors = loadErrs
	r.mu.Unlock()
	return nil
}

// Register adds or updates a validated SkillDocument in memory (primarily for tests or verified installs).
func (r *Registry) Register(doc *SkillDocument) error {
	if err := doc.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	r.skills[doc.Name] = cloneSkillDocument(doc)
	r.mu.Unlock()
	return nil
}

// List returns defensive copies of all loaded skills sorted deterministically by Name.
func (r *Registry) List() []*SkillDocument {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.skills))
	for name := range r.skills {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]*SkillDocument, 0, len(names))
	for _, name := range names {
		out = append(out, cloneSkillDocument(r.skills[name]))
	}
	return out
}

// Get fetches a single skill by name.
func (r *Registry) Get(name string) (*SkillDocument, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	doc, ok := r.skills[strings.TrimSpace(name)]
	if !ok {
		return nil, false
	}
	return cloneSkillDocument(doc), true
}

// LoadErrors returns any non-fatal errors encountered while scanning user/workspace directories.
func (r *Registry) LoadErrors() []LoadError {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]LoadError, len(r.loadErrors))
	copy(out, r.loadErrors)
	return out
}

// MarkVerified persists dry-run verification state in .local-state.json (without modifying SKILL.md).
func (r *Registry) MarkVerified(skillName, appVersion string, now time.Time) error {
	r.mu.RLock()
	doc, ok := r.skills[skillName]
	var curSHA string
	if ok {
		curSHA = doc.SourceSHA256
	}
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w: skill %q not found", ErrInvalidSkill, skillName)
	}
	return r.MarkVerifiedHash(skillName, curSHA, appVersion, now)
}

// MarkVerifiedHash verifies that the currently loaded skill still matches expectedSHA256 (the exact
// digest exercised during dry-run) before persisting verified state to .local-state.json (Codex B5).
func (r *Registry) MarkVerifiedHash(skillName, expectedSHA256, appVersion string, now time.Time) error {
	r.mu.Lock()
	doc, ok := r.skills[skillName]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("%w: skill %q not found", ErrInvalidSkill, skillName)
	}
	wantSHA := strings.TrimSpace(expectedSHA256)
	if wantSHA == "" || !strings.EqualFold(doc.SourceSHA256, wantSHA) {
		r.mu.Unlock()
		return fmt.Errorf("%w: skill %q content changed since dry-run started", ErrDigestMismatch, skillName)
	}
	if now.IsZero() {
		now = time.Now()
	}
	st := LocalSkillState{
		VerifiedAtUTC:      now.UTC().Format(time.RFC3339),
		VerifiedOS:         runtime.GOOS,
		VerifiedAppVersion: strings.TrimSpace(appVersion),
		VerifiedSHA256:     doc.SourceSHA256,
	}
	doc.Unverified = false
	r.localState[skillName] = st
	userDir := r.opts.UserDir
	stateCopy := make(map[string]LocalSkillState, len(r.localState))
	for k, v := range r.localState {
		stateCopy[k] = v
	}
	r.mu.Unlock()

	if strings.TrimSpace(userDir) != "" {
		return writeLocalStateFile(userDir, stateCopy)
	}
	return nil
}

// LocalVerificationState returns the persisted dry-run verification metadata for skillName.
func (r *Registry) LocalVerificationState(skillName string) (LocalSkillState, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st, ok := r.localState[skillName]
	return st, ok
}

// FilterStage0 runs deterministic Stage 0 OS + active window filtering (zero LLM tokens).
func (r *Registry) FilterStage0(goos string, activeWin domain.WindowIdentity) []CatalogSummary {
	return FilterStage0(r.List(), goos, activeWin)
}

// Match runs Progressive Disclosure Stage 0 + Stage 1 bilingual BM25 ranking.
func (r *Registry) Match(ctx MatchContext) []MatchCandidate {
	return MatchSkills(r.List(), ctx)
}

func scanSkillsRootDir(rootDir string, trust TrustTier) ([]*SkillDocument, []LoadError) {
	cleanRoot, err := checkSafeNoSymlinkPath(rootDir)
	if err != nil {
		return nil, []LoadError{{Path: telemetry.RedactUserHomePath(rootDir), Err: err}}
	}
	info, err := os.Lstat(cleanRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []LoadError{{Path: telemetry.RedactUserHomePath(cleanRoot), Err: err}}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, []LoadError{{Path: telemetry.RedactUserHomePath(cleanRoot), Err: ErrSymlinkForbidden}}
	}
	if !info.IsDir() {
		return nil, []LoadError{{Path: telemetry.RedactUserHomePath(cleanRoot), Err: fmt.Errorf("%w: not a directory", ErrInvalidSkill)}}
	}

	root, err := os.OpenRoot(cleanRoot)
	if err != nil {
		return nil, []LoadError{{Path: telemetry.RedactUserHomePath(cleanRoot), Err: err}}
	}
	defer root.Close()

	dirF, err := root.Open(".")
	if err != nil {
		return nil, []LoadError{{Path: telemetry.RedactUserHomePath(cleanRoot), Err: err}}
	}
	entries, err := dirF.ReadDir(-1)
	_ = dirF.Close()
	if err != nil {
		return nil, []LoadError{{Path: telemetry.RedactUserHomePath(cleanRoot), Err: err}}
	}
	var docs []*SkillDocument
	var errs []LoadError
	for _, ent := range entries {
		name := ent.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		subPath := filepath.Join(cleanRoot, name)
		st, err := root.Lstat(name)
		if err != nil {
			errs = append(errs, LoadError{Path: telemetry.RedactUserHomePath(subPath), Err: err})
			continue
		}
		if st.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, LoadError{Path: telemetry.RedactUserHomePath(subPath), Err: ErrSymlinkForbidden})
			continue
		}
		if !st.IsDir() {
			continue
		}
		subRoot, err := root.OpenRoot(name)
		if err != nil {
			errs = append(errs, LoadError{Path: telemetry.RedactUserHomePath(subPath), Err: err})
			continue
		}
		doc, err := parseSkillDirInRoot(subRoot, name, filepath.Join(subPath, "SKILL.md"), trust)
		_ = subRoot.Close()
		if err != nil {
			errs = append(errs, LoadError{Path: telemetry.RedactUserHomePath(subPath), Err: err})
			continue
		}
		docs = append(docs, doc)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Name < docs[j].Name })
	return docs, errs
}

func readLocalStateFile(userDir string) (map[string]LocalSkillState, error) {
	cleanRoot, err := checkSafeNoSymlinkPath(userDir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(cleanRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := openRegularFileInRoot(root, localStateFilename, maxLocalStateBytes)
	if err != nil {
		return nil, err
	}
	var sf localStateFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, err
	}
	if sf.Skills == nil {
		return make(map[string]LocalSkillState), nil
	}
	return sf.Skills, nil
}

func writeLocalStateFile(userDir string, states map[string]LocalSkillState) error {
	payload, err := json.MarshalIndent(localStateFile{
		SchemaVersion: CurrentSchemaVersion,
		Skills:        states,
	}, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	return atomicWriteInRoot0600(userDir, localStateFilename, payload)
}

func cloneSkillDocument(d *SkillDocument) *SkillDocument {
	if d == nil {
		return nil
	}
	cp := *d
	if d.Metadata != nil {
		cp.Metadata = make(map[string]string, len(d.Metadata))
		for k, v := range d.Metadata {
			cp.Metadata[k] = v
		}
	}
	cp.AllowedTools = append([]string(nil), d.AllowedTools...)
	cp.Warnings = append([]string(nil), d.Warnings...)
	cp.Desktop.OS = append([]string(nil), d.Desktop.OS...)
	cp.Desktop.RequiredCapabilities = append([]Capability(nil), d.Desktop.RequiredCapabilities...)
	cp.Desktop.Apps = make([]AppMatchRule, len(d.Desktop.Apps))
	for i, a := range d.Desktop.Apps {
		a.BundleIDs = append([]string(nil), a.BundleIDs...)
		a.Executables = append([]string(nil), a.Executables...)
		a.WMClasses = append([]string(nil), a.WMClasses...)
		a.TitlePatterns = append([]string(nil), a.TitlePatterns...)
		cp.Desktop.Apps[i] = a
	}
	cp.Desktop.Parameters = make([]SkillParameter, len(d.Desktop.Parameters))
	for i, p := range d.Desktop.Parameters {
		p.AllowedValues = append([]string(nil), p.AllowedValues...)
		cp.Desktop.Parameters[i] = p
	}
	cp.Desktop.Steps = make([]SkillStep, len(d.Desktop.Steps))
	for i, s := range d.Desktop.Steps {
		if s.AnchorStrategy.AX != nil {
			ax := *s.AnchorStrategy.AX
			ax.NameContains = append([]string(nil), ax.NameContains...)
			ax.ParentTitleContains = append([]string(nil), ax.ParentTitleContains...)
			s.AnchorStrategy.AX = &ax
		}
		if s.AnchorStrategy.VLM != nil {
			vlm := *s.AnchorStrategy.VLM
			s.AnchorStrategy.VLM = &vlm
		}
		if s.AnchorStrategy.RelativeROI != nil {
			roi := *s.AnchorStrategy.RelativeROI
			s.AnchorStrategy.RelativeROI = &roi
		}
		checks := make([]PostconditionCheck, len(s.PostconditionVerify.Checks))
		for j, chk := range s.PostconditionVerify.Checks {
			chk.ExpectedContains = append([]string(nil), chk.ExpectedContains...)
			if chk.ROIRelative != nil {
				roi := *chk.ROIRelative
				chk.ROIRelative = &roi
			}
			checks[j] = chk
		}
		s.PostconditionVerify.Checks = checks
		if s.ActionHint != nil {
			ah := *s.ActionHint
			ah.Keys = append([]string(nil), ah.Keys...)
			s.ActionHint = &ah
		}
		cp.Desktop.Steps[i] = s
	}
	return &cp
}

// ensureSafeRootDir verifies zero ancestor symlinks and creates cleanRoot (0700) without following symlinks.
func ensureSafeRootDir(rootDir string) (string, error) {
	cleanRoot, err := checkSafeNoSymlinkPath(rootDir)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(cleanRoot); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", ErrSymlinkForbidden
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%w: root is not a directory", ErrInvalidSkill)
		}
		return cleanRoot, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(cleanRoot, 0o700); err != nil {
		return "", err
	}
	// Re-verify full ancestor chain post-creation so no race created a symlink.
	if err := rejectSymlinksInSubtree(cleanRoot); err != nil {
		return "", err
	}
	return cleanRoot, nil
}

// atomicWriteInRoot0600 performs kernel-confined os.OpenRoot atomic 0600 writes with zero
// symlink-follow writes and zero TOCTOU escape outside rootDir (Codex B2).
func atomicWriteInRoot0600(rootDir, relPath string, data []byte) error {
	cleanRoot, err := ensureSafeRootDir(rootDir)
	if err != nil {
		return err
	}
	relSlash := path.Clean(strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/"))
	if relSlash == "" || relSlash == "." || relSlash == ".." || strings.HasPrefix(relSlash, "/") || strings.HasPrefix(relSlash, "../") {
		return fmt.Errorf("%w: invalid relative write path %q", ErrPathTraversal, relPath)
	}
	root, err := os.OpenRoot(cleanRoot)
	if err != nil {
		return err
	}
	defer root.Close()

	// Create any nested parent subdirectories strictly inside root while rejecting symlinks.
	relDir := path.Dir(relSlash)
	if relDir != "." {
		cur := ""
		for _, part := range strings.Split(relDir, "/") {
			if part == "" || part == "." {
				continue
			}
			if part == ".." {
				return ErrPathTraversal
			}
			if cur == "" {
				cur = part
			} else {
				cur = path.Join(cur, part)
			}
			if st, serr := root.Lstat(cur); serr == nil {
				if st.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("%w: %s", ErrSymlinkForbidden, cur)
				}
				if !st.IsDir() {
					return fmt.Errorf("%w: %s is not a directory", ErrInvalidSkill, cur)
				}
			} else if errors.Is(serr, os.ErrNotExist) {
				if merr := root.Mkdir(cur, 0o700); merr != nil && !errors.Is(merr, os.ErrExist) {
					return merr
				}
			} else {
				return serr
			}
		}
	}

	if st, serr := root.Lstat(relSlash); serr == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlinkForbidden, relSlash)
		}
		if st.IsDir() {
			return errors.New("skills: write target is a directory")
		}
	} else if !errors.Is(serr, os.ErrNotExist) {
		return serr
	}

	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmpName := ".dive-skill-" + hex.EncodeToString(rnd[:]) + ".tmp"
	tmpRel := tmpName
	if relDir != "." {
		tmpRel = path.Join(relDir, tmpName)
	}
	tmp, err := root.OpenFile(tmpRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = root.Remove(tmpRel)
		}
	}()
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Re-check target right before atomic rename inside root so a concurrent symlink swap fails closed.
	if st, serr := root.Lstat(relSlash); serr == nil && st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s", ErrSymlinkForbidden, relSlash)
	}
	if err := root.Rename(tmpRel, relSlash); err != nil {
		return err
	}
	cleanup = false
	return nil
}
