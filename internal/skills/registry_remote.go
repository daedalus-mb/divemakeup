package skills

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// DefaultRegistryHost is the official static HTTPS host for Dive Makeup Skills.
	DefaultRegistryHost = "dive.makeup"

	// DefaultRegistryBaseURL is the official base URL for Dive Makeup Skills static registry.
	DefaultRegistryBaseURL = "https://dive.makeup/skills"

	// DefaultRegistryPathPrefix confines all registry requests and redirects under /skills/.
	DefaultRegistryPathPrefix = "/skills/"

	// DefaultRegistryKeyID identifies the currently active official Ed25519 signing key.
	DefaultRegistryKeyID = "dive-skills-2026-v1"

	// DefaultRegistryPublicKeyHex is the embedded offline Ed25519 public key (private key is strictly offline).
	DefaultRegistryPublicKeyHex = "de99f786255ed0452971033fa9717e823cbaeb8969776284ee88aed3e41bae39"

	maxReleaseJSONBytes = 64 * 1024
	maxSigBytes         = 1024
	maxIndexJSONBytes   = 256 * 1024
	maxRevokedJSONBytes = 256 * 1024
	maxManifestBytes    = 64 * 1024
	maxVersionLen       = 64
	registryUserAgent   = "DiveMakeup-Skills/1"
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

	// ErrDisallowedRedirect blocks HTTP redirects away from the official HTTPS registry host or path prefix.
	ErrDisallowedRedirect = errors.New("skills: registry HTTP redirect to untrusted host, path, or non-HTTPS scheme blocked")

	// ErrReleaseExpired rejects expired signed release descriptors (freeze attack protection).
	ErrReleaseExpired = errors.New("skills: registry release descriptor has expired")

	// ErrReleaseRollback rejects release descriptors with a release_seq lower than the persisted minimum.
	ErrReleaseRollback = errors.New("skills: registry release sequence rollback rejected")

	// ErrUnknownSigningKey rejects release descriptors signed by an unknown key_id.
	ErrUnknownSigningKey = errors.New("skills: unknown registry signing key_id")

	// ErrUntrustedCatalog rejects installation attempts without a valid FetchCatalog handle.
	ErrUntrustedCatalog = errors.New("skills: verified catalog handle is required")
)

// DefaultRegistryPublicKey decodes the embedded official Ed25519 registry public key.
func DefaultRegistryPublicKey() (ed25519.PublicKey, error) {
	raw, err := hex.DecodeString(DefaultRegistryPublicKeyHex)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: invalid embedded default registry public key", ErrInvalidSignature)
	}
	return ed25519.PublicKey(raw), nil
}

// DefaultRegistryTrustedKeys returns the key_id -> Ed25519 public key trust map for key rotation.
func DefaultRegistryTrustedKeys() map[string]ed25519.PublicKey {
	pub, err := DefaultRegistryPublicKey()
	if err != nil {
		return map[string]ed25519.PublicKey{}
	}
	return map[string]ed25519.PublicKey{
		DefaultRegistryKeyID: pub,
	}
}

// RegistryRelease is the top-level signed release descriptor published at v1/release.json.
// It binds key_id, monotonic release_seq (anti-rollback), expires_at_utc (anti-freeze),
// and the exact SHA-256 + byte size of both index.json and revoked.json (anti-mix-and-match).
type RegistryRelease struct {
	SchemaVersion    int    `json:"schema_version"`
	KeyID            string `json:"key_id"`
	ReleaseSeq       uint64 `json:"release_seq"`
	GeneratedAtUTC   string `json:"generated_at_utc"`
	ExpiresAtUTC     string `json:"expires_at_utc"`
	IndexPath        string `json:"index_path"`
	IndexSHA256      string `json:"index_sha256"`
	IndexSizeBytes   int64  `json:"index_size_bytes"`
	RevokedPath      string `json:"revoked_path"`
	RevokedSHA256    string `json:"revoked_sha256"`
	RevokedSizeBytes int64  `json:"revoked_size_bytes"`
}

// RegistryIndex is the static catalog published at https://dive.makeup/skills/v1/index.json.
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

// RevocationList is the emergency kill-switch list published at v1/revoked.json.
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

