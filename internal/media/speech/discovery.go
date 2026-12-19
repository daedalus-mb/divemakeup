package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
)

// ErrOllamaRemoteBlocked indicates that a local Ollama model is actually a cloud-forwarded proxy
// (remote_host / remote_model) while AllowOllamaRemote is false (elreco/opensky privacy guard).
var ErrOllamaRemoteBlocked = errors.New("speech: ollama cloud-forwarded remote model blocked by local-only policy")

// DiscoveredModel describes one model reported by /models or Ollama /api/tags + /api/show.
type DiscoveredModel struct {
	ID             string `json:"id"`
	VisionCapable  bool   `json:"vision_capable"`
	ReasoningModel bool   `json:"reasoning_model"`
	IsOllamaRemote bool   `json:"is_ollama_remote"`
}

// DiscoverOptions controls dynamic model listing and vision/remote filtering.
type DiscoverOptions struct {
	BaseURL               string
	AllowLANPlaintextHTTP bool
	APIKeyBytes           []byte
	AllowOllamaRemote     bool
	VisionOnly            bool
	Timeout               time.Duration
}

// FetchModels fetches available models from an OpenAI-compatible /models endpoint or Ollama loopback server.
// For loopback Ollama hosts, it additionally queries /api/show per model (bounded to 24 models) to verify
// capabilities.vision and detect silent cloud forwarding (remote_host / remote_model).
func FetchModels(ctx context.Context, opts DiscoverOptions) ([]DiscoveredModel, error) {
	norm, err := config.VerifyCustomHTTPEndpointWithPolicy(opts.BaseURL, opts.AllowLANPlaintextHTTP)
	if err != nil {
		return nil, err
	}
	client := newHardenedHTTPClient(opts.Timeout)
	defer client.CloseIdleConnections()

	// Try Ollama native /api/tags on loopback first for accurate vision & remote_host metadata.
	if config.IsLoopbackEndpoint(norm) {
		ollamaRoot := strings.TrimSuffix(strings.TrimRight(norm, "/"), "/v1")
		if models, ok, oerr := fetchOllamaModels(ctx, client, ollamaRoot, opts.AllowOllamaRemote, opts.VisionOnly); ok {
			return models, oerr
		}
	}

	// Standard OpenAI-compatible GET /models.
	endpoint := strings.TrimRight(norm, "/")
	if !strings.HasSuffix(endpoint, "/models") {
		endpoint += "/models"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(opts.APIKeyBytes)) > 0 {
		req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(opts.APIKeyBytes)))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("discovery: /models returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, errors.New("discovery: invalid /models JSON")
	}
	out := make([]DiscoveredModel, 0, len(payload.Data))
	seen := make(map[string]struct{}, len(payload.Data))
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		dm := DiscoveredModel{
			ID:             id,
			VisionCapable:  heuristicVisionCapable(id),
			ReasoningModel: heuristicReasoningModel(id),
		}
		if opts.VisionOnly && !dm.VisionCapable {
			continue
		}
		out = append(out, dm)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func fetchOllamaModels(ctx context.Context, client *http.Client, root string, allowRemote, visionOnly bool) ([]DiscoveredModel, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(root, "/")+"/api/tags", nil)
	if err != nil {
		return nil, false, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, true, err
	}
	var tags struct {
		Models []struct {
			Name        string `json:"name"`
			RemoteHost  string `json:"remote_host"`
			RemoteModel string `json:"remote_model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &tags); err != nil {
		return nil, false, nil
	}
	const maxInspect = 24
	out := make([]DiscoveredModel, 0, len(tags.Models))
	for i, m := range tags.Models {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			continue
		}
		isRemote := strings.TrimSpace(m.RemoteHost) != "" || strings.TrimSpace(m.RemoteModel) != ""
		vision := heuristicVisionCapable(name)
		if i < maxInspect {
			showVision, showRemote := inspectOllamaShow(ctx, client, root, name)
			if showRemote {
				isRemote = true
			}
			if showVision {
				vision = true
			}
		}
		if isRemote && !allowRemote {
			continue
		}
		if visionOnly && !vision {
			continue
		}
		out = append(out, DiscoveredModel{
			ID:             name,
			VisionCapable:  vision,
			ReasoningModel: heuristicReasoningModel(name),
			IsOllamaRemote: isRemote,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, true, nil
}

func inspectOllamaShow(ctx context.Context, client *http.Client, root, modelName string) (vision, remote bool) {
	body, _ := json.Marshal(map[string]string{"name": modelName})
	sctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(sctx, http.MethodPost, strings.TrimRight(root, "/")+"/api/show", bytes.NewReader(body))
	if err != nil {
		return false, false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return false, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return false, false
	}
	var show struct {
		Capabilities []string `json:"capabilities"`
		RemoteHost   string   `json:"remote_host"`
		RemoteModel  string   `json:"remote_model"`
	}
	if err := json.Unmarshal(raw, &show); err != nil {
		return false, false
	}
	if strings.TrimSpace(show.RemoteHost) != "" || strings.TrimSpace(show.RemoteModel) != "" {
		remote = true
	}
	for _, capName := range show.Capabilities {
		if strings.EqualFold(strings.TrimSpace(capName), "vision") {
			vision = true
		}
	}
	return vision, remote
}

// ValidateOllamaModelLocal verifies a specific Ollama model is not a hidden cloud proxy
// when AllowOllamaRemote is false.
func ValidateOllamaModelLocal(ctx context.Context, baseURL, modelName string, allowRemote bool) error {
	if allowRemote || !config.IsLoopbackEndpoint(baseURL) {
		return nil
	}
	client := newHardenedHTTPClient(3 * time.Second)
	defer client.CloseIdleConnections()
	root := strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(baseURL), "/"), "/v1")
	_, remote := inspectOllamaShow(ctx, client, root, strings.TrimSpace(modelName))
	if remote {
		return fmt.Errorf("%w: %s", ErrOllamaRemoteBlocked, strings.TrimSpace(modelName))
	}
	return nil
}

func heuristicVisionCapable(id string) bool {
	l := strings.ToLower(id)
	for _, tok := range []string{"vl", "vision", "omni", "gpt-4o", "gpt-5", "gpt-realtime", "claude-3", "claude-4", "claude-sonnet", "claude-opus", "gemini", "llava", "minicpm", "pixtral", "ui-tars", "gui-actor", "dexter"} {
		if strings.Contains(l, tok) {
			return true
		}
	}
	return false
}

func heuristicReasoningModel(id string) bool {
	l := strings.ToLower(id)
	for _, tok := range []string{"reasoner", "r1", "qwen3", "o1", "o3", "o4", "thinking"} {
		if strings.Contains(l, tok) {
			return true
		}
	}
	return false
}
