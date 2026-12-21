package config

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
)

const (
	// PinnedSherpaOnnxTag pins the verified sherpa-onnx release used by Dive Makeup's
	// zero-port local STT engine (Direct builds only; disabled in MAS/MSStore builds).
	PinnedSherpaOnnxTag = "v2.0.4"

	// PinnedSherpaOnnxLicense documents the upstream sherpa-onnx software license.
	PinnedSherpaOnnxLicense = "Apache-2.0"

	// DefaultLocalSTTModelID is the curated default offline multilingual STT model.
	DefaultLocalSTTModelID = "sensevoice-small-int8"
)

// LocalSTTModelSpec describes a verified, SHA-256-pinned offline speech-to-text model archive.
type LocalSTTModelSpec struct {
	ID              string   `json:"id"`
	DisplayName     string   `json:"display_name"`
	ServedModelName string   `json:"served_model_name"`
	ArchiveFormat   string   `json:"archive_format"`
	SizeBytes       int64    `json:"size_bytes"`
	DownloadURL     string   `json:"download_url"`
	SHA256          string   `json:"sha256"`
	ModelRelFile    string   `json:"model_rel_file"`
	TokensRelFile   string   `json:"tokens_rel_file"`
	License         string   `json:"license"`
	Languages       []string `json:"languages"`
}

// LocalSTTRuntimeSpec describes a verified, SHA-256-pinned sherpa-onnx runtime archive for one target OS/arch.
type LocalSTTRuntimeSpec struct {
	GOOS          string `json:"goos"`
	GOARCH        string `json:"goarch"`
	Tag           string `json:"tag"`
	ArchiveFormat string `json:"archive_format"`
	SizeBytes     int64  `json:"size_bytes"`
	DownloadURL   string `json:"download_url"`
	SHA256        string `json:"sha256"`
	BinaryName    string `json:"binary_name"`
	License       string `json:"license"`
}

var allowedLocalSTTHosts = map[string]struct{}{
	"github.com":                           {},
	"objects.githubusercontent.com":        {},
	"release-assets.githubusercontent.com": {},
}

var curatedLocalSTTModels = []LocalSTTModelSpec{
	{
		ID:              DefaultLocalSTTModelID,
		DisplayName:     "SenseVoice-Small int8",
		ServedModelName: "sensevoice-small-int8",
		ArchiveFormat:   "tar.bz2",
		SizeBytes:       165783878,
		DownloadURL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2025-09-09.tar.bz2",
		SHA256:          "7305f7905bfcf77fa0b39388a313f3da35c68d971661a65475b56fb2162c8e63",
		ModelRelFile:    "model.int8.onnx",
		TokensRelFile:   "tokens.txt",
		License:         "FunASR Model License",
		Languages:       []string{"zh", "en", "ja", "ko", "yue"},
	},
}

