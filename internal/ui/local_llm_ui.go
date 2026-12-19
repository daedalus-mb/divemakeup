package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
)

// LocalLLMSnapshot represents the live status of Dive Makeup's embedded managed llama-server
// runtime plus discovered external local engines (Ollama / LM Studio / Lemonade / oMLX).
type LocalLLMSnapshot struct {
	PackageFlavor        string            `json:"package_flavor"` // "thin" or "bundled"
	RuntimeInstalled     bool              `json:"runtime_installed"`
	Running              bool              `json:"running"`
	LoopbackBaseURL      string            `json:"loopback_base_url"`
	LoadedModelID        string            `json:"loaded_model_id"`
	ServedAlias          string            `json:"served_alias"`
	AcceleratorLabel     string            `json:"accelerator_label"`
	DownloadedModels     []string          `json:"downloaded_models"`
	DownloadingID        string            `json:"downloading_id"`
	DownloadPercent      int               `json:"download_percent"`
	DownloadStatus       string            `json:"download_status"`
	OllamaReachable      bool              `json:"ollama_reachable"`
	OllamaModels         []string          `json:"ollama_models"`
	LMStudioReachable    bool              `json:"lmstudio_reachable"`
	LMStudioModels       []string          `json:"lmstudio_models"`
	LemonadeReachable    bool              `json:"lemonade_reachable"`
	LemonadeAuthRequired bool              `json:"lemonade_auth_required"`
	LemonadeBaseURL      string            `json:"lemonade_base_url,omitempty"`
	LemonadeModels       []string          `json:"lemonade_models"`
	OMLXReachable        bool              `json:"omlx_reachable"`
	OMLXAuthRequired     bool              `json:"omlx_auth_required"`
	OMLXBaseURL          string            `json:"omlx_base_url,omitempty"`
	OMLXModels           []string          `json:"omlx_models"`
	ErrorText            string            `json:"error_text"`
	LauncherConnected    bool              `json:"launcher_connected"`
	ModelPaths           map[string]string `json:"model_paths,omitempty"`
}

// PreserveExternalProbes copies external local-engine discovery fields from prev into dst.
func PreserveExternalProbes(dst *LocalLLMSnapshot, prev LocalLLMSnapshot) {
	if dst == nil {
		return
	}
	dst.OllamaReachable = prev.OllamaReachable
	dst.OllamaModels = prev.OllamaModels
	dst.LMStudioReachable = prev.LMStudioReachable
	dst.LMStudioModels = prev.LMStudioModels
	dst.LemonadeReachable = prev.LemonadeReachable
	dst.LemonadeAuthRequired = prev.LemonadeAuthRequired
	dst.LemonadeBaseURL = prev.LemonadeBaseURL
	dst.LemonadeModels = prev.LemonadeModels
	dst.OMLXReachable = prev.OMLXReachable
	dst.OMLXAuthRequired = prev.OMLXAuthRequired
	dst.OMLXBaseURL = prev.OMLXBaseURL
	dst.OMLXModels = prev.OMLXModels
}

// ExternalLocalProbeResult aggregates concurrent loopback discovery across Ollama, LM Studio,
// AMD Lemonade Server (:13305 /v1 or /api/v1), and Apple Silicon oMLX (:8000 /v1).
type ExternalLocalProbeResult struct {
	OllamaReachable      bool
	OllamaModels         []string
	LMStudioReachable    bool
	LMStudioModels       []string
	LemonadeReachable    bool
	LemonadeAuthRequired bool
	LemonadeBaseURL      string
	LemonadeModels       []string
	OMLXReachable        bool
	OMLXAuthRequired     bool
	OMLXBaseURL          string
	OMLXModels           []string
}

// ApplyExternalProbes writes a fresh external discovery result into dst.
func ApplyExternalProbes(dst *LocalLLMSnapshot, res ExternalLocalProbeResult) {
	if dst == nil {
		return
	}
	dst.OllamaReachable = res.OllamaReachable
	dst.OllamaModels = res.OllamaModels
	dst.LMStudioReachable = res.LMStudioReachable
	dst.LMStudioModels = res.LMStudioModels
	dst.LemonadeReachable = res.LemonadeReachable
	dst.LemonadeAuthRequired = res.LemonadeAuthRequired
	if strings.TrimSpace(res.LemonadeBaseURL) != "" {
		dst.LemonadeBaseURL = strings.TrimSpace(res.LemonadeBaseURL)
	}
	dst.LemonadeModels = res.LemonadeModels
	dst.OMLXReachable = res.OMLXReachable
	dst.OMLXAuthRequired = res.OMLXAuthRequired
	if strings.TrimSpace(res.OMLXBaseURL) != "" {
		dst.OMLXBaseURL = strings.TrimSpace(res.OMLXBaseURL)
	}
	dst.OMLXModels = res.OMLXModels
}

