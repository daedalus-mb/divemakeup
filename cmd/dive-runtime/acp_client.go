//go:build !mas && !msstore

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/ipc"
)

// Clean-room ACP v1 JSON-RPC client over stdio supporting Tier-1 opencode and opt-in Tier-2 CLIs.
type acpIsolationOption struct {
	RequiredTokens []string // All tokens must match within the same help line.
	Args           []string // Isolation arguments appended when this option is verified.
}

type acpAgentSpec struct {
	ID               string
	DisplayName      string
	Tier             int
	DefaultBin       string
	BaseArgs         []string
	HelpArgs         []string
	FallbackHelpArgs []string
	RequiredFlags    []string             // ALL must be verified in help output.
	IsolationOptions []acpIsolationOption // When non-empty, at least ONE option must be verified.
	AuthHint         string
	EnvExtra         func(tempConfigDir string) []string
	ExtraArgs        func(tempConfigDir, helpText string) []string
}

var acpAgentSpecs = map[string]acpAgentSpec{
	"opencode": {
		ID:            "opencode",
		DisplayName:   "OpenCode (ACP --pure)",
		Tier:          1,
		DefaultBin:    "opencode",
		BaseArgs:      []string{"acp", "--pure"},
		HelpArgs:      []string{"acp", "--help"},
		RequiredFlags: []string{"--pure"},
		AuthHint:      "Run 'opencode auth login' in terminal first",
		EnvExtra: func(_ string) []string {
			return []string{`OPENCODE_CONFIG_CONTENT={"permission":{"*":"deny"}}`}
		},
	},
	"agy": {
		ID:               "agy",
		DisplayName:      "Antigravity CLI (ACP --sandbox)",
		Tier:             2,
		DefaultBin:       "agy",
		BaseArgs:         []string{"acp", "--sandbox", "--process-per-session", "--disable-telemetry"},
		HelpArgs:         []string{"acp", "--help"},
		FallbackHelpArgs: []string{"--help"},
		RequiredFlags:    []string{"--sandbox", "--gemini-dir", "--process-per-session", "--disable-telemetry"},
		AuthHint:         "Sign in via Antigravity CLI ('agy') first",
		ExtraArgs: func(tempConfigDir, _ string) []string {
			if tempConfigDir == "" {
				return nil
			}
			return []string{"--gemini-dir", tempConfigDir}
		},
	},
	"kimi": {
		ID:            "kimi",
		DisplayName:   "Kimi CLI (ACP --plan)",
		Tier:          2,
		DefaultBin:    "kimi",
		BaseArgs:      []string{"acp", "--plan"},
		HelpArgs:      []string{"acp", "--help"},
		RequiredFlags: []string{"--plan"},
		AuthHint:      "Sign in via Kimi CLI first",
		EnvExtra: func(tempConfigDir string) []string {
			if tempConfigDir == "" {
				return nil
			}
			return []string{
				"KIMI_SHARE_DIR=" + tempConfigDir,
				"KIMI_CONFIG_DIR=" + tempConfigDir,
			}
		},
		ExtraArgs: func(tempConfigDir, helpText string) []string {
			if tempConfigDir != "" && hasHelpToken(helpText, "--config-dir") {
				return []string{"--config-dir", tempConfigDir}
			}
			return nil
		},
	},
	"cursor": {
		ID:               "cursor",
		DisplayName:      "Cursor Agent (ACP)",
		Tier:             2,
		DefaultBin:       "agent",
		BaseArgs:         []string{"acp"},
		HelpArgs:         []string{"acp", "--help"},
		FallbackHelpArgs: []string{"--help"},
		RequiredFlags:    []string{"acp"},
		IsolationOptions: []acpIsolationOption{
			{RequiredTokens: []string{"--plan"}, Args: []string{"--plan"}},
			{RequiredTokens: []string{"--mode", "plan"}, Args: []string{"--mode", "plan"}},
		},
		AuthHint: "Sign in via 'agent login' first",
	},
	"copilot": {
		ID:            "copilot",
		DisplayName:   "GitHub Copilot CLI (ACP)",
		Tier:          2,
		DefaultBin:    "copilot",
		BaseArgs:      []string{"--acp"},
		HelpArgs:      []string{"--help"},
		RequiredFlags: []string{"--acp"},
		IsolationOptions: []acpIsolationOption{
			{RequiredTokens: []string{"--plan"}, Args: []string{"--plan"}},
			{RequiredTokens: []string{"--deny-tool"}, Args: []string{"--deny-tool", "*"}},
			{RequiredTokens: []string{"--available-tools"}, Args: []string{"--available-tools", ""}},
			{RequiredTokens: []string{"--allowed-tools"}, Args: []string{"--allowed-tools", ""}},
		},
		AuthHint: "Sign in via GitHub Copilot CLI first",
	},
	"gemini": {
		ID:            "gemini",
		DisplayName:   "Gemini CLI (experimental ACP)",
		Tier:          2,
		DefaultBin:    "gemini",
		BaseArgs:      []string{"--experimental-acp"},
		HelpArgs:      []string{"--help"},
		RequiredFlags: []string{"--experimental-acp"},
		IsolationOptions: []acpIsolationOption{
			{RequiredTokens: []string{"--approval-mode", "plan"}, Args: []string{"--approval-mode", "plan"}},
			{RequiredTokens: []string{"--plan"}, Args: []string{"--plan"}},
			{RequiredTokens: []string{"--allowed-tools"}, Args: []string{"--allowed-tools", ""}},
		},
		AuthHint: "Sign in via Gemini CLI first",
	},
	"qoder": {
		ID:            "qoder",
		DisplayName:   "Qoder CLI (ACP)",
		Tier:          2,
		DefaultBin:    "qodercli",
		BaseArgs:      []string{"--acp"},
		HelpArgs:      []string{"--help"},
		RequiredFlags: []string{"--acp"},
		IsolationOptions: []acpIsolationOption{
			{RequiredTokens: []string{"--approval-mode", "plan"}, Args: []string{"--approval-mode", "plan"}},
			{RequiredTokens: []string{"--plan"}, Args: []string{"--plan"}},
			{RequiredTokens: []string{"--allowed-tools"}, Args: []string{"--allowed-tools", ""}},
		},
		AuthHint: "Sign in via Qoder CLI first",
	},
	"codebuddy": {
		ID:            "codebuddy",
		DisplayName:   "CodeBuddy CLI (ACP)",
		Tier:          2,
		DefaultBin:    "codebuddy",
		BaseArgs:      []string{"--acp"},
		HelpArgs:      []string{"--help"},
		RequiredFlags: []string{"--acp"},
		IsolationOptions: []acpIsolationOption{
			{RequiredTokens: []string{"--approval-mode", "plan"}, Args: []string{"--approval-mode", "plan"}},
			{RequiredTokens: []string{"--plan"}, Args: []string{"--plan"}},
			{RequiredTokens: []string{"--allowed-tools"}, Args: []string{"--allowed-tools", ""}},
		},
		AuthHint: "Sign in via CodeBuddy CLI first",
	},
	"qwen-code": {
		ID:            "qwen-code",
		DisplayName:   "Qwen Code CLI (ACP)",
		Tier:          2,
		DefaultBin:    "qwen",
		BaseArgs:      []string{"--acp"},
		HelpArgs:      []string{"--help"},
		RequiredFlags: []string{"--acp"},
		IsolationOptions: []acpIsolationOption{
			{RequiredTokens: []string{"--approval-mode", "plan"}, Args: []string{"--approval-mode", "plan"}},
			{RequiredTokens: []string{"--plan"}, Args: []string{"--plan"}},
			{RequiredTokens: []string{"--allowed-tools"}, Args: []string{"--allowed-tools", ""}},
		},
		AuthHint: "Use official API-key/Bailian login with 'qwen' (never free OAuth)",
	},
}

