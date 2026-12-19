package main

import (
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ui"
)

func main() {
	observe.SyncDarwinSandboxEnv()
	langFlag := flag.String("lang", "", "Optional UI language override: system, zh, en, zh-TW, ja, de, ko, es, or fr (empty follows saved config / OS locale)")
	configFlag := flag.String("config", "", "Optional path to config.json")
	afterTCCFlag := flag.Bool("after-tcc-restart", false, "Resume macOS onboarding after Screen Recording TCC relaunch (UI resume only)")
	providerFlag := flag.String("provider", "", "Optional provider override: mock, qwen, gemini, openai, or custom")
	sandboxFlag := flag.String("sandbox", "", "Optional startup offline sandbox: flyer_annotate, guide_finder, or mock_form")
	markerFlag := flag.Bool("self-pollution-marker", false, "Render high-contrast self-pollution verification marker on Overlay")
	smokeExitFlag := flag.Bool("smoke-exit", false, "Run offline ProviderMock smoke verification (zero network) and exit cleanly")
	doctorFlag := flag.Bool("doctor", false, "Run read-only offline diagnostics (permissions, display topology, config validity, zero secrets) and exit")
	evalFlag := flag.Bool("eval", false, "Run deterministic zero-network evaluation suite (3 sandboxes + DSL + L0 Decision) and exit")
	launcherTicketFlag := flag.String("launcher-ticket", "", "Optional one-shot RoleUI launcher control ticket file (ADR-0004)")
	launcherTicketPtrFlag := flag.String("launcher-ticket-pointer", "", "Optional non-secret pointer file for dive-launcher RoleUI control ticket (ADR-0004)")
	flag.Parse()

	if *doctorFlag {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rep := ui.RunDoctor(ctx, *configFlag)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		if !rep.Healthy {
			os.Exit(1)
		}
		return
	}

	if *evalFlag {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rep := ui.RunOfflineEval(ctx)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		if !rep.AllPassed {
			os.Exit(1)
		}
		return
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	opts := ui.DesktopAppOptions{
		ConfigPath:                *configFlag,
		AfterTCCRestart:           *afterTCCFlag,
		ProviderOverride:          *providerFlag,
		SandboxID:                 *sandboxFlag,
		EnableSelfPollutionMarker: *markerFlag,
		SmokeExit:                 *smokeExitFlag,
		LauncherTicketPath:        *launcherTicketFlag,
		LauncherTicketPointer:     *launcherTicketPtrFlag,
		Logger:                    logger,
	}
	if *langFlag != "" {
		opts.Lang = ui.NormalizeLanguagePref(*langFlag)
		// Preserve LangExplicit=true for ALL explicit -lang values (including -lang system) so
		// Settings, OnLocaleChanged, and TCC relaunches honor explicit "-lang system" (Astra R11/P3-1).
		opts.LangExplicit = true
	}
	app := ui.NewDesktopAppWithOptions(opts)
	if err := app.Run(); err != nil {
		logger.Error("dive desktop exited with error", "err", err)
		os.Exit(1)
	}
}
