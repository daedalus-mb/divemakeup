package skills

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultRegistryHost is the official zero-backend static CDN host for Dive Makeup Skills.
	DefaultRegistryHost = "skills.dive.makeup"
)

var (
	// ErrInvalidSignature indicates an Ed25519 signature failed offline verification.
	ErrInvalidSignature = errors.New("skills: invalid Ed25519 registry signature (fail-closed)")

	// ErrDigestMismatch indicates a downloaded manifest or file failed SHA-256 integrity verification.
	ErrDigestMismatch = errors.New("skills: SHA-256 integrity mismatch (fail-closed)")

	// ErrSkillRevoked indicates a skill package or hash is listed in revoked.json.
	ErrSkillRevoked = errors.New("skills: skill package is revoked by registry revocation list")

	// ErrRevocationListRequired rejects remote package installation when no verified revocation list is provided (fail-closed; Codex B7).
	ErrRevocationListRequired = errors.New("skills: verified revocation list is required (fail-closed)")

	// ErrRemoteScriptsForbidden rejects remote community packages containing scripts/ payloads.
	ErrRemoteScriptsForbidden = errors.New("skills: remote registry packages containing scripts/ are forbidden")

	// ErrPackageTooLarge rejects remote packages exceeding the 512 KiB safety cap.
	ErrPackageTooLarge = errors.New("skills: remote skill package exceeds 512 KiB safety limit")

	// ErrDisallowedRedirect blocks HTTP redirects away from the official HTTPS registry host.
	ErrDisallowedRedirect = errors.New("skills: registry HTTP redirect to untrusted host or non-HTTPS scheme blocked")
)

// RegistryIndex is the signed static catalog published at https://skills.dive.makeup/v1/index.json.
type RegistryIndex struct {
	SchemaVersion  int                  `json:"schema_version"`
	GeneratedAtUTC string               `json:"generated_at_utc"`
	Skills         []RegistrySkillEntry `json:"skills"`
}

// RegistrySkillEntry describes one signed, immutable skill version in index.json.
type RegistrySkillEntry struct {
	Name           string        `json:"name"`
	Version        string        `json:"version"`
	Description    string        `json:"description"`
	License        string        `json:"license"`
	Author         string        `json:"author"`
	OS             []string      `json:"os"`
	Apps           []string      `json:"apps"`
	ExecutionMode  ExecutionMode `json:"execution_mode"`
	RiskCeiling    RiskCeiling   `json:"risk_ceiling"`
	HasScripts     bool          `json:"has_scripts"`
	ManifestURL    string        `json:"manifest_url"`
	ManifestSHA256 string        `json:"manifest_sha256"`
	SkillSHA256    string        `json:"skill_sha256,omitempty"`
}

// PackageFileEntry binds one relative package file path to its exact SHA-256 digest and byte size.
type PackageFileEntry struct {
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

// PackageManifest is the per-version file integrity manifest (manifest.json).
type PackageManifest struct {
	SchemaVersion int                `json:"schema_version"`
	Name          string             `json:"name"`
	Version       string             `json:"version"`
	Files         []PackageFileEntry `json:"files"`
}

// RevokedPackageEntry revokes a specific skill name/version (or all versions when Version == "*").
type RevokedPackageEntry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Reason  string `json:"reason,omitempty"`
}

// RevocationList is the signed emergency kill-switch list published at v1/revoked.json.
type RevocationList struct {
	SchemaVersion   int                   `json:"schema_version"`
	GeneratedAtUTC  string                `json:"generated_at_utc"`
	RevokedSHA256   []string              `json:"revoked_sha256,omitempty"`
	RevokedPackages []RevokedPackageEntry `json:"revoked_packages,omitempty"`
}

// IsRevoked returns true if any supplied hash or (name, version) pair appears in the revocation list.
func (rl *RevocationList) IsRevoked(name, version string, hashes ...string) bool {
	if rl == nil {
		return false
	}
	normName := strings.ToLower(strings.TrimSpace(name))
	normVer := strings.TrimSpace(version)
	for _, pkg := range rl.RevokedPackages {
		if strings.ToLower(strings.TrimSpace(pkg.Name)) == normName {
			pv := strings.TrimSpace(pkg.Version)
			if pv == "*" || pv == "" || pv == normVer {
				return true
			}
		}
	}
	for _, h := range hashes {
		nh := strings.ToLower(strings.TrimSpace(h))
		if nh == "" {
			continue
		}
		for _, rev := range rl.RevokedSHA256 {
			if strings.ToLower(strings.TrimSpace(rev)) == nh {
				return true
			}
		}
	}
	return false
}