// ACPClient runs one clean-room ACP v1 JSON-RPC session over stdio.
type ACPClient struct {
	Spec       acpAgentSpec
	BinaryPath string
	Timeout    time.Duration
}

type acpProbeCaps struct {
	ResolvedPath     string
	Version          string
	HelpText         string
	IsolationArgs    []string
	ReadOnlyVerified bool
}

func (c *ACPClient) errToolLockUnsupported() error {
	return fmt.Errorf("%w: %s installed version lacks verifiable read-only tool-lock/sandbox flags; failing closed", ErrCLIToolLockUnsupported, c.Spec.ID)
}

func (c *ACPClient) evaluateHelpCaps(helpText string) ([]string, bool) {
	for _, flag := range c.Spec.RequiredFlags {
		if !hasHelpToken(helpText, flag) {
			return nil, false
		}
	}
	if len(c.Spec.IsolationOptions) == 0 {
		return nil, true
	}
	for _, opt := range c.Spec.IsolationOptions {
		if hasHelpTokenGroup(helpText, opt.RequiredTokens) {
			return append([]string(nil), opt.Args...), true
		}
	}
	return nil, false
}

func (c *ACPClient) probeCLI(ctx context.Context) (acpProbeCaps, error) {
	if c.Spec.ID == "iflow" {
		return acpProbeCaps{}, ErrCLIDiscontinued
	}
	resolved, err := resolveCLIBinary(c.BinaryPath, c.Spec.DefaultBin)
	if err != nil {
		return acpProbeCaps{}, err
	}
	helpArgs := c.Spec.HelpArgs
	if len(helpArgs) == 0 {
		helpArgs = []string{"--help"}
	}
	helpText, helpErr := runBoundedProbeCommand(ctx, resolved, helpArgs, nil, defaultProbeLimit)
	isoArgs, verified := c.evaluateHelpCaps(helpText)
	if (helpErr != nil || !verified) && len(c.Spec.FallbackHelpArgs) > 0 {
		fbText, fbErr := runBoundedProbeCommand(ctx, resolved, c.Spec.FallbackHelpArgs, nil, defaultProbeLimit)
		if fbText != "" {
			if helpText != "" {
				helpText += "\n" + fbText
			} else {
				helpText = fbText
			}
		}
		if fbErr == nil && strings.TrimSpace(fbText) != "" {
			helpErr = nil
		}
		isoArgs, verified = c.evaluateHelpCaps(helpText)
	}
	if helpErr != nil || !verified {
		return acpProbeCaps{}, c.errToolLockUnsupported()
	}
	return acpProbeCaps{
		ResolvedPath:     resolved,
		Version:          probeCLIVersion(ctx, resolved),
		HelpText:         helpText,
		IsolationArgs:    isoArgs,
		ReadOnlyVerified: true,
	}, nil
}