// ParseAndVerifyRelease verifies release.json against trustedKeys[rel.KeyID], checks expiry,
// enforces monotonic release_seq >= minReleaseSeq, and validates referenced paths and digests.
func ParseAndVerifyRelease(
	trustedKeys map[string]ed25519.PublicKey,
	releaseJSON, sigBytes []byte,
	now time.Time,
	minReleaseSeq uint64,
) (*RegistryRelease, error) {
	if len(releaseJSON) == 0 || len(releaseJSON) > maxReleaseJSONBytes {
		return nil, fmt.Errorf("%w: invalid release.json size", ErrInvalidSignature)
	}
	if len(sigBytes) == 0 || len(sigBytes) > maxSigBytes {
		return nil, fmt.Errorf("%w: invalid release.json.sig size", ErrInvalidSignature)
	}
	var rel RegistryRelease
	if err := json.Unmarshal(releaseJSON, &rel); err != nil {
		return nil, fmt.Errorf("skills: decode registry release: %w", err)
	}
	keyID := strings.TrimSpace(rel.KeyID)
	if keyID == "" {
		return nil, fmt.Errorf("%w: empty key_id", ErrUnknownSigningKey)
	}
	pub, ok := trustedKeys[keyID]
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: %q", ErrUnknownSigningKey, keyID)
	}
	if err := VerifySignedPayload(pub, releaseJSON, sigBytes); err != nil {
		return nil, err
	}
	if rel.SchemaVersion != CurrentSchemaVersion {
		return nil, fmt.Errorf("%w: unsupported release schema_version %d", ErrInvalidSkill, rel.SchemaVersion)
	}
	genAt, err := time.Parse(time.RFC3339, strings.TrimSpace(rel.GeneratedAtUTC))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid generated_at_utc", ErrInvalidSkill)
	}
	expAt, err := time.Parse(time.RFC3339, strings.TrimSpace(rel.ExpiresAtUTC))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid expires_at_utc", ErrInvalidSkill)
	}
	if expAt.Before(genAt) {
		return nil, fmt.Errorf("%w: expires_at_utc precedes generated_at_utc", ErrInvalidSkill)
	}
	if now.IsZero() {
		now = time.Now()
	}
	if now.UTC().After(expAt.UTC()) {
		return nil, fmt.Errorf("%w: expired at %s", ErrReleaseExpired, rel.ExpiresAtUTC)
	}
	if rel.ReleaseSeq < minReleaseSeq {
		return nil, fmt.Errorf("%w: release_seq %d < min %d", ErrReleaseRollback, rel.ReleaseSeq, minReleaseSeq)
	}
	if err := validateCatalogRelPath(rel.IndexPath); err != nil {
		return nil, err
	}
	if err := validateCatalogRelPath(rel.RevokedPath); err != nil {
		return nil, err
	}
	if !isHexSHA256(rel.IndexSHA256) || !isHexSHA256(rel.RevokedSHA256) {
		return nil, fmt.Errorf("%w: invalid SHA-256 digest in release descriptor", ErrDigestMismatch)
	}
	if rel.IndexSizeBytes <= 0 || rel.IndexSizeBytes > maxIndexJSONBytes {
		return nil, fmt.Errorf("%w: invalid index_size_bytes %d", ErrInvalidSkill, rel.IndexSizeBytes)
	}
	if rel.RevokedSizeBytes <= 0 || rel.RevokedSizeBytes > maxRevokedJSONBytes {
		return nil, fmt.Errorf("%w: invalid revoked_size_bytes %d", ErrInvalidSkill, rel.RevokedSizeBytes)
	}
	return &rel, nil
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
//  4. Enforces total package size <= 512 KiB, rejects path traversal/scripts/, detects
//     cross-platform case-insensitive path collisions, and verifies per-file SHA-256.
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

	manifest, expectedPaths, err := parseAndValidateManifest(entry, manifestJSON)
	if err != nil {
		return nil, err
	}
	_ = manifest

	if len(files) != len(expectedPaths) {
		return nil, fmt.Errorf("%w: downloaded file count (%d) != manifest count (%d)", ErrDigestMismatch, len(files), len(expectedPaths))
	}

	var skillBytes []byte
	for p, fe := range expectedPaths {
		data, ok := files[p]
		if !ok {
			return nil, fmt.Errorf("%w: missing manifest file %q", ErrDigestMismatch, p)
		}
		if int64(len(data)) != fe.SizeBytes {
			return nil, fmt.Errorf("%w: file %q size mismatch", ErrDigestMismatch, p)
		}
		sum := sha256Hex(data)
		if !strings.EqualFold(strings.TrimSpace(fe.SHA256), sum) {
			return nil, fmt.Errorf("%w: file %q SHA-256 mismatch", ErrDigestMismatch, p)
		}
		if revocations.IsRevoked(entry.Name, entry.Version, sum) {
			return nil, fmt.Errorf("%w: revoked file digest for %s", ErrSkillRevoked, p)
		}
		if p == "SKILL.md" {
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

func parseAndValidateManifest(entry RegistrySkillEntry, manifestJSON []byte) (PackageManifest, map[string]PackageFileEntry, error) {
	var manifest PackageManifest
	if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
		return PackageManifest{}, nil, fmt.Errorf("skills: decode package manifest: %w", err)
	}
	if manifest.SchemaVersion != CurrentSchemaVersion || manifest.Name != entry.Name || manifest.Version != entry.Version {
		return PackageManifest{}, nil, fmt.Errorf("%w: package manifest metadata mismatch", ErrInvalidSkill)
	}
	if len(manifest.Files) == 0 {
		return PackageManifest{}, nil, fmt.Errorf("%w: package manifest lists zero files", ErrInvalidSkill)
	}
	expectedPaths := make(map[string]PackageFileEntry, len(manifest.Files))
	seenLower := make(map[string]string, len(manifest.Files))
	var totalBytes int64
	for _, fe := range manifest.Files {
		if err := validateManifestRelPath(fe.Path); err != nil {
			return PackageManifest{}, nil, err
		}
		if fe.SizeBytes < 0 || fe.SizeBytes > MaxPackageTotalBytes {
			return PackageManifest{}, nil, ErrPackageTooLarge
		}
		totalBytes += fe.SizeBytes
		if totalBytes > MaxPackageTotalBytes {
			return PackageManifest{}, nil, ErrPackageTooLarge
		}
		if _, dup := expectedPaths[fe.Path]; dup {
			return PackageManifest{}, nil, fmt.Errorf("%w: duplicate manifest path %q", ErrInvalidSkill, fe.Path)
		}
		// Reject case-insensitive collisions (protects macOS/Windows case-insensitive filesystems).
		low := strings.ToLower(fe.Path)
		if prev, col := seenLower[low]; col {
			return PackageManifest{}, nil, fmt.Errorf("%w: case-insensitive path collision %q vs %q", ErrInvalidSkill, prev, fe.Path)
		}
		seenLower[low] = fe.Path
		expectedPaths[fe.Path] = fe
	}
	if _, ok := expectedPaths["SKILL.md"]; !ok {
		return PackageManifest{}, nil, fmt.Errorf("%w: package missing SKILL.md", ErrInvalidSkill)
	}
	return manifest, expectedPaths, nil
}

// VerifiedCatalog is an opaque, unforgeable handle returned by RemoteRegistryClient.FetchCatalog
// after verifying v1/release.json.sig, anti-rollback release_seq, expiry, and exact SHA-256 digests
// of both index.json and revoked.json.
type VerifiedCatalog struct {
	release     RegistryRelease
	index       RegistryIndex
	revocations RevocationList
	fetchedAt   time.Time
	verified    bool
	baseURL     string
	clientID    string
}

// Release returns a defensive copy of the verified release descriptor.
func (vc *VerifiedCatalog) Release() RegistryRelease {
	if vc == nil {
		return RegistryRelease{}
	}
	return vc.release
}

// Entries returns defensive copies of all entries from the verified catalog index.
func (vc *VerifiedCatalog) Entries() []RegistrySkillEntry {
	if vc == nil || !vc.verified {
		return nil
	}
	out := make([]RegistrySkillEntry, len(vc.index.Skills))
	for i, e := range vc.index.Skills {
		out[i] = cloneRegistryEntry(e)
	}
	return out
}

// IsRevoked reports whether the specified package or digest is revoked in this verified catalog.
func (vc *VerifiedCatalog) IsRevoked(name, version string, hashes ...string) bool {
	if vc == nil || !vc.verified {
		return true
	}
	return vc.revocations.IsRevoked(name, version, hashes...)
}

// FindEntry looks up a single skill entry by exact name.
func (vc *VerifiedCatalog) FindEntry(name string) (RegistrySkillEntry, bool) {
	if vc == nil || !vc.verified {
		return RegistrySkillEntry{}, false
	}
	target := strings.TrimSpace(name)
	for _, e := range vc.index.Skills {
		if e.Name == target {
			return cloneRegistryEntry(e), true
		}
	}
	return RegistrySkillEntry{}, false
}

func cloneRegistryEntry(e RegistrySkillEntry) RegistrySkillEntry {
	e.OS = append([]string(nil), e.OS...)
	e.Apps = append([]string(nil), e.Apps...)
	return e
}

// RemoteRegistryClient fetches and verifies signed static skill catalogs and installs packages
// transactionally using Go's kernel-confined os.OpenRoot.
type RemoteRegistryClient struct {
	BaseURL           string
	AllowedHost       string
	AllowedPathPrefix string
	TrustedKeys       map[string]ed25519.PublicKey
	HTTPClient        *http.Client
	NowFn             func() time.Time
}

// NewDefaultRemoteRegistryClient builds a client pinned to https://dive.makeup/skills with the
// embedded official Ed25519 key ring and zero-cookie HTTPS TLS >= 1.2 transport.
func NewDefaultRemoteRegistryClient() *RemoteRegistryClient {
	return &RemoteRegistryClient{
		BaseURL:           DefaultRegistryBaseURL,
		AllowedHost:       DefaultRegistryHost,
		AllowedPathPrefix: DefaultRegistryPathPrefix,
		TrustedKeys:       DefaultRegistryTrustedKeys(),
		HTTPClient:        NewSafeRegistryHTTPClientWithPrefix(DefaultRegistryHost, DefaultRegistryPathPrefix, 15*time.Second),
		NowFn:             time.Now,
	}
}

func (c *RemoteRegistryClient) normalizedConfig() (baseURL, allowedHost, pathPrefix string, keys map[string]ed25519.PublicKey, hc *http.Client, now time.Time) {
	baseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultRegistryBaseURL
	}
	allowedHost = strings.ToLower(strings.TrimSpace(c.AllowedHost))
	if allowedHost == "" {
		allowedHost = DefaultRegistryHost
	}
	pathPrefix = strings.TrimSpace(c.AllowedPathPrefix)
	if pathPrefix == "" {
		pathPrefix = DefaultRegistryPathPrefix
	}
	keys = c.TrustedKeys
	if len(keys) == 0 {
		keys = DefaultRegistryTrustedKeys()
	}
	hc = c.HTTPClient
	if hc == nil {
		hc = NewSafeRegistryHTTPClientWithPrefix(allowedHost, pathPrefix, 15*time.Second)
	}
	if c.NowFn != nil {
		now = c.NowFn()
	} else {
		now = time.Now()
	}
	return
}