// LocalLLMUISection holds reactive signals and callbacks for the Control Center -> Local Engine view.
type LocalLLMUISection struct {
	Enabled          *ui.Signal[bool]
	RuntimeMode      *ui.Signal[string]
	ActiveModelID    *ui.Signal[string]
	OllamaModel      *ui.Signal[string]
	LMStudioModel    *ui.Signal[string]
	LemonadeModel    *ui.Signal[string]
	LemonadeBaseURL  *ui.Signal[string]
	OMLXModel        *ui.Signal[string]
	OMLXBaseURL      *ui.Signal[string]
	SavedOMLXBaseURL string // Last persisted oMLX loopback URL; unsaved edits never receive the stored token during probe (Codex P1-2).
	CustomGGUFPath   *ui.Signal[string]
	CustomMMProjPath *ui.Signal[string]
	ShowAdvanced     *ui.Signal[bool]
	Accelerator      *ui.Signal[string]
	MirrorEnabled    *ui.Signal[bool]
	Port             int
	ContextSize      int

	Status        *ui.Signal[*LocalLLMSnapshot]
	Busy          *ui.Signal[bool]
	StatusMessage *ui.Signal[string]
	StatusError   *ui.Signal[bool]

	OnRefreshStatus  func(ctx context.Context) (LocalLLMSnapshot, error)
	OnDownloadModel  func(ctx context.Context, modelID string, useMirror bool) (LocalLLMSnapshot, error)
	OnCancelDownload func(ctx context.Context) (LocalLLMSnapshot, error)
	OnStartEngine    func(ctx context.Context, modelID string, customGGUF, customMMProj string, accel config.LocalAccelerator, port, contextSize int) (LocalLLMSnapshot, error)
	OnStopEngine     func(ctx context.Context) (LocalLLMSnapshot, error)
	OnReadLocalToken func(slot config.SecretKey) ([]byte, error)

	// snapGen enforces strictly monotonic last-writer-wins snapshot ordering across concurrent probes
	// (openControlCenter vs manual Refresh vs live download poller; ZCode P1-2).
	snapGen    atomic.Uint64
	pollMu     sync.Mutex
	pollCancel context.CancelFunc
}

// NewLocalLLMUISection initializes reactive signals from cfg.
func NewLocalLLMUISection(cfg config.Config) *LocalLLMUISection {
	initSnap := &LocalLLMSnapshot{
		PackageFlavor:   "thin",
		LoopbackBaseURL: cfg.LocalLLM.LoopbackBaseURL(),
		LemonadeBaseURL: cfg.LocalLLM.EffectiveLemonadeBaseURL(),
		OMLXBaseURL:     cfg.LocalLLM.EffectiveOMLXBaseURL(),
	}
	hasCustomPaths := strings.TrimSpace(cfg.LocalLLM.CustomGGUFPath) != "" || strings.TrimSpace(cfg.LocalLLM.CustomMMProjPath) != ""
	initMode := cfg.LocalLLM.EffectiveRuntimeMode()
	if buildflags.IsMAS() && initMode == config.LocalRuntimeEmbedded {
		initMode = config.LocalRuntimeOllama
	}
	return &LocalLLMUISection{
		Enabled:          ui.NewSignal(cfg.LocalLLM.Enabled),
		RuntimeMode:      ui.NewSignal(string(initMode)),
		ActiveModelID:    ui.NewSignal(cfg.LocalLLM.EffectiveModelID()),
		OllamaModel:      ui.NewSignal(strings.TrimSpace(cfg.LocalLLM.OllamaModel)),
		LMStudioModel:    ui.NewSignal(strings.TrimSpace(cfg.LocalLLM.LMStudioModel)),
		LemonadeModel:    ui.NewSignal(strings.TrimSpace(cfg.LocalLLM.LemonadeModel)),
		LemonadeBaseURL:  ui.NewSignal(cfg.LocalLLM.EffectiveLemonadeBaseURL()),
		OMLXModel:        ui.NewSignal(strings.TrimSpace(cfg.LocalLLM.OMLXModel)),
		OMLXBaseURL:      ui.NewSignal(cfg.LocalLLM.EffectiveOMLXBaseURL()),
		SavedOMLXBaseURL: cfg.LocalLLM.EffectiveOMLXBaseURL(),
		CustomGGUFPath:   ui.NewSignal(strings.TrimSpace(cfg.LocalLLM.CustomGGUFPath)),
		CustomMMProjPath: ui.NewSignal(strings.TrimSpace(cfg.LocalLLM.CustomMMProjPath)),
		ShowAdvanced:     ui.NewSignal(hasCustomPaths),
		Accelerator:      ui.NewSignal(string(cfg.LocalLLM.EffectiveAccelerator())),
		MirrorEnabled:    ui.NewSignal(cfg.LocalLLM.MirrorEnabled),
		Port:             cfg.LocalLLM.EffectivePort(),
		ContextSize:      cfg.LocalLLM.EffectiveContextSize(),
		Status:           ui.NewSignal(initSnap),
		Busy:             ui.NewSignal(false),
		StatusMessage:    ui.NewSignal(""),
		StatusError:      ui.NewSignal(false),
	}
}