type acpSession struct {
	cmd          *exec.Cmd
	ctx          context.Context
	stdin        io.WriteCloser
	reader       *bufio.Reader
	cancel       context.CancelFunc
	cleanup      func()
	waited       bool
	nextID       int
	sessionID    string
	imageCapable bool
	agentVersion string
	models       []string
}

func (c *ACPClient) startSession(ctx context.Context, caps acpProbeCaps) (*acpSession, error) {
	if !caps.ReadOnlyVerified {
		return nil, c.errToolLockUnsupported()
	}
	workdir, cleanupWorkdir, err := PrepareReadOnlyWorkdir()
	if err != nil {
		return nil, err
	}
	var tempCfgDir string
	if c.Spec.EnvExtra != nil || c.Spec.ExtraArgs != nil {
		d, dErr := os.MkdirTemp("", "dive-acp-cfg-*")
		if dErr != nil {
			cleanupWorkdir()
			return nil, dErr
		}
		_ = os.Chmod(d, 0o700)
		tempCfgDir = d
	}
	cleanup := func() {
		if tempCfgDir != "" {
			_ = os.RemoveAll(tempCfgDir)
		}
		cleanupWorkdir()
	}

	args := append([]string(nil), c.Spec.BaseArgs...)
	if len(caps.IsolationArgs) > 0 {
		args = append(args, caps.IsolationArgs...)
	}
	if c.Spec.ExtraArgs != nil {
		args = append(args, c.Spec.ExtraArgs(tempCfgDir, caps.HelpText)...)
	}

	env := MinimalChildEnv(os.Environ())
	if c.Spec.EnvExtra != nil {
		env = append(env, c.Spec.EnvExtra(tempCfgDir)...)
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	cmd := exec.CommandContext(rctx, caps.ResolvedPath, args...)
	configureIsolatedProcGroup(cmd)
	cmd.Dir = workdir
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		cleanup()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		cleanup()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, max: 16 * 1024}
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		return nil, err
	}

	return &acpSession{
		cmd:     cmd,
		ctx:     rctx,
		stdin:   stdin,
		reader:  bufio.NewReaderSize(stdout, 16*1024),
		cancel:  cancel,
		cleanup: cleanup,
	}, nil
}