func (c *RemoteRegistryClient) clientID() string {
	baseURL, allowedHost, pathPrefix, _, _, _ := c.normalizedConfig()
	return baseURL + "|" + allowedHost + "|" + pathPrefix
}

// FetchCatalog fetches v1/release.json (+ .sig), verifies the signature/expiry/anti-rollback
// sequence, downloads the bound index.json and revoked.json, verifies their exact SHA-256 and
// byte lengths, and returns an unforgeable *VerifiedCatalog handle.
func (c *RemoteRegistryClient) FetchCatalog(ctx context.Context, minReleaseSeq uint64) (*VerifiedCatalog, error) {
	if c == nil {
		return nil, errors.New("skills: nil RemoteRegistryClient")
	}
	baseURL, allowedHost, pathPrefix, keys, hc, now := c.normalizedConfig()

	relBytes, err := fetchRegistryBytes(ctx, hc, baseURL, allowedHost, pathPrefix, "v1/release.json", maxReleaseJSONBytes)
	if err != nil {
		return nil, err
	}
	relSig, err := fetchRegistryBytes(ctx, hc, baseURL, allowedHost, pathPrefix, "v1/release.json.sig", maxSigBytes)
	if err != nil {
		return nil, err
	}
	rel, err := ParseAndVerifyRelease(keys, relBytes, relSig, now, minReleaseSeq)
	if err != nil {
		return nil, err
	}

	idxBytes, err := fetchRegistryBytes(ctx, hc, baseURL, allowedHost, pathPrefix, rel.IndexPath, rel.IndexSizeBytes)
	if err != nil {
		return nil, err
	}
	if int64(len(idxBytes)) != rel.IndexSizeBytes || !strings.EqualFold(sha256Hex(idxBytes), strings.TrimSpace(rel.IndexSHA256)) {
		return nil, fmt.Errorf("%w: index.json digest or size disagrees with signed release", ErrDigestMismatch)
	}
	var idx RegistryIndex
	if err := json.Unmarshal(idxBytes, &idx); err != nil {
		return nil, fmt.Errorf("skills: decode registry index: %w", err)
	}
	if idx.SchemaVersion != CurrentSchemaVersion {
		return nil, fmt.Errorf("%w: unsupported registry index schema_version %d", ErrInvalidSkill, idx.SchemaVersion)
	}

	revBytes, err := fetchRegistryBytes(ctx, hc, baseURL, allowedHost, pathPrefix, rel.RevokedPath, rel.RevokedSizeBytes)
	if err != nil {
		return nil, err
	}
	if int64(len(revBytes)) != rel.RevokedSizeBytes || !strings.EqualFold(sha256Hex(revBytes), strings.TrimSpace(rel.RevokedSHA256)) {
		return nil, fmt.Errorf("%w: revoked.json digest or size disagrees with signed release", ErrDigestMismatch)
	}
	var rl RevocationList
	if err := json.Unmarshal(revBytes, &rl); err != nil {
		return nil, fmt.Errorf("skills: decode revocation list: %w", err)
	}
	if rl.SchemaVersion != CurrentSchemaVersion {
		return nil, fmt.Errorf("%w: unsupported revocation list schema_version %d", ErrInvalidSkill, rl.SchemaVersion)
	}

	return &VerifiedCatalog{
		release:     *rel,
		index:       idx,
		revocations: rl,
		fetchedAt:   now,
		verified:    true,
		baseURL:     baseURL,
		clientID:    baseURL + "|" + allowedHost + "|" + pathPrefix,
	}, nil
}

