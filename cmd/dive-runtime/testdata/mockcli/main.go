package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func writeJSON(v any) {
	b, _ := json.Marshal(v)
	_, _ = os.Stdout.Write(append(b, '\n'))
}

func recordFile(mode, content string) {
	if dir := os.Getenv("HOME"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, mode+".log"), []byte(content), 0o600)
	}
}

func main() {
	mode := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	args := os.Args[1:]

	if len(args) > 0 && args[0] == "--version" {
		fmt.Println("mock-cli 1.2.3")
		return
	}

	// Refuse any leaked host secret env vars across all modes.
	if os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("ANTHROPIC_API_KEY") != "" {
		fmt.Fprintln(os.Stderr, "SECRET_ENV_LEAKED")
		os.Exit(99)
	}

	isHelp := len(args) > 0 && (args[0] == "--help" || (len(args) > 1 && args[1] == "--help"))

	switch mode {
	case "claude-hardened":
		if isHelp {
			fmt.Println("usage: claude --print --tools <list> --permission-mode <mode> --strict-mcp-config --mcp-config <file> --disable-slash-commands --model <m> --output-format json")
			return
		}
		var mcpFile string
		hasTools, hasStrict, hasNoSlash := false, false, false
		for i := 0; i < len(args); i++ {
			switch args[i] {
			case "--tools":
				if i+1 < len(args) && args[i+1] == "" {
					hasTools = true
				}
			case "--strict-mcp-config":
				hasStrict = true
			case "--mcp-config":
				if i+1 < len(args) {
					mcpFile = args[i+1]
				}
			case "--disable-slash-commands":
				hasNoSlash = true
			}
		}
		if !hasTools || !hasStrict || !hasNoSlash || mcpFile == "" {
			fmt.Fprintf(os.Stderr, "MISSING_FLAGS tools=%v strict=%v noslash=%v mcp=%q\n", hasTools, hasStrict, hasNoSlash, mcpFile)
			os.Exit(11)
		}
		mcpRaw, err := os.ReadFile(mcpFile)
		if err != nil || strings.TrimSpace(string(mcpRaw)) != `{"mcpServers":{}}` {
			fmt.Fprintf(os.Stderr, "BAD_MCP_FILE: %q err=%v\n", string(mcpRaw), err)
			os.Exit(12)
		}
		in, _ := io.ReadAll(os.Stdin)
		if strings.TrimSpace(string(in)) == "" {
			os.Exit(13)
		}
		writeJSON(map[string]any{"result": "claude hardened ok"})

	case "claude-unsafe":
		fmt.Println("usage: claude --print --output-format json")

	case "claude-missing-strict-mcp":
		fmt.Println("usage: claude --print --tools <list> --permission-mode <mode> --mcp-config <file> --disable-slash-commands --output-format json")

	case "codex-stdio", "codex-listen", "codex-plain", "codex-probe-fail",
		"codex-truncated", "codex-completed-failed", "codex-completed-missing-status", "codex-classic-plan":
		if isHelp {
			switch mode {
			case "codex-stdio", "codex-probe-fail", "codex-truncated", "codex-completed-failed", "codex-completed-missing-status", "codex-classic-plan":
				fmt.Println("usage: codex app-server --stdio -c <k=v>")
			case "codex-listen":
				fmt.Println("usage: codex app-server --listen <url> -c <k=v>")
			case "codex-plain":
				fmt.Println("usage: codex app-server -c <k=v>")
			}
			return
		}
		joined := strings.Join(args, " ")
		for _, req := range []string{`sandbox_mode="read-only"`, `web_search="disabled"`, `features.shell_tool=false`, `features.apps=false`} {
			if !strings.Contains(joined, req) {
				fmt.Fprintf(os.Stderr, "MISSING_CODEX_LOCK: %s\n", req)
				os.Exit(21)
			}
		}
		if mode == "codex-listen" && !strings.Contains(joined, "--listen stdio://") {
			fmt.Fprintln(os.Stderr, "EXPECTED_LISTEN_STDIO")
			os.Exit(22)
		}
		if mode == "codex-stdio" && !strings.Contains(joined, "--stdio") {
			fmt.Fprintln(os.Stderr, "EXPECTED_STDIO_FLAG")
			os.Exit(23)
		}
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
		sawInit := false
		sawInitialized := false
		for sc.Scan() {
			var msg struct {
				ID     any            `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				sawInit = true
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"userAgent": "mock-codex"}})
			case "initialized":
				sawInitialized = true
			case "model/list":
				if !sawInit || !sawInitialized {
					os.Exit(24)
				}
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"data": []map[string]any{{"id": "gpt-5-codex"}}}})
			case "thread/start":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"thread": map[string]any{"id": "th-1"}}})
			case "turn/start":
				if mode == "codex-probe-fail" {
					writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32000, "message": "auth expired"}})
					return
				}
				hasImg := false
				promptText := ""
				if items, ok := msg.Params["input"].([]any); ok {
					for _, it := range items {
						if m, ok := it.(map[string]any); ok {
							if m["type"] == "image" {
								hasImg = true
							}
							if m["type"] == "text" {
								if s, ok := m["text"].(string); ok {
									promptText += s
								}
							}
						}
					}
				}
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"turn": map[string]any{"id": "tu-1", "status": "inProgress"}}})
				txt := "codex reply ok"
				if hasImg {
					txt = "codex image ok"
				}
				if mode == "codex-classic-plan" {
					if strings.Contains(promptText, "Step: 1\n") {
						txt = `{"done":false,"summary":"click submit","thought":"step 1","action":{"kind":"move","x":120,"y":80,"summary":"move cursor"}}`
					} else {
						txt = `{"done":true,"summary":"goal complete"}`
					}
				}
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"delta": txt}})
				switch mode {
				case "codex-truncated":
					// Intentionally exit at EOF without turn/completed.
					return
				case "codex-completed-failed":
					writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"status": "failed"}}})
					return
				case "codex-completed-missing-status":
					writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{}}})
					return
				default:
					writeJSON(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"turn": map[string]any{"status": "completed"}}})
				}
			}
		}

	case "opencode-ok", "opencode-no-vision", "opencode-perm-reject", "opencode-perm-cancel":
		if isHelp {
			fmt.Println("usage: opencode acp --pure")
			return
		}
		if os.Getenv("OPENCODE_CONFIG_CONTENT") != `{"permission":{"*":"deny"}}` {
			fmt.Fprintf(os.Stderr, "BAD_OPENCODE_CONFIG: %q\n", os.Getenv("OPENCODE_CONFIG_CONTENT"))
			os.Exit(31)
		}
		hasPure := false
		for _, a := range args {
			if a == "--pure" {
				hasPure = true
			}
		}
		if !hasPure {
			fmt.Fprintln(os.Stderr, "MISSING_PURE")
			os.Exit(32)
		}
		imgCap := mode != "opencode-no-vision"
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
		for sc.Scan() {
			var msg struct {
				ID     any            `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				writeJSON(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result": map[string]any{
						"protocolVersion": 1,
						"agentInfo":       map[string]any{"version": "0.9.9"},
						"agentCapabilities": map[string]any{
							"promptCapabilities": map[string]any{"image": imgCap},
						},
					},
				})
			case "session/new":
				writeJSON(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result": map[string]any{
						"sessionId": "sess-1",
						"models": map[string]any{
							"availableModels": []map[string]any{{"modelId": "opencode/model-1"}},
						},
					},
				})
			case "session/set_model":
				writeJSON(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result":  map[string]any{},
				})
			case "session/prompt":
				if mode == "opencode-perm-reject" {
					writeJSON(map[string]any{
						"jsonrpc": "2.0",
						"id":      77,
						"method":  "session/request_permission",
						"params": map[string]any{
							"options": []map[string]any{
								{"optionId": "allow-1", "name": "Allow", "kind": "allow_once"},
								{"optionId": "rej-once-42", "name": "Reject", "kind": "reject_once"},
							},
						},
					})
					if sc.Scan() {
						recordFile(mode, sc.Text())
					}
					time.Sleep(5 * time.Second)
					return
				}
				if mode == "opencode-perm-cancel" {
					writeJSON(map[string]any{
						"jsonrpc": "2.0",
						"id":      88,
						"method":  "session/request_permission",
						"params": map[string]any{
							"options": []map[string]any{
								{"optionId": "allow-only", "name": "Allow", "kind": "allow_once"},
							},
						},
					})
					if sc.Scan() {
						recordFile(mode, sc.Text())
					}
					time.Sleep(5 * time.Second)
					return
				}
				hasImg := false
				if blks, ok := msg.Params["prompt"].([]any); ok {
					for _, b := range blks {
						if m, ok := b.(map[string]any); ok && m["type"] == "image" {
							hasImg = true
						}
					}
				}
				txt := "opencode reply ok"
				if hasImg {
					txt = "opencode image ok"
				}
				writeJSON(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": txt},
						},
					},
				})
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
			}
		}

	case "opencode-no-pure":
		fmt.Println("usage: opencode acp")

	case "pi-ok", "pi-tool-violation", "pi-truncated", "pi-turn-end-ok", "pi-turn-end-error":
		if isHelp {
			fmt.Println("usage: pi --mode rpc --no-tools --no-extensions --no-mcp --no-session --model <m>")
			return
		}
		joined := strings.Join(args, " ")
		for _, req := range []string{"--mode rpc", "--no-tools", "--no-extensions", "--no-mcp", "--no-session"} {
			if !strings.Contains(joined, req) {
				fmt.Fprintf(os.Stderr, "MISSING_PI_FLAG: %s\n", req)
				os.Exit(41)
			}
		}
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			if msg.Type == "prompt" {
				if mode == "pi-tool-violation" {
					writeJSON(map[string]any{"type": "tool_execution_start", "toolName": "bash"})
					time.Sleep(5 * time.Second)
					return
				}
				writeJSON(map[string]any{"type": "response", "id": msg.ID, "success": true})
				writeJSON(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "delta": "pi rpc ok"}})
				switch mode {
				case "pi-truncated":
					// Intentionally exit at EOF without agent_end/turn_end.
					return
				case "pi-turn-end-ok":
					writeJSON(map[string]any{"type": "turn_end", "status": "completed"})
					return
				case "pi-turn-end-error":
					writeJSON(map[string]any{"type": "turn_end", "status": "error"})
					return
				default:
					writeJSON(map[string]any{"type": "agent_end"})
					return
				}
			}
		}

	case "pi-unsafe":
		fmt.Println("usage: pi --mode rpc")

	case "pi-missing-no-ext":
		fmt.Println("usage: pi --mode rpc --no-tools --no-mcp --no-session")

	case "pi-missing-no-mcp":
		fmt.Println("usage: pi --mode rpc --no-tools --no-extensions --no-session")

	case "agy-ok", "agy-split-help":
		if isHelp {
			if mode == "agy-split-help" {
				if len(args) > 1 && args[0] == "acp" {
					fmt.Println("usage: agy acp --sandbox --process-per-session --disable-telemetry")
				} else {
					fmt.Println("usage: agy --gemini-dir <dir>")
				}
				return
			}
			fmt.Println("usage: agy acp --sandbox --process-per-session --disable-telemetry --gemini-dir <dir>")
			return
		}
		joined := strings.Join(args, " ")
		for _, req := range []string{"--sandbox", "--process-per-session", "--disable-telemetry", "--gemini-dir"} {
			if !strings.Contains(joined, req) {
				fmt.Fprintf(os.Stderr, "MISSING_AGY_FLAG: %s\n", req)
				os.Exit(51)
			}
		}
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"promptCapabilities": map[string]any{"image": false}}}})
			case "session/new":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "agy-s1"}})
			case "session/prompt":
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "agy tier2 ok"}}}})
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
				return
			}
		}

	case "agy-no-sandbox":
		fmt.Println("usage: agy acp --process-per-session --disable-telemetry --gemini-dir <dir>")

	case "kimi-ok":
		if isHelp {
			fmt.Println("usage: kimi acp --plan --config-dir <dir>")
			return
		}
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "--plan") || !strings.Contains(joined, "--config-dir") {
			fmt.Fprintf(os.Stderr, "MISSING_KIMI_FLAG: %s\n", joined)
			os.Exit(61)
		}
		if os.Getenv("KIMI_SHARE_DIR") == "" || os.Getenv("KIMI_CONFIG_DIR") == "" {
			fmt.Fprintln(os.Stderr, "MISSING_KIMI_ENV")
			os.Exit(62)
		}
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"promptCapabilities": map[string]any{"image": false}}}})
			case "session/new":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "kimi-s1"}})
			case "session/prompt":
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "kimi plan ok"}}}})
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
				return
			}
		}

	case "kimi-no-plan":
		fmt.Println("usage: kimi acp")

	case "cursor-unsafe":
		fmt.Println("usage: agent acp")

	case "cursor-plan-ok":
		if isHelp {
			fmt.Println("usage: agent acp --plan")
			return
		}
		if !strings.Contains(strings.Join(args, " "), "--plan") {
			os.Exit(71)
		}
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"promptCapabilities": map[string]any{"image": false}}}})
			case "session/new":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "cursor-s1"}})
			case "session/prompt":
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "cursor plan ok"}}}})
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
				return
			}
		}

	case "copilot-unsafe":
		fmt.Println("usage: copilot --acp")

	case "gemini-unsafe":
		fmt.Println("usage: gemini --experimental-acp")

	case "gemini-no-sandbox-trap":
		fmt.Println("usage: gemini --experimental-acp --no-sandbox")

	case "gemini-sandbox-ok":
		if isHelp {
			fmt.Println("usage: gemini --experimental-acp --sandbox")
			return
		}
		if !strings.Contains(strings.Join(args, " "), "--sandbox") {
			os.Exit(72)
		}
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"promptCapabilities": map[string]any{"image": false}}}})
			case "session/new":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "gemini-s1"}})
			case "session/prompt":
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "gemini sandbox ok"}}}})
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
				return
			}
		}

	case "gemini-plan-ok":
		if isHelp {
			fmt.Println("usage: gemini --experimental-acp --approval-mode plan")
			return
		}
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "--approval-mode plan") {
			os.Exit(73)
		}
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"promptCapabilities": map[string]any{"image": false}}}})
			case "session/new":
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "gemini-p1"}})
			case "session/prompt":
				writeJSON(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "gemini plan ok"}}}})
				writeJSON(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
				return
			}
		}

	case "qoder-unsafe", "codebuddy-unsafe", "qwen-code-unsafe":
		fmt.Println("usage: cli --acp")

	case "hang-slow":
		if isHelp {
			fmt.Println("usage: pi --mode rpc --no-tools --no-extensions --no-mcp --no-session")
			return
		}
		time.Sleep(10 * time.Second)
	}
}
