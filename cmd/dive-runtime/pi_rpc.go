//go:build !mas && !msstore

package main

import (
	"bufio"
	"bytes"
	"context"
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

// PiRPCBridge invokes official `pi --mode rpc --no-tools --no-extensions --no-mcp --no-session`
// over JSONL stdio with MinimalChildEnv, 0500 empty workdir, and process-group kill.
type PiRPCBridge struct {
	BinaryPath string
	Timeout    time.Duration
}

type piProbeCaps struct {
	ResolvedPath    string
	Version         string
	HasNoExtensions bool
	HasNoMCP        bool
	HasNoSession    bool
	HasModel        bool
}

func (b *PiRPCBridge) probeCLI(ctx context.Context) (piProbeCaps, error) {
	resolved, err := resolveCLIBinary(b.BinaryPath, "pi")
	if err != nil {
		return piProbeCaps{}, err
	}
	helpText, helpErr := runBoundedProbeCommand(ctx, resolved, []string{"--help"}, nil, defaultProbeLimit)
	if helpErr != nil || strings.TrimSpace(helpText) == "" {
		return piProbeCaps{}, ErrCLIToolLockUnsupported
	}
	if !hasHelpToken(helpText, "--mode") ||
		!hasHelpToken(helpText, "--no-tools") ||
		!hasHelpToken(helpText, "--no-extensions") ||
		!hasHelpToken(helpText, "--no-mcp") {
		return piProbeCaps{}, ErrCLIToolLockUnsupported
	}
	return piProbeCaps{
		ResolvedPath:    resolved,
		Version:         probeCLIVersion(ctx, resolved),
		HasNoExtensions: true,
		HasNoMCP:        true,
		HasNoSession:    hasHelpToken(helpText, "--no-session"),
		HasModel:        hasHelpToken(helpText, "--model"),
	}, nil
}

func (b *PiRPCBridge) Probe(ctx context.Context) ipc.CLIBridgeAgentStatus {
	st := ipc.CLIBridgeAgentStatus{
		ID:             "pi",
		DisplayName:    "Pi Coding Agent (RPC)",
		Tier:           1,
		SupportsVision: false,
		AuthHint:       "Configure Pi auth in terminal first",
	}
	caps, err := b.probeCLI(ctx)
	if err != nil {
		st.Installed = !errors.Is(err, ErrCLIBinaryNotFound)
		st.ErrorText = err.Error()
		return st
	}
	st.Installed = true
	st.Version = caps.Version
	st.ReadOnlyVerified = true
	return st
}

func (b *PiRPCBridge) Turn(ctx context.Context, modelID, prompt string) (string, error) {
	if err := validateModelID(modelID); err != nil {
		return "", err
	}
	caps, err := b.probeCLI(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(modelID) != "" && !caps.HasModel {
		return "", fmt.Errorf("%w: pi", ErrCLIModelUnsupported)
	}
	workdir, cleanup, err := PrepareReadOnlyWorkdir()
	if err != nil {
		return "", err
	}
	defer cleanup()

	args := []string{"--mode", "rpc", "--no-tools", "--no-extensions", "--no-mcp"}
	if caps.HasNoSession {
		args = append(args, "--no-session")
	}
	if m := strings.TrimSpace(modelID); m != "" && caps.HasModel {
		args = append(args, "--model", m)
	}

	timeout := b.Timeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(rctx, caps.ResolvedPath, args...)
	configureIsolatedProcGroup(cmd)
	cmd.Dir = workdir
	cmd.Env = MinimalChildEnv(os.Environ())

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, max: 16 * 1024}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	defer func() {
		_ = stdin.Close()
		killProcGroup(cmd)
		_ = cmd.Wait()
	}()

	if err := writeJSONLine(stdin, map[string]any{
		"id":      "1",
		"type":    "prompt",
		"message": prompt,
	}); err != nil {
		return "", err
	}

	reader := bufio.NewReaderSize(stdout, 16*1024)
	var reply strings.Builder
	for {
		line, err := readBoundedLine(reader, maxCLIOutputBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", ErrCLITruncatedTurn
			}
			return "", err
		}
		if len(line) == 0 {
			continue
		}
		var evt struct {
			ID                    string `json:"id"`
			Type                  string `json:"type"`
			Status                string `json:"status"`
			StopReason            string `json:"stopReason"`
			Success               *bool  `json:"success"`
			Error                 string `json:"error"`
			Delta                 string `json:"delta"`
			Text                  string `json:"text"`
			AssistantMessageEvent struct {
				Type  string `json:"type"`
				Delta string `json:"delta"`
			} `json:"assistantMessageEvent"`
			Message struct {
				Role       string `json:"role"`
				StopReason string `json:"stopReason"`
				Content    []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
			Data struct {
				Text  string `json:"text"`
				Reply string `json:"reply"`
			} `json:"data"`
		}
		if err := json.Unmarshal(line, &evt); err != nil {
			continue
		}
		switch evt.Type {
		case "tool_execution_start", "tool_execution_update", "tool_execution_end", "tool_call", "extension_ui_request":
			killProcGroup(cmd)
			return "", ErrCLIPermissionViolation
		case "message_update":
			if evt.AssistantMessageEvent.Type == "text_delta" && evt.AssistantMessageEvent.Delta != "" {
				if reply.Len()+len(evt.AssistantMessageEvent.Delta) > maxCLIOutputBytes {
					killProcGroup(cmd)
					return "", ErrCLIOutputTooLarge
				}
				reply.WriteString(evt.AssistantMessageEvent.Delta)
			}
		case "text_delta":
			chunk := evt.Delta
			if chunk == "" {
				chunk = evt.Text
			}
			if reply.Len()+len(chunk) > maxCLIOutputBytes {
				killProcGroup(cmd)
				return "", ErrCLIOutputTooLarge
			}
			reply.WriteString(chunk)
		case "message_end":
			if reply.Len() == 0 && evt.Message.Role == "assistant" {
				for _, c := range evt.Message.Content {
					if c.Type == "text" {
						if reply.Len()+len(c.Text) > maxCLIOutputBytes {
							killProcGroup(cmd)
							return "", ErrCLIOutputTooLarge
						}
						reply.WriteString(c.Text)
					}
				}
			}
		case "response":
			if evt.ID == "1" {
				if evt.Success != nil && !*evt.Success {
					if strings.TrimSpace(evt.Error) != "" {
						return "", fmt.Errorf("cli-bridge pi error: %s", strings.TrimSpace(evt.Error))
					}
					return "", errors.New("cli-bridge pi returned error response")
				}
				if evt.Success != nil && *evt.Success {
					if t := strings.TrimSpace(evt.Data.Text); t != "" {
						return t, nil
					}
					if t := strings.TrimSpace(evt.Data.Reply); t != "" {
						return t, nil
					}
				}
			}
		case "agent_end", "turn_end":
			if evt.Success != nil && !*evt.Success {
				if strings.TrimSpace(evt.Error) != "" {
					return "", fmt.Errorf("cli-bridge pi %s error: %s", evt.Type, strings.TrimSpace(evt.Error))
				}
				return "", fmt.Errorf("cli-bridge pi %s reported failure", evt.Type)
			}
			if strings.TrimSpace(evt.Error) != "" {
				return "", fmt.Errorf("cli-bridge pi %s error: %s", evt.Type, strings.TrimSpace(evt.Error))
			}
			switch strings.ToLower(strings.TrimSpace(evt.Status)) {
			case "", "ok", "completed", "complete", "done", "end_turn", "stop":
			default:
				return "", fmt.Errorf("cli-bridge pi %s ended with status %q", evt.Type, evt.Status)
			}
			stopReason := strings.ToLower(strings.TrimSpace(evt.StopReason))
			if stopReason == "" {
				stopReason = strings.ToLower(strings.TrimSpace(evt.Message.StopReason))
			}
			switch stopReason {
			case "", "stop", "end_turn", "completed":
			default:
				return "", fmt.Errorf("cli-bridge pi %s ended with stopReason %q", evt.Type, stopReason)
			}
			return strings.TrimSpace(reply.String()), nil
		}
	}
}