// InstallFromCatalog downloads, verifies strictly in memory, stages, and transactionally installs
// one skill package from an authenticated *VerifiedCatalog into destUserDir/<skillName>/.
// Enforces catalog.Release().ReleaseSeq >= minReleaseSeq fail-closed so a stale catalog can NEVER
// install a package revoked in a newer accepted release (Codex P1-1).
func (c *RemoteRegistryClient) InstallFromCatalog(
	ctx context.Context,
	catalog *VerifiedCatalog,
	minReleaseSeq uint64,
	skillName, expectedVersion, expectedManifestSHA256 string,
	destUserDir string,
	allowOverwrite bool,
) (*SkillDocument, string, error) {
	if c == nil {
		return nil, "", errors.New("skills: nil RemoteRegistryClient")
	}
	if catalog == nil || !catalog.verified {
		return nil, "", ErrUntrustedCatalog
	}
	if catalog.release.ReleaseSeq < minReleaseSeq {
		return nil, "", fmt.Errorf("%w: stale catalog release_seq %d < accepted %d", ErrReleaseRollback, catalog.release.ReleaseSeq, minReleaseSeq)
	}
	baseURL, allowedHost, pathPrefix, _, hc, now := c.normalizedConfig()
	if catalog.clientID != (baseURL + "|" + allowedHost + "|" + pathPrefix) {
		return nil, "", ErrUntrustedCatalog
	}
	expAt, err := time.Parse(time.RFC3339, strings.TrimSpace(catalog.release.ExpiresAtUTC))
	if err != nil || now.UTC().After(expAt.UTC()) {
		return nil, "", ErrReleaseExpired
	}

	entry, ok := catalog.FindEntry(skillName)
	if !ok {
		return nil, "", fmt.Errorf("%w: skill %q not found in verified catalog", ErrInvalidSkill, skillName)
	}
	if entry.Version != strings.TrimSpace(expectedVersion) {
		return nil, "", fmt.Errorf("%w: catalog version %q != expected %q", ErrDigestMismatch, entry.Version, expectedVersion)
	}
	if !strings.EqualFold(strings.TrimSpace(entry.ManifestSHA256), strings.TrimSpace(expectedManifestSHA256)) {
		return nil, "", fmt.Errorf("%w: catalog manifest digest != expected digest", ErrDigestMismatch)
	}
	if entry.HasScripts {
		return nil, "", ErrRemoteScriptsForbidden
	}
	if catalog.revocations.IsRevoked(entry.Name, entry.Version, entry.ManifestSHA256, entry.SkillSHA256) {
		return nil, "", fmt.Errorf("%w: %s@%s", ErrSkillRevoked, entry.Name, entry.Version)
	}
	if err := validateManifestURL(entry.Name, entry.Version, entry.ManifestURL); err != nil {
		return nil, "", err
	}

	cleanUserDir, err := ensureSafeRootDir(destUserDir)
	if err != nil {
		return nil, "", err
	}
	if !allowOverwrite {
		targetDir := filepath.Join(cleanUserDir, entry.Name)
		if info, serr := os.Lstat(targetDir); serr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, "", fmt.Errorf("%w: %s", ErrSymlinkForbidden, entry.Name)
			}
			return nil, "", fmt.Errorf("%w: %s", ErrSkillAlreadyExists, entry.Name)
		} else if !errors.Is(serr, os.ErrNotExist) {
			return nil, "", serr
		}
	}

	// 1. Download manifest.json and verify SHA-256 BEFORE parsing or requesting any package files.
	manifestJSON, err := fetchRegistryBytes(ctx, hc, baseURL, allowedHost, pathPrefix, entry.ManifestURL, maxManifestBytes)
	if err != nil {
		return nil, "", err
	}
	if !strings.EqualFold(sha256Hex(manifestJSON), strings.TrimSpace(entry.ManifestSHA256)) {
		return nil, "", fmt.Errorf("%w: manifest.json digest mismatch", ErrDigestMismatch)
	}
	manifest, _, err := parseAndValidateManifest(entry, manifestJSON)
	if err != nil {
		return nil, "", err
	}

	// 2. Download every declared file relative to manifest directory under strict size limits.
	manifestDir := path.Dir(entry.ManifestURL)
	files := make(map[string][]byte, len(manifest.Files))
	var downloadedTotal int64
	for _, fe := range manifest.Files {
		remaining := MaxPackageTotalBytes - downloadedTotal
		if fe.SizeBytes > remaining {
			return nil, "", ErrPackageTooLarge
		}
		fileRelURL := path.Join(manifestDir, fe.Path)
		data, ferr := fetchRegistryBytes(ctx, hc, baseURL, allowedHost, pathPrefix, fileRelURL, fe.SizeBytes)
		if ferr != nil {
			return nil, "", ferr
		}
		downloadedTotal += int64(len(data))
		if downloadedTotal > MaxPackageTotalBytes {
			return nil, "", ErrPackageTooLarge
		}
		files[fe.Path] = data
	}

	// 3. Full in-memory verification (digests, revocations, SKILL.md parse & validate).
	doc, err := VerifyPackageInstall(entry, manifestJSON, files, &catalog.revocations)
	if err != nil {
		return nil, "", err
	}

	// 4. Transactional directory install via os.OpenRoot (stage -> re-verify -> backup/swap/rollback).
	if err := installPackageTransactional(cleanUserDir, entry.Name, files, allowOverwrite); err != nil {
		return nil, "", err
	}
	installedPath := filepath.Join(cleanUserDir, entry.Name, "SKILL.md")
	doc.SourcePath = installedPath
	return doc, installedPath, nil
}