func (s *acpSession) close() {
	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	killProcGroup(s.cmd)
	if s.cancel != nil {
		s.cancel()
	}
	if !s.waited && s.cmd != nil && s.cmd.Process != nil {
		s.waited = true
		_ = s.cmd.Wait()
	}
	if s.cleanup != nil {
		s.cleanup()
	}
}

type acpPermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

func selectACPRejectOption(options []acpPermissionOption) (optionID string, found bool) {
	for _, opt := range options {
		if opt.Kind == "reject_once" && strings.TrimSpace(opt.OptionID) != "" {
			return opt.OptionID, true
		}
	}
	for _, opt := range options {
		if opt.Kind == "reject_always" && strings.TrimSpace(opt.OptionID) != "" {
			return opt.OptionID, true
		}
	}
	return "", false
}

func (s *acpSession) handleServerRequestAndKill(req jsonRPCEnvelope) error {
	if req.Method == "session/request_permission" {
		var params struct {
			Options []acpPermissionOption `json:"options"`
		}
		_ = json.Unmarshal(req.Params, &params)
		outcome := map[string]any{"outcome": "cancelled"}
		if optID, ok := selectACPRejectOption(params.Options); ok {
			outcome = map[string]any{
				"outcome":  "selected",
				"optionId": optID,
			}
		}
		_ = writeJSONLine(s.stdin, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  map[string]any{"outcome": outcome},
		})
		if s.sessionID != "" {
			_ = writeJSONLine(s.stdin, map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/cancel",
				"params":  map[string]any{"sessionId": s.sessionID},
			})
		}
	} else {
		_ = writeJSONLine(s.stdin, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"error": map[string]any{
				"code":    -32601,
				"message": "read-only ACP client forbids tool execution",
			},
		})
	}
	// Give the subprocess a brief window to observe the ACP v1 reject frame before hard-killing the process group.
	// Do NOT call cmd.Wait() concurrently with StdoutPipe reads; close() waits strictly after stdout reading stops.
	t := time.NewTimer(50 * time.Millisecond)
	select {
	case <-s.ctx.Done():
	case <-t.C:
	}
	t.Stop()
	killProcGroup(s.cmd)
	if s.cancel != nil {
		s.cancel()
	}
	return ErrCLIPermissionViolation
}