var curatedLocalSTTRuntimes = []LocalSTTRuntimeSpec{
	{
		GOOS:          "darwin",
		GOARCH:        "arm64",
		Tag:           PinnedSherpaOnnxTag,
		ArchiveFormat: "tar.bz2",
		SizeBytes:     32212661,
		DownloadURL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/sherpa-onnx-v2.0.4-osx-arm64-shared.tar.bz2",
		SHA256:        "c90764fa60b1a9df34e67e2770a41d1f55e7e412c0f8a38cf43415b5ab8e028e",
		BinaryName:    "sherpa-onnx-offline",
		License:       PinnedSherpaOnnxLicense,
	},
	{
		GOOS:          "darwin",
		GOARCH:        "amd64",
		Tag:           PinnedSherpaOnnxTag,
		ArchiveFormat: "tar.bz2",
		SizeBytes:     36139889,
		DownloadURL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/sherpa-onnx-v2.0.4-osx-x64-shared.tar.bz2",
		SHA256:        "c4b5c47486516affccd26200e14dd0c4553fee1e8239bce901dac4e9948d7bf5",
		BinaryName:    "sherpa-onnx-offline",
		License:       PinnedSherpaOnnxLicense,
	},
	{
		GOOS:          "linux",
		GOARCH:        "amd64",
		Tag:           PinnedSherpaOnnxTag,
		ArchiveFormat: "tar.bz2",
		SizeBytes:     45551496,
		DownloadURL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/sherpa-onnx-v2.0.4-linux-x64-shared.tar.bz2",
		SHA256:        "941e4d2617bd6cc7a57c0b5db13d1066cecaf1972c500e885bbfd754d441f4d0",
		BinaryName:    "sherpa-onnx-offline",
		License:       PinnedSherpaOnnxLicense,
	},
	{
		GOOS:          "linux",
		GOARCH:        "arm64",
		Tag:           PinnedSherpaOnnxTag,
		ArchiveFormat: "tar.bz2",
		SizeBytes:     43867763,
		DownloadURL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/sherpa-onnx-v2.0.4-linux-aarch64-shared-cpu.tar.bz2",
		SHA256:        "e17a7c8a8871863f7d6ea5521d33b1ac9700dbf5ee131772834fbe17a1eced4e",
		BinaryName:    "sherpa-onnx-offline",
		License:       PinnedSherpaOnnxLicense,
	},
	{
		GOOS:          "windows",
		GOARCH:        "amd64",
		Tag:           PinnedSherpaOnnxTag,
		ArchiveFormat: "tar.bz2",
		SizeBytes:     27600878,
		DownloadURL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/sherpa-onnx-v2.0.4-win-x64-shared-MD-Release-no-tts.tar.bz2",
		SHA256:        "1499cb2ef70798fec2cd9061ef7d632b4cd437bb6505d253d19f8fa4156bba24",
		BinaryName:    "sherpa-onnx-offline.exe",
		License:       PinnedSherpaOnnxLicense,
	},
	{
		GOOS:          "windows",
		GOARCH:        "arm64",
		Tag:           PinnedSherpaOnnxTag,
		ArchiveFormat: "tar.bz2",
		SizeBytes:     26469289,
		DownloadURL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/sherpa-onnx-v2.0.4-win-arm64-shared-MD-Release-no-tts.tar.bz2",
		SHA256:        "45dc04df60957f4385dddea2fa55695381a03641305955788db768b7d62fb206",
		BinaryName:    "sherpa-onnx-offline.exe",
		License:       PinnedSherpaOnnxLicense,
	},
}

func cloneLocalSTTModelSpec(spec LocalSTTModelSpec) LocalSTTModelSpec {
	if spec.Languages != nil {
		langs := make([]string, len(spec.Languages))
		copy(langs, spec.Languages)
		spec.Languages = langs
	}
	return spec
}

// CuratedLocalSTTModels returns defensive copies of all verified local STT model specs.
func CuratedLocalSTTModels() []LocalSTTModelSpec {
	out := make([]LocalSTTModelSpec, len(curatedLocalSTTModels))
	for i, spec := range curatedLocalSTTModels {
		out[i] = cloneLocalSTTModelSpec(spec)
	}
	return out
}

// LookupLocalSTTModel resolves a curated local STT model by ID or ServedModelName (case-insensitive).
func LookupLocalSTTModel(id string) (LocalSTTModelSpec, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range curatedLocalSTTModels {
		if strings.ToLower(spec.ID) == norm || strings.ToLower(spec.ServedModelName) == norm {
			return cloneLocalSTTModelSpec(spec), true
		}
	}
	return LocalSTTModelSpec{}, false
}

// CuratedLocalSTTRuntimes returns a defensive copy of all pinned sherpa-onnx runtime specs.
func CuratedLocalSTTRuntimes() []LocalSTTRuntimeSpec {
	out := make([]LocalSTTRuntimeSpec, len(curatedLocalSTTRuntimes))
	copy(out, curatedLocalSTTRuntimes)
	return out
}

// LookupLocalSTTRuntime returns the pinned sherpa-onnx runtime archive spec for (goos, goarch).
func LookupLocalSTTRuntime(goos, goarch string) (LocalSTTRuntimeSpec, bool) {
	osNorm := strings.ToLower(strings.TrimSpace(goos))
	archNorm := strings.ToLower(strings.TrimSpace(goarch))
	for _, spec := range curatedLocalSTTRuntimes {
		if spec.GOOS == osNorm && spec.GOARCH == archNorm {
			return spec, true
		}
	}
	return LocalSTTRuntimeSpec{}, false
}

// ValidateLocalSTTDownloadURL enforces HTTPS, no userinfo, default/443 port, and the strict
// GitHub release asset host allowlist.
func ValidateLocalSTTDownloadURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("local_stt: empty download URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("local_stt: invalid download URL: %w", err)
	}
	if u.Scheme != "https" {
		return errors.New("local_stt: download URL must use https")
	}
	if u.User != nil {
		return errors.New("local_stt: download URL must not contain userinfo")
	}
	if port := u.Port(); port != "" && port != "443" {
		return errors.New("local_stt: download URL must use default HTTPS port 443")
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if _, ok := allowedLocalSTTHosts[host]; !ok {
		return fmt.Errorf("local_stt: disallowed download host %q", host)
	}
	return nil
}

