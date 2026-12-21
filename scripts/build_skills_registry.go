//go:build ignore

// Offline Ed25519 static registry builder for Dive Makeup Desktop Skills.
//
// Usage:
//
//	# One-time offline key generation (prints ONLY the public key hex):
//	go run ./scripts/build_skills_registry.go -init-key ~/.config/dive-makeup/skills-signing.key
//
//	# Reproducible registry build + mandatory offline self-verification:
//	go run ./scripts/build_skills_registry.go \
//	  -key ~/.config/dive-makeup/skills-signing.key \
//	  -release-seq 1 \
//	  -generated-at 2026-12-19T16:00:00Z \
//	  -valid-days 90 \
//	  -out /home/ivmm/aeo-website/divecyou/website/public/skills/v1
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/skills"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "build_skills_registry: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	initKeyPath := flag.String("init-key", "", "Generate a new PKCS#8 Ed25519 signing key at this path (0600, refuses overwrite) and print ONLY public key hex")
	keyPath := flag.String("key", "", "Path to PKCS#8 Ed25519 private key (default ~/.config/dive-makeup/skills-signing.key)")
	keyID := flag.String("key-id", skills.DefaultRegistryKeyID, "Signing key_id matching skills.DefaultRegistryTrustedKeys()")
	releaseSeq := flag.Uint64("release-seq", 1, "Monotonic release sequence number (anti-rollback)")
	generatedAt := flag.String("generated-at", "", "Explicit RFC3339 timestamp for reproducible builds (defaults to current UTC rounded to seconds)")
	validDays := flag.Int("valid-days", 90, "Release validity window in days")
	starterDir := flag.String("starter-dir", filepath.Join("internal", "skills", "starter"), "Directory containing starter skill subdirectories")
	catalogDir := flag.String("catalog-dir", filepath.Join("catalog", "skills"), "Directory containing catalog skill subdirectories")
	revokedIn := flag.String("revoked-in", "", "Optional JSON file containing a skills.RevocationList to sign")
	outDir := flag.String("out", "", "Output directory for static v1 registry (e.g. website/public/skills/v1)")
	flag.Parse()

	if strings.TrimSpace(*initKeyPath) != "" {
		return initSigningKey(*initKeyPath)
	}

	if strings.TrimSpace(*outDir) == "" {
		return errors.New("missing required -out directory")
	}
	if *releaseSeq == 0 {
		return errors.New("-release-seq must be >= 1")
	}
	if *validDays <= 0 || *validDays > 3650 {
		return fmt.Errorf("-valid-days must be between 1 and 3650 (got %d)", *validDays)
	}

	resolvedKeyID := strings.TrimSpace(*keyID)
	trustedKeys := skills.DefaultRegistryTrustedKeys()
	expectedPub, ok := trustedKeys[resolvedKeyID]
	if !ok || len(expectedPub) != ed25519.PublicKeySize {
		return fmt.Errorf("unknown or invalid -key-id %q (not in skills.DefaultRegistryTrustedKeys())", resolvedKeyID)
	}

	resolvedKeyPath := strings.TrimSpace(*keyPath)
	if resolvedKeyPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolve home dir for default -key: %w", err)
		}
		resolvedKeyPath = filepath.Join(home, ".config", "dive-makeup", "skills-signing.key")
	}

	privKey, err := loadPKCS8Ed25519PrivateKey(resolvedKeyPath)
	if err != nil {
		return err
	}
	derivedPub := privKey.Public().(ed25519.PublicKey)
	if !bytes.Equal(derivedPub, expectedPub) {
		return fmt.Errorf("signing key mismatch for key_id %q: derived public key does not match embedded trusted public key (fail-closed)", resolvedKeyID)
	}

	var genTime time.Time
	if strings.TrimSpace(*generatedAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*generatedAt))
		if err != nil {
			return fmt.Errorf("invalid -generated-at %q (want RFC3339): %w", *generatedAt, err)
		}
		genTime = parsed.UTC()
	} else {
		genTime = time.Now().UTC().Truncate(time.Second)
	}
	genStr := genTime.Format(time.RFC3339)
	expStr := genTime.Add(time.Duration(*validDays) * 24 * time.Hour).Format(time.RFC3339)

	// Load optional revocation list input.
	revList := skills.RevocationList{
		SchemaVersion:  skills.CurrentSchemaVersion,
		GeneratedAtUTC: genStr,
	}
	if strings.TrimSpace(*revokedIn) != "" {
		rawRev, err := os.ReadFile(*revokedIn)
		if err != nil {
			return fmt.Errorf("read -revoked-in %q: %w", *revokedIn, err)
		}
		if err := json.Unmarshal(rawRev, &revList); err != nil {
			return fmt.Errorf("decode -revoked-in %q: %w", *revokedIn, err)
		}
		if revList.SchemaVersion == 0 {
			revList.SchemaVersion = skills.CurrentSchemaVersion
		}
		if revList.SchemaVersion != skills.CurrentSchemaVersion {
			return fmt.Errorf("unsupported revocation schema_version %d", revList.SchemaVersion)
		}
		if strings.TrimSpace(revList.GeneratedAtUTC) == "" {
			revList.GeneratedAtUTC = genStr
		}
		sort.Strings(revList.RevokedSHA256)
		sort.Slice(revList.RevokedPackages, func(i, j int) bool {
			if revList.RevokedPackages[i].Name != revList.RevokedPackages[j].Name {
				return revList.RevokedPackages[i].Name < revList.RevokedPackages[j].Name
			}
			return revList.RevokedPackages[i].Version < revList.RevokedPackages[j].Version
		})
	}

	// Discover and validate all skill directories.
	sources := []string{*starterDir, *catalogDir}
	seenNames := make(map[string]string)
	type builtSkill struct {
		entry        skills.RegistrySkillEntry
		manifestJSON []byte
		files        map[string][]byte
	}
	var built []builtSkill

	for _, rootDir := range sources {
		dirs, err := discoverSkillDirs(rootDir)
		if err != nil {
			return fmt.Errorf("discover skills in %q: %w", rootDir, err)
		}
		for _, dir := range dirs {
			doc, err := skills.ParseSkillDir(dir, skills.TrustRegistrySigned)
			if err != nil {
				return fmt.Errorf("validate %q: %w", dir, err)
			}
			if prev, dup := seenNames[doc.Name]; dup {
				return fmt.Errorf("duplicate skill name %q (%q and %q)", doc.Name, prev, dir)
			}
			seenNames[doc.Name] = dir

			if doc.HasScriptsDir {
				return fmt.Errorf("skill %q rejected: scripts/ directory is forbidden in official registry (Codex #15)", doc.Name)
			}
			if doc.IsStandardFallback() {
				return fmt.Errorf("skill %q rejected: standard fallback skills without dive_desktop are forbidden in official registry", doc.Name)
			}
			if doc.License != "LicenseRef-MITNC-1.0" {
				return fmt.Errorf("skill %q rejected: license %q must be LicenseRef-MITNC-1.0", doc.Name, doc.License)
			}
			if doc.Desktop.ExecutionMode != skills.ExecModeGuideOnly {
				return fmt.Errorf("skill %q rejected: execution_mode %q must be guide_only for official read-only catalog", doc.Name, doc.Desktop.ExecutionMode)
			}
			if doc.Desktop.RiskCeiling != skills.RiskL0 {
				return fmt.Errorf("skill %q rejected: risk_ceiling %q must be L0 for official read-only catalog", doc.Name, doc.Desktop.RiskCeiling)
			}
			version := ""
			if doc.Metadata != nil {
				version = strings.TrimSpace(doc.Metadata["version"])
			}
			if !isSafeVersion(version) {
				return fmt.Errorf("skill %q rejected: missing or unsafe metadata.version %q", doc.Name, version)
			}

			pkgFiles, err := collectPackageFiles(dir)
			if err != nil {
				return fmt.Errorf("collect package files for %q: %w", doc.Name, err)
			}
			relPaths := make([]string, 0, len(pkgFiles))
			for rel := range pkgFiles {
				relPaths = append(relPaths, rel)
			}
			sort.Strings(relPaths)

			var totalBytes int64
			fileEntries := make([]skills.PackageFileEntry, 0, len(relPaths))
			for _, rel := range relPaths {
				data := pkgFiles[rel]
				totalBytes += int64(len(data))
				if totalBytes > skills.MaxPackageTotalBytes {
					return fmt.Errorf("skill %q exceeds %d byte package cap", doc.Name, skills.MaxPackageTotalBytes)
				}
				fileEntries = append(fileEntries, skills.PackageFileEntry{
					Path:      rel,
					SHA256:    sha256Hex(data),
					SizeBytes: int64(len(data)),
				})
			}

			manifest := skills.PackageManifest{
				SchemaVersion: skills.CurrentSchemaVersion,
				Name:          doc.Name,
				Version:       version,
				Files:         fileEntries,
			}
			manifestJSON, err := marshalCanonicalJSON(manifest)
			if err != nil {
				return fmt.Errorf("marshal manifest for %q: %w", doc.Name, err)
			}

			osList := append([]string(nil), doc.Desktop.OS...)
			sort.Strings(osList)

			appsList := make([]string, 0, len(doc.Desktop.Apps))
			seenApp := make(map[string]struct{}, len(doc.Desktop.Apps))
			for _, app := range doc.Desktop.Apps {
				dn := strings.TrimSpace(app.DisplayName)
				if dn == "" {
					continue
				}
				if _, ok := seenApp[dn]; !ok {
					seenApp[dn] = struct{}{}
					appsList = append(appsList, dn)
				}
			}

			author := ""
			if doc.Metadata != nil {
				author = strings.TrimSpace(doc.Metadata["author"])
			}

			entry := skills.RegistrySkillEntry{
				Name:           doc.Name,
				Version:        version,
				Description:    strings.TrimSpace(doc.Description),
				License:        doc.License,
				Author:         author,
				OS:             osList,
				Apps:           appsList,
				ExecutionMode:  doc.Desktop.ExecutionMode,
				RiskCeiling:    doc.Desktop.RiskCeiling,
				HasScripts:     false,
				ManifestURL:    path.Join("v1", "packages", doc.Name, version, "manifest.json"),
				ManifestSHA256: sha256Hex(manifestJSON),
				SkillSHA256:    sha256Hex(pkgFiles["SKILL.md"]),
			}
			built = append(built, builtSkill{
				entry:        entry,
				manifestJSON: manifestJSON,
				files:        pkgFiles,
			})
		}
	}

	if len(built) == 0 {
		return errors.New("no skills discovered")
	}

	sort.Slice(built, func(i, j int) bool {
		if built[i].entry.Name != built[j].entry.Name {
			return built[i].entry.Name < built[j].entry.Name
		}
		return built[i].entry.Version < built[j].entry.Version
	})

	// Clean output packages? Write deterministic tree under outDir.
	absOut, err := filepath.Abs(*outDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absOut, 0o755); err != nil {
		return err
	}

	entries := make([]skills.RegistrySkillEntry, 0, len(built))
	for _, b := range built {
		pkgDir := filepath.Join(absOut, "packages", b.entry.Name, b.entry.Version)
		if err := os.MkdirAll(pkgDir, 0o755); err != nil {
			return err
		}
		for rel, data := range b.files {
			dst := filepath.Join(pkgDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := writeFileAtomic(dst, data, 0o644); err != nil {
				return err
			}
		}
		if err := writeFileAtomic(filepath.Join(pkgDir, "manifest.json"), b.manifestJSON, 0o644); err != nil {
			return err
		}
		entries = append(entries, b.entry)
	}

	index := skills.RegistryIndex{
		SchemaVersion:  skills.CurrentSchemaVersion,
		GeneratedAtUTC: genStr,
		Skills:         entries,
	}
	indexJSON, err := marshalCanonicalJSON(index)
	if err != nil {
		return fmt.Errorf("marshal index.json: %w", err)
	}
	indexSig := signBase64Line(privKey, indexJSON)

	revokedJSON, err := marshalCanonicalJSON(revList)
	if err != nil {
		return fmt.Errorf("marshal revoked.json: %w", err)
	}
	revokedSig := signBase64Line(privKey, revokedJSON)

	release := skills.RegistryRelease{
		SchemaVersion:    skills.CurrentSchemaVersion,
		KeyID:            resolvedKeyID,
		ReleaseSeq:       *releaseSeq,
		GeneratedAtUTC:   genStr,
		ExpiresAtUTC:     expStr,
		IndexPath:        "v1/index.json",
		IndexSHA256:      sha256Hex(indexJSON),
		IndexSizeBytes:   int64(len(indexJSON)),
		RevokedPath:      "v1/revoked.json",
		RevokedSHA256:    sha256Hex(revokedJSON),
		RevokedSizeBytes: int64(len(revokedJSON)),
	}
	releaseJSON, err := marshalCanonicalJSON(release)
	if err != nil {
		return fmt.Errorf("marshal release.json: %w", err)
	}
	releaseSig := signBase64Line(privKey, releaseJSON)

	for name, data := range map[string][]byte{
		"index.json":       indexJSON,
		"index.json.sig":   indexSig,
		"revoked.json":     revokedJSON,
		"revoked.json.sig": revokedSig,
		"release.json":     releaseJSON,
		"release.json.sig": releaseSig,
	} {
		if err := writeFileAtomic(filepath.Join(absOut, name), data, 0o644); err != nil {
			return err
		}
	}

	// Mandatory offline self-verification round-trip before exiting 0.
	if err := selfVerifyRegistry(absOut, trustedKeys, expectedPub, genTime, *releaseSeq); err != nil {
		return fmt.Errorf("OFFLINE SELF-VERIFICATION FAILED: %w", err)
	}

	fmt.Printf("OK: built & verified %d skills (key_id=%s release_seq=%d generated_at=%s expires_at=%s)\n",
		len(entries), resolvedKeyID, *releaseSeq, genStr, expStr)
	fmt.Printf("  index.json   sha256=%s (%d bytes)\n", release.IndexSHA256, release.IndexSizeBytes)
	fmt.Printf("  revoked.json sha256=%s (%d bytes)\n", release.RevokedSHA256, release.RevokedSizeBytes)
	fmt.Printf("  release.json sha256=%s (%d bytes)\n", sha256Hex(releaseJSON), len(releaseJSON))
	return nil
}