// SyncFromConfig updates local LLM UI signals symmetrically from cfg.
func (sec *LocalLLMUISection) SyncFromConfig(cfg config.Config) {
	if sec == nil {
		return
	}
	// Advance snapGen so any in-flight probe started before this config sync cannot overwrite LemonadeBaseURL or Snapshot (Pi B P2-4).
	sec.snapGen.Add(1)
	sec.Enabled.Set(cfg.LocalLLM.Enabled)
	syncMode := cfg.LocalLLM.EffectiveRuntimeMode()
	if buildflags.IsMAS() && syncMode == config.LocalRuntimeEmbedded {
		syncMode = config.LocalRuntimeOllama
	}
	sec.RuntimeMode.Set(string(syncMode))
	sec.ActiveModelID.Set(cfg.LocalLLM.EffectiveModelID())
	if sec.OllamaModel != nil {
		sec.OllamaModel.Set(strings.TrimSpace(cfg.LocalLLM.OllamaModel))
	}
	if sec.LMStudioModel != nil {
		sec.LMStudioModel.Set(strings.TrimSpace(cfg.LocalLLM.LMStudioModel))
	}
	if sec.LemonadeModel != nil {
		sec.LemonadeModel.Set(strings.TrimSpace(cfg.LocalLLM.LemonadeModel))
	}
	if sec.LemonadeBaseURL != nil {
		sec.LemonadeBaseURL.Set(cfg.LocalLLM.EffectiveLemonadeBaseURL())
	}
	if sec.OMLXModel != nil {
		sec.OMLXModel.Set(strings.TrimSpace(cfg.LocalLLM.OMLXModel))
	}
	if sec.OMLXBaseURL != nil {
		sec.OMLXBaseURL.Set(cfg.LocalLLM.EffectiveOMLXBaseURL())
	}
	sec.SavedOMLXBaseURL = cfg.LocalLLM.EffectiveOMLXBaseURL()
	sec.CustomGGUFPath.Set(strings.TrimSpace(cfg.LocalLLM.CustomGGUFPath))
	sec.CustomMMProjPath.Set(strings.TrimSpace(cfg.LocalLLM.CustomMMProjPath))
	if sec.ShowAdvanced != nil {
		sec.ShowAdvanced.Set(strings.TrimSpace(cfg.LocalLLM.CustomGGUFPath) != "" || strings.TrimSpace(cfg.LocalLLM.CustomMMProjPath) != "")
	}
	sec.Accelerator.Set(string(cfg.LocalLLM.EffectiveAccelerator()))
	sec.MirrorEnabled.Set(cfg.LocalLLM.MirrorEnabled)
	sec.Port = cfg.LocalLLM.EffectivePort()
	sec.ContextSize = cfg.LocalLLM.EffectiveContextSize()
}

// ApplyToConfig writes local LLM UI signals into cfg cleanly.
func (sec *LocalLLMUISection) ApplyToConfig(cfg *config.Config) {
	if sec == nil || cfg == nil {
		return
	}
	cfg.LocalLLM.Enabled = sec.Enabled.Get()
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeMode(strings.TrimSpace(sec.RuntimeMode.Get()))
	cfg.LocalLLM.ActiveModelID = strings.TrimSpace(sec.ActiveModelID.Get())
	if sec.OllamaModel != nil {
		cfg.LocalLLM.OllamaModel = strings.TrimSpace(sec.OllamaModel.Get())
	}
	if sec.LMStudioModel != nil {
		cfg.LocalLLM.LMStudioModel = strings.TrimSpace(sec.LMStudioModel.Get())
	}
	if sec.LemonadeModel != nil {
		cfg.LocalLLM.LemonadeModel = strings.TrimSpace(sec.LemonadeModel.Get())
	}
	if sec.LemonadeBaseURL != nil {
		cfg.LocalLLM.LemonadeBaseURL = strings.TrimSpace(sec.LemonadeBaseURL.Get())
	}
	if sec.OMLXModel != nil {
		cfg.LocalLLM.OMLXModel = strings.TrimSpace(sec.OMLXModel.Get())
	}
	if sec.OMLXBaseURL != nil {
		rawOMLX := strings.TrimSpace(sec.OMLXBaseURL.Get())
		if norm, ok := config.NormalizeOMLXLoopbackURL(rawOMLX); ok {
			cfg.LocalLLM.OMLXBaseURL = norm
		} else {
			// Preserve invalid user input verbatim so cfg.Validate() surfaces a clear validation error.
			cfg.LocalLLM.OMLXBaseURL = rawOMLX
		}
	}
	cfg.LocalLLM.CustomGGUFPath = strings.TrimSpace(sec.CustomGGUFPath.Get())
	cfg.LocalLLM.CustomMMProjPath = strings.TrimSpace(sec.CustomMMProjPath.Get())
	cfg.LocalLLM.Accelerator = config.LocalAccelerator(strings.TrimSpace(sec.Accelerator.Get()))
	cfg.LocalLLM.MirrorEnabled = sec.MirrorEnabled.Get()
	if sec.Port >= 1024 && sec.Port <= 65535 {
		cfg.LocalLLM.Port = sec.Port
	}
	if sec.ContextSize >= 1024 && sec.ContextSize <= 131072 {
		cfg.LocalLLM.ContextSize = sec.ContextSize
	}
}