// ValidateLocalSTTSHA256 verifies that raw is an exact 64-character lowercase hexadecimal SHA-256 digest.
func ValidateLocalSTTSHA256(raw string) bool {
	if len(raw) != 64 {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		isDigit := c >= '0' && c <= '9'
		isLowerHex := c >= 'a' && c <= 'f'
		if !isDigit && !isLowerHex {
			return false
		}
	}
	return true
}

func isSafeLocalSTTModelID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	if strings.Contains(id, "..") || strings.HasSuffix(id, ".") {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isLower && !isDigit {
				return false
			}
			continue
		}
		if !isLower && !isDigit && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

func isWindowsReservedBaseName(seg string) bool {
	base := seg
	if dot := strings.IndexByte(seg, '.'); dot >= 0 {
		base = seg[:dot]
	}
	base = strings.ToUpper(strings.TrimRight(base, " ."))
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func isSafeLocalSTTRelFile(rel string) bool {
	if rel == "" || strings.ContainsRune(rel, 0) || strings.ContainsRune(rel, '\\') || strings.ContainsRune(rel, ':') {
		return false
	}
	if strings.HasPrefix(rel, "/") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." ||
			strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") ||
			isWindowsReservedBaseName(seg) {
			return false
		}
	}
	clean := path.Clean(rel)
	return clean == rel && !strings.HasPrefix(clean, "..") && !path.IsAbs(clean)
}

// ValidateLocalSTTModelSpec checks all integrity, licensing, size, path, and URL constraints on a model spec.
func ValidateLocalSTTModelSpec(spec LocalSTTModelSpec) error {
	if !isSafeLocalSTTModelID(spec.ID) {
		return fmt.Errorf("local_stt: unsafe model ID %q", spec.ID)
	}
	if strings.TrimSpace(spec.DisplayName) == "" || strings.TrimSpace(spec.ServedModelName) == "" {
		return errors.New("local_stt: model ID, display name, and served model name are required")
	}
	if spec.ArchiveFormat != "tar.bz2" {
		return fmt.Errorf("local_stt: unsupported model archive format %q", spec.ArchiveFormat)
	}
	if spec.SizeBytes <= 0 {
		return errors.New("local_stt: model size_bytes must be positive")
	}
	if err := ValidateLocalSTTDownloadURL(spec.DownloadURL); err != nil {
		return err
	}
	if !ValidateLocalSTTSHA256(spec.SHA256) {
		return errors.New("local_stt: model sha256 must be 64 lowercase hex characters")
	}
	if !isSafeLocalSTTRelFile(spec.ModelRelFile) || !isSafeLocalSTTRelFile(spec.TokensRelFile) {
		return errors.New("local_stt: model relative file paths must be safe relative paths")
	}
	if strings.TrimSpace(spec.License) == "" {
		return errors.New("local_stt: model license string is required")
	}
	if len(spec.Languages) == 0 {
		return errors.New("local_stt: model languages list must not be empty")
	}
	return nil
}

// ValidateLocalSTTRuntimeSpec checks all integrity, licensing, size, binary, and URL constraints on a runtime spec.
func ValidateLocalSTTRuntimeSpec(spec LocalSTTRuntimeSpec) error {
	if strings.TrimSpace(spec.GOOS) == "" || strings.TrimSpace(spec.GOARCH) == "" || strings.TrimSpace(spec.Tag) == "" {
		return errors.New("local_stt: runtime goos, goarch, and tag are required")
	}
	if spec.ArchiveFormat != "tar.bz2" {
		return fmt.Errorf("local_stt: unsupported runtime archive format %q", spec.ArchiveFormat)
	}
	if spec.SizeBytes <= 0 {
		return errors.New("local_stt: runtime size_bytes must be positive")
	}
	if err := ValidateLocalSTTDownloadURL(spec.DownloadURL); err != nil {
		return err
	}
	if !ValidateLocalSTTSHA256(spec.SHA256) {
		return errors.New("local_stt: runtime sha256 must be 64 lowercase hex characters")
	}
	if !isSafeLocalSTTRelFile(spec.BinaryName) || strings.ContainsRune(spec.BinaryName, '/') {
		return errors.New("local_stt: runtime binary_name must be a single safe filename")
	}
	if strings.TrimSpace(spec.License) == "" {
		return errors.New("local_stt: runtime license string is required")
	}
	return nil
}
