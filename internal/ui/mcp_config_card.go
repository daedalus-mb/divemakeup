package ui

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

type mcpHostOption struct {
	ID       string
	LabelKey string
}

var mcpHostOptions = []mcpHostOption{
	{ID: "antigravity", LabelKey: "mcp_host_antigravity"},
	{ID: "claude", LabelKey: "mcp_host_claude"},
	{ID: "cursor", LabelKey: "mcp_host_cursor"},
	{ID: "codex", LabelKey: "mcp_host_codex"},
	{ID: "opencode", LabelKey: "mcp_host_opencode"},
}

// mcpConfigSnippetForHost generates the exact zero-secret MCP host config snippet
// matching internal/launcher/orchestrator.go:MCPConfigForHost without importing internal/launcher.
// Never injects --accept-execution-consent or non-standard root/entry keys.
func mcpConfigSnippetForHost(launcherExe, host string) string {
	exe := strings.TrimSpace(launcherExe)
	if exe == "" {
		exe = "dive-launcher"
	}
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "codex":
		return fmt.Sprintf(
			"[mcp_servers.divemakeup]\ncommand = %s\nargs = [\"--mcp-stdio\"]\n",
			strconv.Quote(exe),
		)
	case "opencode":
		payload := map[string]any{
			"mcp": map[string]any{
				"divemakeup": map[string]any{
					"type":    "local",
					"command": []string{exe, "--mcp-stdio"},
				},
			},
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return "{}\n"
		}
		return string(raw) + "\n"
	default: // antigravity / agy / claude / cursor
		payload := map[string]any{
			"mcpServers": map[string]any{
				"divemakeup": map[string]any{
					"command": exe,
					"args":    []string{"--mcp-stdio"},
				},
			},
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return "{}\n"
		}
		return string(raw) + "\n"
	}
}

func mcpConfigPreviewSnippetForHost(launcherExe, host string) string {
	return mcpConfigSnippetForHost(launcherExe, host)
}

func renderMCPHostQuickCopyCard(ctx *ui.Context, state *SettingsState, lang Language) {
	if buildflags.IsStoreBuild() || state == nil {
		return
	}
	if state.MCPHostSelected == nil {
		state.MCPHostSelected = ui.NewSignal("antigravity")
	}
	if state.MCPCopyStatus == nil {
		state.MCPCopyStatus = ui.NewSignal("")
	}
	if state.MCPCopyError == nil {
		state.MCPCopyError = ui.NewSignal(false)
	}

	ui.Text(v0710Label(lang, "mcp_card_title")).Style(styleSectionTitle)
	ui.Column().Style(styleCard, s.Gap(10)).Children(func() {
		ui.Text(v0710Label(lang, "mcp_card_desc")).Style(styleMutedCaption)

		ui.Dynamic(func() {
			curLang := state.Lang.Get()
			host := strings.TrimSpace(state.MCPHostSelected.Get())
			if host == "" {
				host = "antigravity"
			}
			exe := ""
			if state.MCPLauncherPathSig != nil {
				exe = strings.TrimSpace(state.MCPLauncherPathSig.Get())
			}
			if directExe := strings.TrimSpace(state.MCPLauncherPath); directExe != "" {
				exe = directExe
			}
			if exe == "" {
				exe = "dive-launcher"
			}
			snippet := mcpConfigSnippetForHost(exe, host)
			previewSnippet := mcpConfigPreviewSnippetForHost(exe, host)

			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, opt := range mcpHostOptions {
					o := opt
					sel := strings.EqualFold(host, o.ID) || (o.ID == "antigravity" && strings.EqualFold(host, "agy"))
					renderSelectorChip(v0710Label(curLang, o.LabelKey), sel, func() {
						state.MCPHostSelected.Set(o.ID)
						state.MCPCopyStatus.Set("")
						state.MCPCopyError.Set(false)
					})
				}
			})

			ui.Box().Style(
				s.Width(s.Fill),
				s.Padding(s.Pad(10, 12)),
				s.Radius(10),
				s.Background(tokSurfaceSubtle),
				s.BorderWidth(1),
				s.BorderColor(tokBorder),
			).Children(func() {
				ui.Text(strings.TrimRight(previewSnippet, "\n")).Style(s.FontSize(11.5), s.TextColor(tokInkSecondary))
			})

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				copyLbl := v0710Label(curLang, "mcp_copy_btn")
				ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(copyLbl).OnClick(func() {
					if state.OnCopyMCPConfig != nil {
						if err := state.OnCopyMCPConfig(snippet); err != nil {
							state.MCPCopyError.Set(true)
							state.MCPCopyStatus.Set(v0710Label(state.Lang.Get(), "mcp_copy_failed"))
							return
						}
						state.MCPCopyError.Set(false)
						state.MCPCopyStatus.Set(v0710Label(state.Lang.Get(), "mcp_copied_toast"))
						return
					}
					if ctx == nil {
						state.MCPCopyError.Set(true)
						state.MCPCopyStatus.Set(v0710Label(state.Lang.Get(), "mcp_copy_failed"))
						return
					}
					// Strictly write-only ui.Context clipboard API (zero clipboard reading, zero secrets, Gate 2d compliant).
					ctx.WriteClipboardThen(snippet, func(err error) {
						if err != nil {
							state.MCPCopyError.Set(true)
							state.MCPCopyStatus.Set(v0710Label(state.Lang.Get(), "mcp_copy_failed"))
							return
						}
						state.MCPCopyError.Set(false)
						state.MCPCopyStatus.Set(v0710Label(state.Lang.Get(), "mcp_copied_toast"))
					})
				}).Children(func() {
					ui.Text(copyLbl).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})

				if status := strings.TrimSpace(state.MCPCopyStatus.Get()); status != "" {
					col := tokStatusOKFg
					if state.MCPCopyError.Get() {
						col = tokStatusDangerFg
					}
					ui.Text(status).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col))
				}
			})
		})
	})
}