func installPackageTransactional(cleanUserDir, skillName string, files map[string][]byte, allowOverwrite bool) error {
	root, err := os.OpenRoot(cleanUserDir)
	if err != nil {
		return err
	}
	defer root.Close()

	var targetExists bool
	if st, serr := root.Lstat(skillName); serr == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlinkForbidden, skillName)
		}
		if !allowOverwrite {
			return fmt.Errorf("%w: %s", ErrSkillAlreadyExists, skillName)
		}
		targetExists = true
	} else if !errors.Is(serr, os.ErrNotExist) {
		return serr
	}

	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	suffix := hex.EncodeToString(rnd[:])
	stagingName := ".staging-" + skillName + "-" + suffix
	backupName := ".backup-" + skillName + "-" + suffix

	if err := root.Mkdir(stagingName, 0o700); err != nil {
		return err
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = removeAllInRoot(root, stagingName)
		}
	}()

	stagingRoot, err := root.OpenRoot(stagingName)
	if err != nil {
		return err
	}
	for relPath, data := range files {
		if err := writeFileInRoot0600(stagingRoot, relPath, data); err != nil {
			_ = stagingRoot.Close()
			return err
		}
	}
	// Re-verify SHA-256 of every staged file before commit.
	for relPath, wantBytes := range files {
		gotBytes, err := openRegularFileInRoot(stagingRoot, relPath, MaxPackageTotalBytes)
		if err != nil {
			_ = stagingRoot.Close()
			return err
		}
		if !strings.EqualFold(sha256Hex(gotBytes), sha256Hex(wantBytes)) {
			_ = stagingRoot.Close()
			return fmt.Errorf("%w: staged file %q verification failed", ErrDigestMismatch, relPath)
		}
	}
	if err := stagingRoot.Close(); err != nil {
		return err
	}

	if targetExists {
		if err := root.Rename(skillName, backupName); err != nil {
			return err
		}
		if err := root.Rename(stagingName, skillName); err != nil {
			// Roll back original directory on swap failure.
			_ = root.Rename(backupName, skillName)
			return err
		}
		cleanupStaging = false
		_ = removeAllInRoot(root, backupName)
		return nil
	}

	if err := root.Rename(stagingName, skillName); err != nil {
		return err
	}
	cleanupStaging = false
	return nil
}