// EffectiveMode returns the normalized active local runtime mode.
func (sec *LocalLLMUISection) EffectiveMode() config.LocalRuntimeMode {
	if sec == nil || sec.RuntimeMode == nil {
		return config.LocalRuntimeEmbedded
	}
	switch config.LocalRuntimeMode(strings.TrimSpace(sec.RuntimeMode.Get())) {
	case config.LocalRuntimeOllama:
		return config.LocalRuntimeOllama
	case config.LocalRuntimeLMStudio:
		return config.LocalRuntimeLMStudio
	case config.LocalRuntimeLemonade:
		return config.LocalRuntimeLemonade
	case config.LocalRuntimeOMLX:
		return config.LocalRuntimeOMLX
	default:
		return config.LocalRuntimeEmbedded
	}
}

// ResolvedEndpointAndModel resolves the loopback BaseURL, effective model ID, and live reachability
// for the requested local runtime mode without mutating any signals (safe during render and clicks).
func (sec *LocalLLMUISection) ResolvedEndpointAndModel(mode config.LocalRuntimeMode) (baseURL, model string, online bool) {
	if sec == nil {
		switch mode {
		case config.LocalRuntimeOllama:
			return "http://127.0.0.1:11434/v1", config.DefaultOllamaVisionModel, false
		case config.LocalRuntimeLMStudio:
			return "http://127.0.0.1:1234/v1", config.DefaultOllamaVisionModel, false
		case config.LocalRuntimeLemonade:
			return config.DefaultLemonadeBaseURL, config.DefaultOllamaVisionModel, false
		case config.LocalRuntimeOMLX:
			return config.DefaultOMLXBaseURL, config.DefaultOllamaVisionModel, false
		default:
			return "http://127.0.0.1:18492/v1", config.DefaultOllamaVisionModel, false
		}
	}
	snap := sec.Snapshot()
	switch mode {
	case config.LocalRuntimeOllama:
		baseURL = "http://127.0.0.1:11434/v1"
		online = snap.OllamaReachable
		if sec.OllamaModel != nil {
			model = strings.TrimSpace(sec.OllamaModel.Get())
		}
		if model == "" && len(snap.OllamaModels) > 0 {
			model = strings.TrimSpace(snap.OllamaModels[0])
		}
		return baseURL, model, online
	case config.LocalRuntimeLMStudio:
		baseURL = "http://127.0.0.1:1234/v1"
		online = snap.LMStudioReachable
		if sec.LMStudioModel != nil {
			model = strings.TrimSpace(sec.LMStudioModel.Get())
		}
		if model == "" && len(snap.LMStudioModels) > 0 {
			model = strings.TrimSpace(snap.LMStudioModels[0])
		}
		return baseURL, model, online
	case config.LocalRuntimeLemonade:
		// Prefer the synced/configured signal URL first (which latest probes also refresh), falling back to snapshot & default (Pi B P2-4).
		baseURL = config.DefaultLemonadeBaseURL
		if sec.LemonadeBaseURL != nil && strings.TrimSpace(sec.LemonadeBaseURL.Get()) != "" {
			baseURL = strings.TrimRight(strings.TrimSpace(sec.LemonadeBaseURL.Get()), "/")
		} else if strings.TrimSpace(snap.LemonadeBaseURL) != "" {
			baseURL = strings.TrimRight(strings.TrimSpace(snap.LemonadeBaseURL), "/")
		}
		online = snap.LemonadeReachable
		if sec.LemonadeModel != nil {
			model = strings.TrimSpace(sec.LemonadeModel.Get())
		}
		if model == "" && len(snap.LemonadeModels) > 0 {
			model = strings.TrimSpace(snap.LemonadeModels[0])
		}
		return baseURL, model, online
	case config.LocalRuntimeOMLX:
		baseURL = config.DefaultOMLXBaseURL
		if sec.OMLXBaseURL != nil && strings.TrimSpace(sec.OMLXBaseURL.Get()) != "" {
			if norm, ok := config.NormalizeOMLXLoopbackURL(sec.OMLXBaseURL.Get()); ok {
				baseURL = norm
			}
		} else if strings.TrimSpace(snap.OMLXBaseURL) != "" {
			if norm, ok := config.NormalizeOMLXLoopbackURL(snap.OMLXBaseURL); ok {
				baseURL = norm
			}
		}
		online = snap.OMLXReachable
		if sec.OMLXModel != nil {
			model = strings.TrimSpace(sec.OMLXModel.Get())
		}
		if model == "" && len(snap.OMLXModels) > 0 {
			model = strings.TrimSpace(snap.OMLXModels[0])
		}
		return baseURL, model, online
	default:
		port := sec.Port
		if port < 1024 || port > 65535 {
			port = config.DefaultEmbeddedLocalPort
		}
		baseURL = "http://127.0.0.1:" + itoaPort(port) + "/v1"
		if snap.Running && strings.TrimSpace(snap.LoopbackBaseURL) != "" {
			baseURL = strings.TrimRight(strings.TrimSpace(snap.LoopbackBaseURL), "/")
		}
		online = snap.Running
		if snap.Running && strings.TrimSpace(snap.ServedAlias) != "" {
			model = strings.TrimSpace(snap.ServedAlias)
		} else if spec, ok := config.LookupLocalModel(strings.TrimSpace(sec.ActiveModelID.Get())); ok {
			model = spec.ServedModelName
		} else {
			model = config.DefaultOllamaVisionModel
		}
		return baseURL, model, online
	}
}