// VerifySignedPayload verifies an offline Ed25519 signature over payload.
// Accepts raw 64-byte signature OR standard base64/hex encoded signature bytes.
func VerifySignedPayload(pubKey ed25519.PublicKey, payload, sigBytes []byte) error {
	if len(pubKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: invalid public key length %d", ErrInvalidSignature, len(pubKey))
	}
	if len(payload) == 0 || len(sigBytes) == 0 {
		return fmt.Errorf("%w: empty payload or signature", ErrInvalidSignature)
	}
	rawSig, err := decodeEd25519Sig(sigBytes)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pubKey, payload, rawSig) {
		return ErrInvalidSignature
	}
	return nil
}

// ParseAndVerifyIndex verifies the offline Ed25519 signature of index.json before decoding.
func ParseAndVerifyIndex(pubKey ed25519.PublicKey, indexJSON, sigBytes []byte) (*RegistryIndex, error) {
	if err := VerifySignedPayload(pubKey, indexJSON, sigBytes); err != nil {
		return nil, err
	}
	var idx RegistryIndex
	if err := json.Unmarshal(indexJSON, &idx); err != nil {
		return nil, fmt.Errorf("skills: decode registry index: %w", err)
	}
	if idx.SchemaVersion != CurrentSchemaVersion {
		return nil, fmt.Errorf("%w: unsupported registry index schema_version %d", ErrInvalidSkill, idx.SchemaVersion)
	}
	return &idx, nil
}

// ParseAndVerifyRevocations verifies the offline Ed25519 signature of revoked.json before decoding.
func ParseAndVerifyRevocations(pubKey ed25519.PublicKey, revokedJSON, sigBytes []byte) (*RevocationList, error) {
	if err := VerifySignedPayload(pubKey, revokedJSON, sigBytes); err != nil {
		return nil, err
	}
	var rl RevocationList
	if err := json.Unmarshal(revokedJSON, &rl); err != nil {
		return nil, fmt.Errorf("skills: decode revocation list: %w", err)
	}
	if rl.SchemaVersion != CurrentSchemaVersion {
		return nil, fmt.Errorf("%w: unsupported revocation list schema_version %d", ErrInvalidSkill, rl.SchemaVersion)
	}
	return &rl, nil
}

// VerifyPackageInstall validates a downloaded remote skill package strictly in memory BEFORE
// any disk write:
//  1. Refuses packages with HasScripts==true.
//  2. Checks revocations fail-closed (name/version + manifest/skill SHA-256).
//  3. Verifies manifest.json SHA-256 against entry.ManifestSHA256.
//  4. Enforces total package size <= 512 KiB, rejects path traversal/scripts/, verifies per-file SHA-256.
//  5. Parses and validates SKILL.md via ParseSkillMarkdown with TrustRegistrySigned.
func VerifyPackageInstall(
	entry RegistrySkillEntry,
	manifestJSON []byte,
	files map[string][]byte,
	revocations *RevocationList,
) (*SkillDocument, error) {
	if entry.HasScripts {
		return nil, ErrRemoteScriptsForbidden
	}
	if revocations == nil {
		return nil, ErrRevocationListRequired
	}
	if revocations.SchemaVersion != CurrentSchemaVersion {
		return nil, fmt.Errorf("%w: unsupported revocation list schema_version %d", ErrRevocationListRequired, revocations.SchemaVersion)
	}
	if !isValidSlug(entry.Name, MaxSkillNameLen) {
		return nil, fmt.Errorf("%w: invalid registry skill name %q", ErrInvalidSkill, entry.Name)
	}
	manifestSum := sha256Hex(manifestJSON)
	if !strings.EqualFold(strings.TrimSpace(entry.ManifestSHA256), manifestSum) {
		return nil, fmt.Errorf("%w: manifest.json digest mismatch", ErrDigestMismatch)
	}
	if revocations.IsRevoked(entry.Name, entry.Version, manifestSum, entry.SkillSHA256) {
		return nil, fmt.Errorf("%w: %s@%s", ErrSkillRevoked, entry.Name, entry.Version)
	}

	var manifest PackageManifest
	if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
		return nil, fmt.Errorf("skills: decode package manifest: %w", err)
	}
	if manifest.SchemaVersion != CurrentSchemaVersion || manifest.Name != entry.Name || manifest.Version != entry.Version {
		return nil, fmt.Errorf("%w: package manifest metadata mismatch", ErrInvalidSkill)
	}
	if len(manifest.Files) == 0 {
		return nil, fmt.Errorf("%w: package manifest lists zero files", ErrInvalidSkill)
	}

	expectedPaths := make(map[string]PackageFileEntry, len(manifest.Files))
	var totalBytes int64
	for _, fe := range manifest.Files {
		if err := validateManifestRelPath(fe.Path); err != nil {
			return nil, err
		}
		if fe.SizeBytes < 0 || fe.SizeBytes > MaxPackageTotalBytes {
			return nil, ErrPackageTooLarge
		}
		totalBytes += fe.SizeBytes
		if totalBytes > MaxPackageTotalBytes {
			return nil, ErrPackageTooLarge
		}
		if _, dup := expectedPaths[fe.Path]; dup {
			return nil, fmt.Errorf("%w: duplicate manifest path %q", ErrInvalidSkill, fe.Path)
		}
		expectedPaths[fe.Path] = fe
	}

	if len(files) != len(expectedPaths) {
		return nil, fmt.Errorf("%w: downloaded file count (%d) != manifest count (%d)", ErrDigestMismatch, len(files), len(expectedPaths))
	}

	var skillBytes []byte
	for path, fe := range expectedPaths {
		data, ok := files[path]
		if !ok {
			return nil, fmt.Errorf("%w: missing manifest file %q", ErrDigestMismatch, path)
		}
		if int64(len(data)) != fe.SizeBytes {
			return nil, fmt.Errorf("%w: file %q size mismatch", ErrDigestMismatch, path)
		}
		sum := sha256Hex(data)
		if !strings.EqualFold(strings.TrimSpace(fe.SHA256), sum) {
			return nil, fmt.Errorf("%w: file %q SHA-256 mismatch", ErrDigestMismatch, path)
		}
		if revocations.IsRevoked(entry.Name, entry.Version, sum) {
			return nil, fmt.Errorf("%w: revoked file digest for %s", ErrSkillRevoked, path)
		}
		if path == "SKILL.md" {
			skillBytes = data
			if entry.SkillSHA256 != "" && !strings.EqualFold(strings.TrimSpace(entry.SkillSHA256), sum) {
				return nil, fmt.Errorf("%w: SKILL.md digest disagrees with index entry", ErrDigestMismatch)
			}
		}
	}
	if len(skillBytes) == 0 {
		return nil, fmt.Errorf("%w: package missing SKILL.md", ErrInvalidSkill)
	}

	doc, err := ParseSkillMarkdown(skillBytes, TrustRegistrySigned)
	if err != nil {
		return nil, err
	}
	if doc.Name != entry.Name {
		return nil, fmt.Errorf("%w: SKILL.md name %q != registry entry %q", ErrDirNameMismatch, doc.Name, entry.Name)
	}
	return doc, nil
}