func writeFileInRoot0600(root *os.Root, relPath string, data []byte) error {
	relSlash := path.Clean(strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/"))
	if relSlash == "" || relSlash == "." || relSlash == ".." || strings.HasPrefix(relSlash, "/") || strings.HasPrefix(relSlash, "../") {
		return fmt.Errorf("%w: invalid relative staging path %q", ErrPathTraversal, relPath)
	}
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
	f, err := root.OpenFile(relSlash, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := f.Chmod(0o600); err != nil {
			_ = f.Close()
			return err
		}
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func removeAllInRoot(root *os.Root, rel string) error {
	info, err := root.Lstat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return root.Remove(rel)
	}
	f, err := root.Open(rel)
	if err != nil {
		return err
	}
	entries, rerr := f.ReadDir(-1)
	_ = f.Close()
	if rerr != nil {
		return rerr
	}
	for _, ent := range entries {
		child := path.Join(rel, ent.Name())
		if err := removeAllInRoot(root, child); err != nil {
			return err
		}
	}
	return root.Remove(rel)
}

func fetchRegistryBytes(ctx context.Context, hc *http.Client, baseURL, allowedHost, allowedPathPrefix, relPath string, maxBytes int64) ([]byte, error) {
	if err := validateCatalogRelPath(relPath); err != nil {
		return nil, err
	}
	fullURL := strings.TrimRight(baseURL, "/") + "/" + relPath
	u, err := url.Parse(fullURL)
	if err != nil {
		return nil, fmt.Errorf("%w: parse registry URL", ErrDisallowedRedirect)
	}
	if err := validateRegistryURL(u, allowedHost, allowedPathPrefix); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	// Privacy invariant: send minimal static User-Agent only (zero cookies, device IDs, OS telemetry, or auth headers).
	req.Header.Set("User-Agent", registryUserAgent)

	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("skills: registry HTTP %d for %s", resp.StatusCode, relPath)
	}
	if resp.ContentLength > maxBytes {
		return nil, ErrPackageTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrPackageTooLarge
	}
	return data, nil
}

// NewSafeRegistryHTTPClient builds an HTTPS-only, TLS >= 1.2, zero-cookie HTTP client that blocks
// redirects to any host other than allowedHost (defaulting to dive.makeup).
func NewSafeRegistryHTTPClient(allowedHost string, timeout time.Duration) *http.Client {
	return NewSafeRegistryHTTPClientWithPrefix(allowedHost, "", timeout)
}

// NewSafeRegistryHTTPClientWithPrefix builds an HTTPS-only, TLS >= 1.2, zero-cookie HTTP client
// that enforces allowedHost and allowedPathPrefix on every HTTP redirect.
func NewSafeRegistryHTTPClientWithPrefix(allowedHost, allowedPathPrefix string, timeout time.Duration) *http.Client {
	host := strings.ToLower(strings.TrimSpace(allowedHost))
	if host == "" {
		host = DefaultRegistryHost
	}
	prefix := strings.TrimSpace(allowedPathPrefix)
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &http.Client{
		Jar:     nil, // Zero cookies stored or sent.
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
			return validateRegistryURL(req.URL, host, prefix)
		},
	}
}