func itoaPort(p int) string {
	if p <= 0 {
		return "18492"
	}
	var buf [12]byte
	i := len(buf)
	for p > 0 {
		i--
		buf[i] = byte('0' + p%10)
		p /= 10
	}
	return string(buf[i:])
}

// normalizeClosedLocalErrorCode extracts a safe closed local_llm_err:* code from raw so that
// StatusMessage NEVER stores presigned URLs, paths, stderr, OR already-translated text (fixing
// Pi P1-1 / ZCode P1-1 double-localization!). Render layers call localizeLocalLLMError ONCE.
func normalizeClosedLocalErrorCode(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "local_llm_err:canceled") || strings.Contains(low, "context canceled"):
		return "local_llm_err:canceled"
	case strings.Contains(low, "local_llm_err:disallowed_host") || strings.Contains(low, "disallowed download host"):
		return "local_llm_err:disallowed_host"
	case strings.Contains(low, "local_llm_err:too_many_redirects"):
		return "local_llm_err:too_many_redirects"
	case strings.Contains(low, "local_llm_err:sha256_required"):
		return "local_llm_err:sha256_required"
	case strings.Contains(low, "local_llm_err:sha256_mismatch") || strings.Contains(low, "sha-256 mismatch"):
		return "local_llm_err:sha256_mismatch"
	case strings.Contains(low, "local_llm_err:http_status:"):
		return "local_llm_err:http_status"
	case strings.Contains(low, "local_llm_err:network_timeout") || strings.Contains(low, "deadline exceeded"):
		return "local_llm_err:network_timeout"
	case strings.Contains(low, "local_llm_err:network_unreachable"):
		return "local_llm_err:network_unreachable"
	case strings.Contains(low, "local_llm_err:symlink_blocked"):
		return "local_llm_err:symlink_blocked"
	case strings.Contains(low, "local_llm_err:disk_io"):
		return "local_llm_err:disk_io"
	case strings.Contains(low, "local_llm_err:unsupported_platform"):
		return "local_llm_err:unsupported_platform"
	case strings.Contains(low, "local_llm_err:runtime_missing"):
		return "local_llm_err:runtime_missing"
	case strings.Contains(low, "local_llm_err:model_missing") || strings.Contains(low, "local_llm_err:unknown_model"):
		return "local_llm_err:model_missing"
	case strings.Contains(low, "local_llm_err:invalid_gguf_path"):
		return "local_llm_err:invalid_gguf_path"
	case strings.Contains(low, "local_llm_err:port_unavailable"):
		return "local_llm_err:port_unavailable"
	case strings.Contains(low, "local_llm_err:invalid_accelerator") ||
		strings.Contains(low, "local_llm_err:process_start_failed") ||
		strings.Contains(low, "local_llm_err:process_exited") ||
		strings.Contains(low, "local_llm_err:health_timeout") ||
		strings.Contains(low, "local_llm_err:token_persist_failed"):
		return "local_llm_err:process_start_failed"
	case strings.Contains(low, "local_llm_err:download_in_progress"):
		return "local_llm_err:download_in_progress"
	case strings.Contains(low, "local_llm_err:manager_closed"):
		return "local_llm_err:manager_closed"
	case strings.Contains(low, "local_llm_err:store_external_binary_disabled"):
		return "local_llm_err:store_external_binary_disabled"
	default:
		return "local_llm_err:internal"
	}
}