func initSigningKey(outPath string) error {
	clean, err := filepath.Abs(strings.TrimSpace(outPath))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(clean), 0o700); err != nil {
		return err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	})
	// Refuse overwrite (O_CREATE | O_EXCL).
	f, err := os.OpenFile(clean, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("refusing to create/overwrite key file %q: %w", clean, err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(pemBytes); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Print ONLY public key hex — never private key bytes!
	fmt.Printf("public_key_hex=%s\n", hex.EncodeToString(pub))
	return nil
}

func loadPKCS8Ed25519PrivateKey(keyPath string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read signing key file: %w", err)
	}
	der := bytes.TrimSpace(raw)
	if block, _ := pem.Decode(der); block != nil {
		der = block.Bytes
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, errors.New("parse signing key as PKCS#8 failed (fail-closed; key contents omitted)")
	}
	priv, ok := parsed.(ed25519.PrivateKey)
	if !ok || len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("signing key is not a valid Ed25519 private key (fail-closed)")
	}
	return priv, nil
}

func discoverSkillDirs(rootDir string) ([]string, error) {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		if strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		dirs = append(dirs, filepath.Join(rootDir, ent.Name()))
	}
	sort.Strings(dirs)
	return dirs, nil
}

func collectPackageFiles(skillDir string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	err := filepath.WalkDir(skillDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == skillDir {
			return nil
		}
		relFS, err := filepath.Rel(skillDir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(relFS)
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink forbidden in skill package: %s", relSlash)
		}
		if d.IsDir() {
			top := strings.SplitN(relSlash, "/", 2)[0]
			if top == "scripts" {
				return fmt.Errorf("scripts/ directory forbidden in official registry package")
			}
			if top != "references" && top != "assets" {
				return fmt.Errorf("unexpected subdirectory %q in skill package", relSlash)
			}
			return nil
		}
		if relSlash != "SKILL.md" && !strings.HasPrefix(relSlash, "references/") && !strings.HasPrefix(relSlash, "assets/") {
			return fmt.Errorf("disallowed file %q in skill package", relSlash)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[relSlash] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, ok := files["SKILL.md"]; !ok {
		return nil, errors.New("missing SKILL.md")
	}
	return files, nil
}

func selfVerifyRegistry(outDir string, trustedKeys map[string]ed25519.PublicKey, pubKey ed25519.PublicKey, now time.Time, minSeq uint64) error {
	relBytes, err := os.ReadFile(filepath.Join(outDir, "release.json"))
	if err != nil {
		return err
	}
	relSig, err := os.ReadFile(filepath.Join(outDir, "release.json.sig"))
	if err != nil {
		return err
	}
	rel, err := skills.ParseAndVerifyRelease(trustedKeys, relBytes, relSig, now, minSeq)
	if err != nil {
		return fmt.Errorf("release.json verification: %w", err)
	}

	idxBytes, err := os.ReadFile(filepath.Join(outDir, "index.json"))
	if err != nil {
		return err
	}
	idxSig, err := os.ReadFile(filepath.Join(outDir, "index.json.sig"))
	if err != nil {
		return err
	}
	if int64(len(idxBytes)) != rel.IndexSizeBytes || sha256Hex(idxBytes) != rel.IndexSHA256 {
		return errors.New("index.json size/sha256 disagrees with release.json")
	}
	idx, err := skills.ParseAndVerifyIndex(pubKey, idxBytes, idxSig)
	if err != nil {
		return fmt.Errorf("index.json verification: %w", err)
	}

	revBytes, err := os.ReadFile(filepath.Join(outDir, "revoked.json"))
	if err != nil {
		return err
	}
	revSig, err := os.ReadFile(filepath.Join(outDir, "revoked.json.sig"))
	if err != nil {
		return err
	}
	if int64(len(revBytes)) != rel.RevokedSizeBytes || sha256Hex(revBytes) != rel.RevokedSHA256 {
		return errors.New("revoked.json size/sha256 disagrees with release.json")
	}
	rl, err := skills.ParseAndVerifyRevocations(pubKey, revBytes, revSig)
	if err != nil {
		return fmt.Errorf("revoked.json verification: %w", err)
	}

	for _, entry := range idx.Skills {
		manifestRel := strings.TrimPrefix(entry.ManifestURL, "v1/")
		if manifestRel == entry.ManifestURL {
			return fmt.Errorf("invalid manifest_url %q (must begin with v1/)", entry.ManifestURL)
		}
		manifestPath := filepath.Join(outDir, filepath.FromSlash(manifestRel))
		manifestBytes, err := os.ReadFile(manifestPath)
		if err != nil {
			return fmt.Errorf("read manifest for %s: %w", entry.Name, err)
		}
		var manifest skills.PackageManifest
		if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
			return fmt.Errorf("decode manifest for %s: %w", entry.Name, err)
		}
		pkgDir := filepath.Dir(manifestPath)
		files := make(map[string][]byte, len(manifest.Files))
		for _, fe := range manifest.Files {
			data, err := os.ReadFile(filepath.Join(pkgDir, filepath.FromSlash(fe.Path)))
			if err != nil {
				return fmt.Errorf("read %s/%s: %w", entry.Name, fe.Path, err)
			}
			files[fe.Path] = data
		}
		if _, err := skills.VerifyPackageInstall(entry, manifestBytes, files, rl); err != nil {
			return fmt.Errorf("VerifyPackageInstall(%s@%s): %w", entry.Name, entry.Version, err)
		}
	}
	return nil
}

func marshalCanonicalJSON(v any) ([]byte, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func signBase64Line(priv ed25519.PrivateKey, payload []byte) []byte {
	sig := ed25519.Sign(priv, payload)
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n")
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func isSafeVersion(v string) bool {
	if v == "" || len(v) > 64 || v == "." || v == ".." || strings.Contains(v, "..") {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '-' || c == '_' || c == '+'
		if !ok {
			return false
		}
	}
	return true
}