func validateRegistryURL(u *url.URL, allowedHost, allowedPathPrefix string) error {
	if u == nil {
		return ErrDisallowedRedirect
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return ErrDisallowedRedirect
	}
	if u.User != nil {
		return ErrDisallowedRedirect
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return ErrDisallowedRedirect
	}
	want := strings.ToLower(strings.TrimSpace(allowedHost))
	if _, wantPort, err := net.SplitHostPort(want); err == nil && wantPort != "" {
		// Explicit host:port (used by local TLS test servers).
		if !strings.EqualFold(u.Host, want) {
			return ErrDisallowedRedirect
		}
	} else {
		if !strings.EqualFold(u.Hostname(), want) {
			return ErrDisallowedRedirect
		}
		if p := u.Port(); p != "" && p != "443" {
			return ErrDisallowedRedirect
		}
	}
	escaped := strings.ToLower(u.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") || strings.Contains(escaped, "%2e") {
		return ErrDisallowedRedirect
	}
	if strings.Contains(u.Path, `\`) {
		return ErrDisallowedRedirect
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == ".." || seg == "." {
			return ErrDisallowedRedirect
		}
	}
	if allowedPathPrefix != "" && !strings.HasPrefix(u.Path, allowedPathPrefix) {
		return ErrDisallowedRedirect
	}
	return nil
}

func validateCatalogRelPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, `\?#%`) {
		return fmt.Errorf("%w: illegal registry relative path %q", ErrPathTraversal, p)
	}
	if !strings.HasPrefix(p, "v1/") {
		return fmt.Errorf("%w: registry path must start with v1/: %q", ErrPathTraversal, p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%w: unsafe registry path segment in %q", ErrPathTraversal, p)
		}
	}
	return nil
}

func validateManifestURL(skillName, version, manifestURL string) error {
	if !isValidSlug(skillName, MaxSkillNameLen) {
		return fmt.Errorf("%w: invalid skill name %q", ErrInvalidSkill, skillName)
	}
	if !isSafeVersionToken(version) {
		return fmt.Errorf("%w: invalid version token %q", ErrInvalidSkill, version)
	}
	expected := "v1/packages/" + skillName + "/" + version + "/manifest.json"
	if manifestURL != expected {
		return fmt.Errorf("%w: manifest_url %q must equal %q", ErrPathTraversal, manifestURL, expected)
	}
	return nil
}

func isSafeVersionToken(v string) bool {
	if v == "" || len(v) > maxVersionLen || v == "." || v == ".." || strings.Contains(v, "..") {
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

func isHexSHA256(s string) bool {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) != 64 {
		return false
	}
	_, err := hex.DecodeString(trimmed)
	return err == nil
}

func validateManifestRelPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || strings.Contains(p, "..") || strings.ContainsAny(p, "?#%") {
		return fmt.Errorf("%w: illegal manifest path %q", ErrPathTraversal, p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%w: illegal manifest path segment in %q", ErrPathTraversal, p)
		}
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
