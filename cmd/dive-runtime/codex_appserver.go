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

// CodexAppServerBridge invokes official `codex app-server` over stdio JSON-RPC 2.0
// with mandatory read-only sandbox flags, MinimalChildEnv, 0500 empty workdir, and process-group kill.
type CodexAppServerBridge struct {
	BinaryPath string
	Timeout    time.Duration
	Deduper    *FrameDeduper
}

type codexProbeCaps struct {
	ResolvedPath string
	Version      string
	StdioFlags   []string
}

func codexReadOnlyArgsWithFlags(stdioFlags []string) []string {
	args := make([]string, 0, 1+len(stdioFlags)+8)
	args = append(args, "app-server")
	args = append(args, stdioFlags...)
	args = append(args,
		"-c", `sandbox_mode="read-only"`,
		"-c", `web_search="disabled"`,
		"-c", `features.shell_tool=false`,
		"-c", `features.apps=false`,
	)
	return args
}

func (b *CodexAppServerBridge) probeCLI(ctx context.Context) (codexProbeCaps, error) {
	resolved, err := resolveCLIBinary(b.BinaryPath, "codex")
	if err != nil {
		return codexProbeCaps{}, err
	}
	version := probeCLIVersion(ctx, resolved)
	helpText, helpErr := runBoundedProbeCommand(ctx, resolved, []string{"app-server", "--help"}, nil, defaultProbeLimit)
	if helpErr != nil || strings.TrimSpace(helpText) == "" {
		return codexProbeCaps{}, ErrCLIToolLockUnsupported
	}
	low := strings.ToLower(helpText)
	if !strings.Contains(low, "app-server") && !strings.Contains(low, "stdio") && !strings.Contains(low, "listen") {
		return codexProbeCaps{}, ErrCLIToolLockUnsupported
	}
	var stdioFlags []string
	switch {
	case strings.Contains(helpText, "--stdio"):
		stdioFlags = []string{"--stdio"}
	case strings.Contains(helpText, "--listen"):
		stdioFlags = []string{"--listen", "stdio://"}
	default:
		// Plain `codex app-server` default stdio transport.
		stdioFlags = nil
	}
	return codexProbeCaps{
		ResolvedPath: resolved,
		Version:      version,
		StdioFlags:   stdioFlags,
	}, nil
}

type jsonRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func rawIDMatches(raw json.RawMessage, want int) bool {
	if len(raw) == 0 {
		return false
	}
	var n int
	if err := json.Unmarshal(raw, &n); err == nil {
		return n == want
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s == fmt.Sprintf("%d", want)
	}
	return false
}

func isNullOrEmptyRawID(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

func isCodexForbiddenMethod(method string) bool {
	low := strings.ToLower(method)
	for _, kw := range []string{"approval", "exec", "command", "shell", "patch", "filechange", "tool", "write"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

type codexSession struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	reader  *bufio.Reader
	cleanup func()
	nextID  int
	cancel  context.CancelFunc
}

func (b *CodexAppServerBridge) startSession(ctx context.Context, caps codexProbeCaps) (*codexSession, error) {
	workdir, cleanupWorkdir, err := PrepareReadOnlyWorkdir()
	if err != nil {
		return nil, err
	}
	timeout := b.Timeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	args := codexReadOnlyArgsWithFlags(caps.StdioFlags)
	cmd := exec.CommandContext(rctx, caps.ResolvedPath, args...)
	configureIsolatedProcGroup(cmd)
	cmd.Dir = workdir
	cmd.Env = MinimalChildEnv(os.Environ())

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		cleanupWorkdir()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		cleanupWorkdir()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, max: 16 * 1024}
	if err := cmd.Start(); err != nil {
		cancel()
		cleanupWorkdir()
		return nil, err
	}
	return &codexSession{
		cmd:     cmd,
		stdin:   stdin,
		reader:  bufio.NewReaderSize(stdout, 16*1024),
		cleanup: cleanupWorkdir,
		cancel:  cancel,
	}, nil
}

func (s *codexSession) close() {
	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	killProcGroup(s.cmd)
	if s.cancel != nil {
		s.cancel()
	}
	_ = s.cmd.Wait()
	if s.cleanup != nil {
		s.cleanup()
	}
}

func (s *codexSession) rejectAndKill(rawID json.RawMessage) error {
	if !isNullOrEmptyRawID(rawID) {
		_ = writeJSONLine(s.stdin, map[string]any{
			"jsonrpc": "2.0",
			"id":      rawID,
			"error": map[string]any{
				"code":    -32601,
				"message": "read-only client forbids tool or approval requests",
			},
		})
	}
	killProcGroup(s.cmd)
	return ErrCLIPermissionViolation
}

func (s *codexSession) call(method string, params any) (json.RawMessage, error) {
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
			return nil, s.rejectAndKill(env.ID)
		}
		if env.Method != "" && isCodexForbiddenMethod(env.Method) && strings.Contains(strings.ToLower(env.Method), "requestapproval") {
			return nil, s.rejectAndKill(nil)
		}
		if rawIDMatches(env.ID, reqID) {
			if env.Error != nil {
				return nil, fmt.Errorf("cli-bridge codex %s error (%d): %s", method, env.Error.Code, env.Error.Message)
			}
			return env.Result, nil
		}
	}
}