// NewSafeRegistryHTTPClient builds an HTTPS-only, TLS >= 1.2 HTTP client that blocks redirects
// to any host other than allowedHost (defaulting to skills.dive.makeup).
func NewSafeRegistryHTTPClient(allowedHost string, timeout time.Duration) *http.Client {
	host := strings.ToLower(strings.TrimSpace(allowedHost))
	if host == "" {
		host = DefaultRegistryHost
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return ErrDisallowedRedirect
			}
			if !strings.EqualFold(req.URL.Scheme, "https") {
				return ErrDisallowedRedirect
			}
			if !strings.EqualFold(req.URL.Hostname(), host) {
				return ErrDisallowedRedirect
			}
			return nil
		},
	}
}

func validateManifestRelPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || strings.Contains(p, "..") {
		return fmt.Errorf("%w: illegal manifest path %q", ErrPathTraversal, p)
	}
	if p == "SKILL.md" {
		return nil
	}
	if strings.HasPrefix(p, "scripts/") || p == "scripts" {
		return ErrRemoteScriptsForbidden
	}
	if strings.HasPrefix(p, "references/") {
		return nil
	}
	if strings.HasPrefix(p, "assets/") {
		low := strings.ToLower(p)
		if !strings.HasSuffix(low, ".png") && !strings.HasSuffix(low, ".webp") {
			return fmt.Errorf("%w: disallowed asset file %q", ErrInvalidSkill, p)
		}
		return nil
	}
	return fmt.Errorf("%w: disallowed package path %q", ErrInvalidSkill, p)
}

func decodeEd25519Sig(sigBytes []byte) ([]byte, error) {
	if len(sigBytes) == ed25519.SignatureSize {
		return sigBytes, nil
	}
	trimmed := strings.TrimSpace(string(sigBytes))
	if len(trimmed) == ed25519.SignatureSize*2 {
		if raw, err := hex.DecodeString(trimmed); err == nil && len(raw) == ed25519.SignatureSize {
			return raw, nil
		}
	}
	if raw, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(raw) == ed25519.SignatureSize {
		return raw, nil
	}
	if raw, err := base64.RawStdEncoding.DecodeString(trimmed); err == nil && len(raw) == ed25519.SignatureSize {
		return raw, nil
	}
	return nil, fmt.Errorf("%w: malformed Ed25519 signature encoding", ErrInvalidSignature)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