func (s *acpSession) call(method string, params any) (json.RawMessage, error) {
	s.nextID++
	reqID := s.nextID
	if err := writeJSONLine(s.stdin, map[string]any{
		"jsonrpc": "2.0",
		"id":      reqID,
		"method":  method,
		"params":  params,
	}); err != nil {
		return nil, err
	}
	for {
		line, err := readBoundedLine(s.reader, maxCLIOutputBytes)
		if err != nil {
			return nil, err
		}
		if len(line) == 0 {
			continue
		}
		var env jsonRPCEnvelope
		if err := json.Unmarshal(line, &env); err != nil {
			continue
		}
		if env.Method != "" && !isNullOrEmptyRawID(env.ID) {
			return nil, s.handleServerRequestAndKill(env)
		}
		if rawIDMatches(env.ID, reqID) {
			if env.Error != nil {
				return nil, fmt.Errorf("cli-bridge acp %s error (%d): %s", method, env.Error.Code, env.Error.Message)
			}
			return env.Result, nil
		}
	}
}

func (s *acpSession) initializeAndCreateSession(workdir string) error {
	initRes, err := s.call("initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo": map[string]any{
			"name":    "dive-makeup",
			"version": "0.7.12",
		},
	})
	if err != nil {
		return err
	}
	var initParsed struct {
		AgentCapabilities struct {
			PromptCapabilities struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
		} `json:"agentCapabilities"`
		AgentInfo struct {
			Version string `json:"version"`
		} `json:"agentInfo"`
	}
	if err := json.Unmarshal(initRes, &initParsed); err != nil {
		return errors.New("cli-bridge acp: malformed initialize response")
	}
	s.imageCapable = initParsed.AgentCapabilities.PromptCapabilities.Image
	s.agentVersion = strings.TrimSpace(initParsed.AgentInfo.Version)

	sessRes, err := s.call("session/new", map[string]any{
		"cwd":        workdir,
		"mcpServers": []any{},
	})
	if err != nil {
		return err
	}
	var sessParsed struct {
		SessionID string `json:"sessionId"`
		Models    struct {
			AvailableModels []struct {
				ModelID string `json:"modelId"`
				ID      string `json:"id"`
			} `json:"availableModels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(sessRes, &sessParsed); err != nil {
		return errors.New("cli-bridge acp: malformed session/new response")
	}
	if strings.TrimSpace(sessParsed.SessionID) == "" {
		return errors.New("cli-bridge acp: session/new missing sessionId")
	}
	s.sessionID = strings.TrimSpace(sessParsed.SessionID)
	for _, m := range sessParsed.Models.AvailableModels {
		id := strings.TrimSpace(m.ModelID)
		if id == "" {
			id = strings.TrimSpace(m.ID)
		}
		if id != "" {
			s.models = append(s.models, id)
		}
	}
	return nil
}

// Probe actively verifies ACP read-only flags, handshake, session/new, and honest image capability.
func (c *ACPClient) Probe(ctx context.Context) ipc.CLIBridgeAgentStatus {
	st := ipc.CLIBridgeAgentStatus{
		ID:          c.Spec.ID,
		DisplayName: c.Spec.DisplayName,
		Tier:        c.Spec.Tier,
		AuthHint:    c.Spec.AuthHint,
	}
	caps, err := c.probeCLI(ctx)
	if err != nil {
		st.Installed = !errors.Is(err, ErrCLIBinaryNotFound)
		st.ErrorText = err.Error()
		return st
	}
	st.Installed = true
	st.Version = caps.Version

	sess, err := c.startSession(ctx, caps)
	if err != nil {
		st.ErrorText = err.Error()
		return st
	}
	defer sess.close()

	if err := sess.initializeAndCreateSession(sess.cmd.Dir); err != nil {
		st.ErrorText = err.Error()
		return st
	}
	if st.Version == "" {
		st.Version = sess.agentVersion
	}
	st.SupportsVision = sess.imageCapable
	st.AvailableModels = sess.models
	st.ReadOnlyVerified = true
	return st
}

// Turn runs a single read-only ACP v1 turn, enforcing image capability fail-closed and killing
// the entire subprocess group on any session/request_permission or tool-call violation.
func (c *ACPClient) Turn(ctx context.Context, modelID, prompt string, imagePNG []byte, imageSHA256 string) (string, error) {
	if err := validateModelID(modelID); err != nil {
		return "", err
	}
	if len(imagePNG) > ipc.MaxCLIBridgeImageBytes {
		return "", errors.New("cli-bridge acp: image exceeds 512 KiB limit")
	}
	if len(imagePNG) > 0 {
		if _, err := verifyImageDigest(imagePNG, imageSHA256); err != nil {
			return "", err
		}
	}
	caps, err := c.probeCLI(ctx)
	if err != nil {
		return "", err
	}
	if !caps.ReadOnlyVerified {
		return "", c.errToolLockUnsupported()
	}
	sess, err := c.startSession(ctx, caps)
	if err != nil {
		return "", err
	}
	defer sess.close()

	if err := sess.initializeAndCreateSession(sess.cmd.Dir); err != nil {
		return "", err
	}
	if len(imagePNG) > 0 && !sess.imageCapable {
		return "", fmt.Errorf("%w: %s", ErrCLIVisionUnsupported, c.Spec.ID)
	}
	if m := strings.TrimSpace(modelID); m != "" {
		if _, err := sess.call("session/set_model", map[string]any{
			"sessionId": sess.sessionID,
			"modelId":   m,
		}); err != nil {
			return "", err
		}
	}

	blocks := []map[string]any{
		{"type": "text", "text": prompt},
	}
	if len(imagePNG) > 0 {
		blocks = append(blocks, map[string]any{
			"type":     "image",
			"mimeType": "image/png",
			"data":     base64.StdEncoding.EncodeToString(imagePNG),
		})
	}

	sess.nextID++
	reqID := sess.nextID
	if err := writeJSONLine(sess.stdin, map[string]any{
		"jsonrpc": "2.0",
		"id":      reqID,
		"method":  "session/prompt",
		"params": map[string]any{
			"sessionId": sess.sessionID,
			"prompt":    blocks,
		},
	}); err != nil {
		return "", err
	}

	var reply strings.Builder
	for {
		line, err := readBoundedLine(sess.reader, maxCLIOutputBytes)
		if err != nil {
			return "", err
		}
		if len(line) == 0 {
			continue
		}
		var env jsonRPCEnvelope
		if err := json.Unmarshal(line, &env); err != nil {
			continue
		}
		if env.Method != "" && !isNullOrEmptyRawID(env.ID) {
			return "", sess.handleServerRequestAndKill(env)
		}
		if env.Method == "session/update" {
			var upd struct {
				Update struct {
					SessionUpdate string `json:"sessionUpdate"`
					Content       struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"update"`
			}
			if json.Unmarshal(env.Params, &upd) == nil {
				switch upd.Update.SessionUpdate {
				case "tool_call", "tool_call_update":
					killProcGroup(sess.cmd)
					return "", ErrCLIPermissionViolation
				case "agent_message_chunk":
					if upd.Update.Content.Type == "text" && upd.Update.Content.Text != "" {
						if reply.Len()+len(upd.Update.Content.Text) > maxCLIOutputBytes {
							killProcGroup(sess.cmd)
							return "", ErrCLIOutputTooLarge
						}
						reply.WriteString(upd.Update.Content.Text)
					}
				}
			}
			continue
		}
		if rawIDMatches(env.ID, reqID) {
			if env.Error != nil {
				return "", fmt.Errorf("cli-bridge acp session/prompt error (%d): %s", env.Error.Code, env.Error.Message)
			}
			if reply.Len() == 0 {
				var p struct {
					Text  string `json:"text"`
					Reply string `json:"reply"`
				}
				if json.Unmarshal(env.Result, &p) == nil {
					if strings.TrimSpace(p.Text) != "" {
						reply.WriteString(p.Text)
					} else if strings.TrimSpace(p.Reply) != "" {
						reply.WriteString(p.Reply)
					}
				}
			}
			return strings.TrimSpace(reply.String()), nil
		}
	}
}