func (s *codexSession) initialize() error {
	if _, err := s.call("initialize", map[string]any{
		"clientInfo": map[string]any{
			"name":    "dive-makeup",
			"version": "0.7.10",
		},
	}); err != nil {
		return err
	}
	return writeJSONLine(s.stdin, map[string]any{
		"jsonrpc": "2.0",
		"method":  "initialized",
	})
}

func parseCodexModelList(raw json.RawMessage) []string {
	var out []string
	var resp struct {
		Data []struct {
			ID    string `json:"id"`
			Model string `json:"model"`
		} `json:"data"`
		Models []json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil
	}
	for _, d := range resp.Data {
		id := strings.TrimSpace(d.ID)
		if id == "" {
			id = strings.TrimSpace(d.Model)
		}
		if id != "" {
			out = append(out, id)
		}
	}
	for _, m := range resp.Models {
		var str string
		if err := json.Unmarshal(m, &str); err == nil && strings.TrimSpace(str) != "" {
			out = append(out, strings.TrimSpace(str))
			continue
		}
		var obj struct {
			ID    string `json:"id"`
			Model string `json:"model"`
		}
		if err := json.Unmarshal(m, &obj); err == nil {
			id := strings.TrimSpace(obj.ID)
			if id == "" {
				id = strings.TrimSpace(obj.Model)
			}
			if id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

func (s *codexSession) runTurn(modelID, prompt string, imagePNG []byte) (string, error) {
	threadParams := map[string]any{
		"sandbox":        "read-only",
		"approvalPolicy": "never",
	}
	if m := strings.TrimSpace(modelID); m != "" {
		threadParams["model"] = m
	}
	var threadID string
	threadRes, err := s.call("thread/start", threadParams)
	if err != nil {
		return "", err
	}
	var tr struct {
		ThreadID string `json:"threadId"`
		Thread   struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(threadRes, &tr) == nil {
		threadID = strings.TrimSpace(tr.ThreadID)
		if threadID == "" {
			threadID = strings.TrimSpace(tr.Thread.ID)
		}
	}

	input := []map[string]any{
		{"type": "text", "text": prompt},
	}
	if len(imagePNG) > 0 {
		input = append(input, map[string]any{
			"type": "image",
			"url":  "data:image/png;base64," + base64.StdEncoding.EncodeToString(imagePNG),
		})
	}
	turnParams := map[string]any{"input": input}
	if threadID != "" {
		turnParams["threadId"] = threadID
	}
	if m := strings.TrimSpace(modelID); m != "" {
		turnParams["model"] = m
	}

	turnRes, err := s.call("turn/start", turnParams)
	if err != nil {
		return "", err
	}
	var direct struct {
		Status string `json:"status"`
		Text   string `json:"text"`
		Reply  string `json:"reply"`
		Output string `json:"output"`
		Turn   struct {
			Status string `json:"status"`
		} `json:"turn"`
	}
	if json.Unmarshal(turnRes, &direct) == nil {
		status := strings.ToLower(strings.TrimSpace(direct.Turn.Status))
		if status == "" {
			status = strings.ToLower(strings.TrimSpace(direct.Status))
		}
		switch status {
		case "completed":
			if t := strings.TrimSpace(direct.Text); t != "" {
				return t, nil
			}
			if t := strings.TrimSpace(direct.Reply); t != "" {
				return t, nil
			}
			if t := strings.TrimSpace(direct.Output); t != "" {
				return t, nil
			}
			return "", nil
		case "error", "failed", "cancelled", "canceled", "incomplete":
			return "", fmt.Errorf("cli-bridge codex turn/start ended with status %q", status)
		}
	}

	// Stream notifications until explicit terminal turn/completed arrives.
	var reply strings.Builder
	for {
		line, err := readBoundedLine(s.reader, maxCLIOutputBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", ErrCLITruncatedTurn
			}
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
			return "", s.rejectAndKill(env.ID)
		}
		switch env.Method {
		case "item/agentMessage/delta", "agent_message_delta":
			var p struct {
				Delta string `json:"delta"`
				Text  string `json:"text"`
			}
			if json.Unmarshal(env.Params, &p) == nil {
				chunk := p.Delta
				if chunk == "" {
					chunk = p.Text
				}
				if reply.Len()+len(chunk) > maxCLIOutputBytes {
					killProcGroup(s.cmd)
					return "", ErrCLIOutputTooLarge
				}
				reply.WriteString(chunk)
			}
		case "item/completed":
			if reply.Len() == 0 {
				var p struct {
					Item struct {
						Type    string `json:"type"`
						Text    string `json:"text"`
						Content []struct {
							Type string `json:"type"`
							Text string `json:"text"`
						} `json:"content"`
					} `json:"item"`
				}
				if json.Unmarshal(env.Params, &p) == nil {
					if strings.TrimSpace(p.Item.Text) != "" {
						reply.WriteString(p.Item.Text)
					} else {
						for _, c := range p.Item.Content {
							if c.Type == "text" || c.Type == "output_text" {
								reply.WriteString(c.Text)
							}
						}
					}
				}
			}
		case "turn/completed":
			var p struct {
				Status string `json:"status"`
				Turn   struct {
					Status string `json:"status"`
					Error  *struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"turn"`
				Text  string `json:"text"`
				Reply string `json:"reply"`
			}
			if err := json.Unmarshal(env.Params, &p); err != nil {
				return "", ErrCLITruncatedTurn
			}
			if p.Turn.Error != nil && p.Turn.Error.Message != "" {
				return "", fmt.Errorf("cli-bridge codex turn failed: %s", p.Turn.Error.Message)
			}
			status := strings.ToLower(strings.TrimSpace(p.Turn.Status))
			if status == "" {
				status = strings.ToLower(strings.TrimSpace(p.Status))
			}
			switch status {
			case "completed":
			case "error", "failed", "cancelled", "canceled", "incomplete":
				return "", fmt.Errorf("cli-bridge codex turn ended with status %q", status)
			default:
				return "", ErrCLITruncatedTurn
			}
			if reply.Len() == 0 {
				if p.Text != "" {
					reply.WriteString(p.Text)
				} else if p.Reply != "" {
					reply.WriteString(p.Reply)
				}
			}
			return strings.TrimSpace(reply.String()), nil
		}
	}
}

// Probe actively verifies Codex app-server flag support, JSON-RPC handshake, model/list,
// and a controlled probe turn so broken auth or unavailable models fail honestly.
func (b *CodexAppServerBridge) Probe(ctx context.Context) ipc.CLIBridgeAgentStatus {
	st := ipc.CLIBridgeAgentStatus{
		ID:             "codex",
		DisplayName:    "Codex CLI (app-server)",
		Tier:           1,
		SupportsVision: true,
		AuthHint:       "Run 'codex login' in terminal first",
	}
	caps, err := b.probeCLI(ctx)
	if err != nil {
		st.Installed = !errors.Is(err, ErrCLIBinaryNotFound)
		st.ErrorText = err.Error()
		return st
	}
	st.Installed = true
	st.Version = caps.Version

	sess, err := b.startSession(ctx, caps)
	if err != nil {
		st.ErrorText = err.Error()
		return st
	}
	defer sess.close()

	if err := sess.initialize(); err != nil {
		st.ErrorText = err.Error()
		return st
	}
	modelRes, err := sess.call("model/list", map[string]any{})
	if err != nil {
		st.ErrorText = err.Error()
		return st
	}
	models := parseCodexModelList(modelRes)
	st.AvailableModels = models
	probeModel := ""
	if len(models) > 0 {
		probeModel = models[0]
	}
	reply, err := sess.runTurn(probeModel, "Reply OK", nil)
	if err != nil {
		st.ErrorText = err.Error()
		return st
	}
	if strings.TrimSpace(reply) == "" {
		st.ErrorText = "cli-bridge codex: probe turn returned empty reply"
		return st
	}
	st.ReadOnlyVerified = true
	return st
}

// Turn runs a single read-only Codex app-server turn with optional verified PNG image attachment.
func (b *CodexAppServerBridge) Turn(ctx context.Context, modelID, prompt string, imagePNG []byte, imageSHA256 string) (string, error) {
	if err := validateModelID(modelID); err != nil {
		return "", err
	}
	if len(imagePNG) > ipc.MaxCLIBridgeImageBytes {
		return "", errors.New("cli-bridge codex: image exceeds 512 KiB limit")
	}
	if len(imagePNG) > 0 {
		if _, err := verifyImageDigest(imagePNG, imageSHA256); err != nil {
			return "", err
		}
		if b.Deduper != nil {
			_, _ = b.Deduper.CheckAndMark(imagePNG)
		}
	}
	caps, err := b.probeCLI(ctx)
	if err != nil {
		return "", err
	}
	sess, err := b.startSession(ctx, caps)
	if err != nil {
		return "", err
	}
	defer sess.close()

	if err := sess.initialize(); err != nil {
		return "", err
	}
	return sess.runTurn(modelID, prompt, imagePNG)
}