// localizeLocalLLMError translates closed local_llm_err:* codes (or any unexpected error) into a
// crisp single-line localized message. Strictly refuses to echo raw URLs, query parameters, paths,
// or child stderr into the UI (Codex P1-6). Call ONLY ONCE at render time!
func localizeLocalLLMError(lang Language, raw string) string {
	switch normalizeClosedLocalErrorCode(raw) {
	case "", "local_llm_err:canceled":
		return ""
	case "local_llm_err:disallowed_host":
		return v050Label(lang, "local_err_disallowed_host")
	case "local_llm_err:too_many_redirects":
		return v050Label(lang, "local_err_redirects")
	case "local_llm_err:sha256_required", "local_llm_err:sha256_mismatch":
		return v050Label(lang, "local_err_sha256")
	case "local_llm_err:http_status":
		return v050Label(lang, "local_err_http")
	case "local_llm_err:network_timeout":
		return v050Label(lang, "local_err_timeout")
	case "local_llm_err:network_unreachable":
		return v050Label(lang, "local_err_network")
	case "local_llm_err:symlink_blocked":
		return v050Label(lang, "local_err_symlink")
	case "local_llm_err:disk_io":
		return v050Label(lang, "local_err_disk")
	case "local_llm_err:unsupported_platform":
		return v050Label(lang, "local_intel_mac_hint")
	case "local_llm_err:runtime_missing":
		return v050Label(lang, "local_err_runtime_missing")
	case "local_llm_err:model_missing":
		return v050Label(lang, "local_err_model_missing")
	case "local_llm_err:invalid_gguf_path":
		return v050Label(lang, "local_err_gguf_path")
	case "local_llm_err:port_unavailable":
		return v050Label(lang, "local_err_port")
	case "local_llm_err:process_start_failed":
		return v050Label(lang, "local_err_start_failed")
	case "local_llm_err:download_in_progress":
		return v050Label(lang, "local_err_download_busy")
	case "local_llm_err:store_external_binary_disabled":
		return storeLabel(lang, "local_err_store_disabled")
	default:
		return v050Label(lang, "local_err_generic")
	}
}

// Snapshot returns the current non-nil LocalLLMSnapshot.
func (sec *LocalLLMUISection) Snapshot() LocalLLMSnapshot {
	if sec == nil || sec.Status == nil {
		return LocalLLMSnapshot{PackageFlavor: "thin"}
	}
	if p := sec.Status.Get(); p != nil {
		return *p
	}
	return LocalLLMSnapshot{PackageFlavor: "thin"}
}

// NextSnapshotGen allocates a monotonic snapshot generation token before launching an async probe.
func (sec *LocalLLMUISection) NextSnapshotGen() uint64 {
	if sec == nil {
		return 0
	}
	return sec.snapGen.Add(1)
}

// SetSnapshot atomically advances snapGen and publishes a copy of snap on the UI thread.
func (sec *LocalLLMUISection) SetSnapshot(snap LocalLLMSnapshot) {
	if sec == nil || sec.Status == nil {
		return
	}
	sec.snapGen.Add(1)
	cp := snap
	sec.Status.Set(&cp)
}

// SetSnapshotIfLatest publishes snap on the UI thread ONLY if gen matches the latest issued probe,
// preventing slower stale probes from overwriting fresher snapshots (ZCode P1-2).
func (sec *LocalLLMUISection) SetSnapshotIfLatest(gen uint64, snap LocalLLMSnapshot) bool {
	if sec == nil || sec.Status == nil {
		return false
	}
	if gen != 0 && sec.snapGen.Load() != gen {
		return false
	}
	cp := snap
	sec.Status.Set(&cp)
	return true
}

// StopPolling cancels any active live-download status polling goroutine cleanly (e.g. on Settings hide/close).
func (sec *LocalLLMUISection) StopPolling() {
	if sec == nil {
		return
	}
	sec.pollMu.Lock()
	cancel := sec.pollCancel
	sec.pollCancel = nil
	sec.pollMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// StartDownloadPolling polls OnRefreshStatus every 500ms while a download is active so the UI
// displays live 0%..100% progress and exits automatically once the download finishes or cancels.
func (sec *LocalLLMUISection) StartDownloadPolling(post func(func())) {
	if sec == nil || sec.OnRefreshStatus == nil || post == nil {
		return
	}
	sec.StopPolling()
	pollCtx, cancel := context.WithCancel(context.Background())
	sec.pollMu.Lock()
	sec.pollCancel = cancel
	sec.pollMu.Unlock()

	go func() {
		defer func() {
			cancel()
			sec.pollMu.Lock()
			if sec.pollCancel != nil {
				sec.pollCancel = nil
			}
			sec.pollMu.Unlock()
		}()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				gen := sec.NextSnapshotGen()
				reqCtx, reqCancel := context.WithTimeout(pollCtx, 3*time.Second)
				next, err := sec.OnRefreshStatus(reqCtx)
				reqCancel()
				if err != nil {
					if pollCtx.Err() != nil {
						return
					}
					continue
				}
				done := next.DownloadingID == ""
				post(func() {
					prev := sec.Snapshot()
					PreserveExternalProbes(&next, prev)
					sec.SetSnapshotIfLatest(gen, next)
					if next.ErrorText != "" {
						sec.StatusError.Set(true)
						sec.StatusMessage.Set(normalizeClosedLocalErrorCode(next.ErrorText))
					} else if done {
						sec.StatusError.Set(false)
						sec.StatusMessage.Set("")
					}
				})
				if done {
					return
				}
			}
		}
	}()
}

// ProbeExternalLocalServers performs fast, pure-Go loopback-only HTTP discovery of local Ollama
// (127.0.0.1:11434) and LM Studio (127.0.0.1:1234) servers with zero os/exec calls.
func ProbeExternalLocalServers(ctx context.Context) (ollamaOK bool, ollamaModels []string, lmOK bool, lmModels []string) {
	res := ProbeExternalLocalServersWithAuth(ctx, nil)
	return res.OllamaReachable, res.OllamaModels, res.LMStudioReachable, res.LMStudioModels
}

// ProbeExternalLocalServersWithAuth concurrently discovers Ollama (:11434), LM Studio (:1234),
// AMD Lemonade Server (:13305 /v1 or /api/v1), and Apple Silicon oMLX (:8000 /v1) strictly over
// loopback with redirects and HTTP proxies disabled.
func ProbeExternalLocalServersWithAuth(ctx context.Context, readToken func(config.SecretKey) ([]byte, error)) ExternalLocalProbeResult {
	return ProbeExternalLocalServersWithOptions(ctx, config.DefaultOMLXBaseURL, config.DefaultOMLXBaseURL, config.DefaultEmbeddedLocalPort, readToken)
}

// ProbeExternalLocalServersWithOptions is like ProbeExternalLocalServersWithAuth but allows passing
// a user-configured strict-loopback oMLX base URL (e.g. http://127.0.0.1:11436/v1; Issue #9).
// Security guardrail (Codex P1-2):
//   - Any oMLX URL whose port conflicts with Ollama, LM Studio, Lemonade, or the embedded server port
//     is skipped without sending any HTTP request.
//   - The stored SecretKeyLocalOMLXAPIKey is ONLY sent when omlxBaseURL has the same normalized
//     origin as savedOMLXBaseURL, preventing an unsaved edited port from receiving a prior port's token.
func ProbeExternalLocalServersWithOptions(
	ctx context.Context,
	omlxBaseURL string,
	savedOMLXBaseURL string,
	embeddedPort int,
	readToken func(config.SecretKey) ([]byte, error),
) ExternalLocalProbeResult {
	c := &http.Client{
		Timeout: 900 * time.Millisecond,
		Transport: &http.Transport{
			Proxy: nil, // Never route loopback discovery through corporate/system HTTP proxies.
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if embeddedPort < 1024 || embeddedPort > 65535 {
		embeddedPort = config.DefaultEmbeddedLocalPort
	}
	omlxOrigin := "http://127.0.0.1:8000"
	omlxNorm := config.DefaultOMLXBaseURL
	trimmedOMLX := strings.TrimSpace(omlxBaseURL)
	if trimmedOMLX != "" {
		if norm, ok := config.NormalizeOMLXLoopbackURL(trimmedOMLX); ok {
			testCfg := config.LocalLLMConfig{Port: embeddedPort, OMLXBaseURL: norm}
			if testCfg.HasEmbeddedPortConflict() {
				// Conflicting managed port (e.g. :11434 Ollama): refuse to probe as oMLX!
				omlxOrigin = ""
				omlxNorm = ""
			} else {
				omlxNorm = norm
				omlxOrigin = strings.TrimSuffix(norm, "/v1")
			}
		} else {
			// Invalid unsaved oMLX URL: skip oMLX probe instead of probing :8000 with wrong expectations.
			omlxOrigin = ""
			omlxNorm = ""
		}
	}
	savedNorm := config.DefaultOMLXBaseURL
	if norm, ok := config.NormalizeOMLXLoopbackURL(savedOMLXBaseURL); ok {
		savedNorm = norm
	}
	allowOMLXToken := omlxNorm != "" && normalizedOriginFromURL(omlxNorm) == normalizedOriginFromURL(savedNorm)
	scopedReadToken := readToken
	if readToken != nil && !allowOMLXToken {
		scopedReadToken = func(sk config.SecretKey) ([]byte, error) {
			if sk == config.SecretKeyLocalOMLXAPIKey {
				return nil, config.ErrSecretNotFound
			}
			return readToken(sk)
		}
	}
	return probeExternalLocalServersWithEndpoints(
		ctx,
		c,
		"http://127.0.0.1:11434",
		"http://127.0.0.1:1234",
		"http://127.0.0.1:13305",
		omlxOrigin,
		scopedReadToken,
	)
}

func probeExternalLocalServersWithEndpoints(
	ctx context.Context,
	c *http.Client,
	ollamaOrigin, lmStudioOrigin, lemonadeOrigin, omlxOrigin string,
	readToken func(config.SecretKey) ([]byte, error),
) ExternalLocalProbeResult {
	var res ExternalLocalProbeResult
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		res.OllamaReachable, res.OllamaModels = probeOllamaLoopbackURL(ctx, c, strings.TrimRight(ollamaOrigin, "/")+"/api/tags")
	}()
	go func() {
		defer wg.Done()
		ok, _, models := probeOpenAIModelsLoopbackURL(ctx, c, strings.TrimRight(lmStudioOrigin, "/")+"/v1/models", nil)
		res.LMStudioReachable, res.LMStudioModels = ok, models
	}()
	go func() {
		defer wg.Done()
		var tok []byte
		if readToken != nil {
			if raw, err := readToken(config.SecretKeyLocalLemonadeAPIKey); err == nil {
				tok = raw
			}
		}
		defer config.ZeroBytes(tok)
		base := strings.TrimRight(lemonadeOrigin, "/")
		ok, authReq, models, foundBase := probeLemonadeLoopback(ctx, c, base, tok)
		res.LemonadeReachable = ok
		res.LemonadeAuthRequired = authReq
		res.LemonadeBaseURL = foundBase
		res.LemonadeModels = models
	}()
	go func() {
		defer wg.Done()
		if strings.TrimSpace(omlxOrigin) == "" {
			return
		}
		var tok []byte
		if readToken != nil {
			if raw, err := readToken(config.SecretKeyLocalOMLXAPIKey); err == nil {
				tok = raw
			}
		}
		defer config.ZeroBytes(tok)
		ok, authReq, models := probeOpenAIModelsLoopbackURL(ctx, c, strings.TrimRight(omlxOrigin, "/")+"/v1/models", tok)
		res.OMLXReachable = ok
		res.OMLXAuthRequired = authReq
		res.OMLXBaseURL = strings.TrimRight(omlxOrigin, "/") + "/v1"
		res.OMLXModels = models
	}()
	wg.Wait()
	return res
}

// probeLemonadeLoopback probes /v1/models first and falls back to /api/v1/models on 404,
// returning the verified normalized base URL so inference/STT/TTS propagate the exact working path (Codex P1-6).
func probeLemonadeLoopback(ctx context.Context, c *http.Client, origin string, token []byte) (reachable, authReq bool, models []string, resolvedBase string) {
	v1Base := origin + "/v1"
	apiV1Base := origin + "/api/v1"
	ok, auth, ms, status := probeOpenAIModelsLoopbackDetailed(ctx, c, v1Base+"/models", token)
	if ok || auth {
		return ok, auth, ms, v1Base
	}
	if status == http.StatusNotFound {
		ok2, auth2, ms2, _ := probeOpenAIModelsLoopbackDetailed(ctx, c, apiV1Base+"/models", token)
		if ok2 || auth2 {
			return ok2, auth2, ms2, apiV1Base
		}
	}
	return false, false, nil, ""
}

func probeOllamaLoopbackURL(ctx context.Context, c *http.Client, endpoint string) (bool, []string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return false, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, nil
	}
	var parsed struct {
		Models []struct {
			Name       string `json:"name"`
			RemoteHost string `json:"remote_host"`
		} `json:"models"`
	}
	if json.NewDecoder(resp.Body).Decode(&parsed) != nil {
		return false, nil
	}
	var models []string
	for _, m := range parsed.Models {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			continue
		}
		// Exclude Ollama remote cloud proxy tags (:cloud or explicit remote_host) from local-only
		// discovery so users in Local Privacy mode never accidentally send screenshots to a remote host.
		if strings.TrimSpace(m.RemoteHost) != "" || strings.HasSuffix(strings.ToLower(name), ":cloud") {
			continue
		}
		models = append(models, name)
	}
	return true, models
}

func probeOpenAIModelsLoopbackURL(ctx context.Context, c *http.Client, endpoint string, token []byte) (bool, bool, []string) {
	ok, auth, ms, _ := probeOpenAIModelsLoopbackDetailed(ctx, c, endpoint, token)
	return ok, auth, ms
}

func probeOpenAIModelsLoopbackDetailed(ctx context.Context, c *http.Client, endpoint string, token []byte) (reachable, authRequired bool, models []string, statusCode int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, false, nil, 0
	}
	if tok := strings.TrimSpace(string(token)); tok != "" && !strings.ContainsAny(tok, "\r\n") {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.Do(req)
	if err != nil {
		return false, false, nil, 0
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, true, nil, resp.StatusCode
	}
	if resp.StatusCode != http.StatusOK {
		return false, false, nil, resp.StatusCode
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(resp.Body).Decode(&parsed) != nil {
		return false, false, nil, resp.StatusCode
	}
	for _, m := range parsed.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			models = append(models, id)
		}
	}
	return true, false, models, resp.StatusCode
}
