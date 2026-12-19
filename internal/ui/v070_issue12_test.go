package ui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
)

func TestIssue12BuildConfigHealsGhostDisplayIDs(t *testing.T) {
	displays := []DisplayChoice{
		{ID: "disp-retina", Label: "Built-in Retina", Primary: true, Width: 1440, Height: 900},
		{ID: "disp-dell-new", Label: "DELL E2720H", Primary: false, Width: 1920, Height: 1080},
	}

	// 1. Save without toggling heals ghost ID to visible authorized subset.
	cfg := config.DefaultConfig()
	cfg.Share = config.ShareConfig{
		DefaultShareMode:     domain.ShareExplicitDisplays,
		AuthorizedDisplayIDs: []string{"disp-dell-new", "disp-dell-old", "disp-retina"},
		IncludeSecondaryTile: true,
	}
	st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, false, displays)
	built, err := st.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig with ghost ID: %v", err)
	}
	if built.Share.DefaultShareMode != domain.ShareExplicitDisplays ||
		!slices.Equal(built.Share.AuthorizedDisplayIDs, []string{"disp-dell-new", "disp-retina"}) ||
		!built.Share.IncludeSecondaryTile {
		t.Fatalf("expected healed visible authorized subset, got %#v", built.Share)
	}
	// BuildConfig must stay side-effect free (must not mutate st.ShareConfig).
	if cur := st.currentShareConfig(); !slices.Equal(cur.AuthorizedDisplayIDs, []string{"disp-dell-new", "disp-dell-old", "disp-retina"}) {
		t.Fatalf("BuildConfig must not mutate SettingsState.ShareConfig, got %#v", cur)
	}

	// 2. [GhostOnly] Save fails closed to ShareDisabled + non-nil []string{}.
	ghostOnlyCfg := config.DefaultConfig()
	ghostOnlyCfg.Share = config.ShareConfig{
		DefaultShareMode:     domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{"disp-dell-old"},
	}
	stGhost := NewSettingsState(mygoui.NewSignal(LangEN), ghostOnlyCfg, false, displays)
	builtGhost, err := stGhost.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig ghost-only: %v", err)
	}
	if builtGhost.Share.DefaultShareMode != domain.ShareDisabled ||
		builtGhost.Share.AuthorizedDisplayIDs == nil ||
		len(builtGhost.Share.AuthorizedDisplayIDs) != 0 {
		t.Fatalf("ghost-only Save must fail closed to ShareDisabled + []string{}, got %#v", builtGhost.Share)
	}

	// 3. ShareFollowActive with non-nil subset containing ghost heals to pinned visible display.
	followCfg := config.DefaultConfig()
	followCfg.Share = config.ShareConfig{
		DefaultShareMode:     domain.ShareFollowActive,
		AuthorizedDisplayIDs: []string{"disp-dell-old", "disp-retina"},
	}
	stFollow := NewSettingsState(mygoui.NewSignal(LangEN), followCfg, false, displays)
	builtFollow, err := stFollow.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig follow with ghost: %v", err)
	}
	if builtFollow.Share.DefaultShareMode != domain.SharePinnedDisplay ||
		!slices.Equal(builtFollow.Share.AuthorizedDisplayIDs, []string{"disp-retina"}) {
		t.Fatalf("follow subset with ghost must heal to pinned retina, got %#v", builtFollow.Share)
	}

	// 4. ShareFollowActive with nil stays unrestricted nil.
	followNilCfg := config.DefaultConfig()
	followNilCfg.Share = config.ShareConfig{
		DefaultShareMode:     domain.ShareFollowActive,
		AuthorizedDisplayIDs: nil,
	}
	stFollowNil := NewSettingsState(mygoui.NewSignal(LangEN), followNilCfg, false, displays)
	builtNil, err := stFollowNil.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig follow nil: %v", err)
	}
	if builtNil.Share.DefaultShareMode != domain.ShareFollowActive || builtNil.Share.AuthorizedDisplayIDs != nil {
		t.Fatalf("unrestricted ShareFollowActive(nil) must remain nil, got %#v", builtNil.Share)
	}

	// 5. Headless (no visible displays) MUST NOT prune AuthorizedDisplayIDs.
	stHeadless := NewSettingsState(mygoui.NewSignal(LangEN), cfg, false, nil)
	builtHeadless, err := stHeadless.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig headless: %v", err)
	}
	if !slices.Equal(builtHeadless.Share.AuthorizedDisplayIDs, []string{"disp-dell-new", "disp-dell-old", "disp-retina"}) {
		t.Fatalf("headless BuildConfig must not prune display IDs, got %#v", builtHeadless.Share)
	}

	// 6. ToggleDisplay prunes ghost ID cleanly on single-display selection.
	nextShare := stGhost.ToggleDisplay("disp-retina", true)
	if nextShare.DefaultShareMode != domain.SharePinnedDisplay || !slices.Equal(nextShare.AuthorizedDisplayIDs, []string{"disp-retina"}) {
		t.Fatalf("ToggleDisplay selecting retina over ghost-only got %#v", nextShare)
	}
}

func TestIssue12ScreenPermsTabAmberNoticeAndSaveClearsIt(t *testing.T) {
	displays := []DisplayChoice{
		{ID: "disp-retina", Label: "Built-in Retina", Primary: true, Width: 1440, Height: 900},
		{ID: "disp-dell-new", Label: "DELL E2720H", Primary: false, Width: 1920, Height: 1080},
	}

	// All 8 concrete languages must produce a clear, non-empty notice containing the count.
	seen := make(map[string]Language, 8)
	for _, lang := range AllConcreteLanguages() {
		msg := staleDisplaysNoticeText(lang, 2)
		if !strings.Contains(msg, "2") || strings.TrimSpace(msg) == "" {
			t.Fatalf("language %q notice missing count or empty: %q", lang, msg)
		}
		if prev, dup := seen[msg]; dup {
			t.Fatalf("languages %q and %q share identical notice text: %q", prev, lang, msg)
		}
		seen[msg] = lang
	}

	cfg := config.DefaultConfig()
	cfg.Share = config.ShareConfig{
		DefaultShareMode:     domain.ShareExplicitDisplays,
		AuthorizedDisplayIDs: []string{"disp-dell-new", "disp-dell-old", "disp-retina"},
		IncludeSecondaryTile: true,
	}
	langSig := mygoui.NewSignal(LangEN)
	st := NewSettingsState(langSig, cfg, false, displays)
	st.ActiveTab.Set(TabScreenPerms)

	tester := mygoui.NewTester(func() { RenderSettings(st) }, 1040, 680)
	defer tester.Close()
	tester.Frame()

	enNotice := staleDisplaysNoticeText(LangEN, 1)
	if _, ok := tester.Find(enNotice); !ok {
		t.Fatalf("expected amber notice %q on Screen & Permissions tab", enNotice)
	}

	// Switching to Chinese updates notice text reactively.
	langSig.Set(LangZH)
	tester.Frame()
	zhNotice := staleDisplaysNoticeText(LangZH, 1)
	if _, ok := tester.Find(zhNotice); !ok {
		t.Fatalf("expected Chinese amber notice %q after language switch", zhNotice)
	}

	// Clicking Save Changes heals config and clears the notice immediately.
	langSig.Set(LangEN)
	tester.Frame()
	if err := tester.Click(copyFor(LangEN).SettingsSaveBtn); err != nil {
		t.Fatalf("click Save Changes: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find(enNotice); ok {
		t.Fatalf("expected amber notice to clear after Save Changes reconciled ghost IDs")
	}
	cur := st.currentShareConfig()
	if cur.DefaultShareMode != domain.ShareExplicitDisplays || !slices.Equal(cur.AuthorizedDisplayIDs, []string{"disp-dell-new", "disp-retina"}) {
		t.Fatalf("expected reconciled ShareConfig after Save Changes, got %#v", cur)
	}
}

func TestIssue12RunDoctorDisplayAuthorization(t *testing.T) {
	// End-to-end RunDoctor reads ShareMode from config file.
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	cfg.Share = config.ShareConfig{
		DefaultShareMode:     domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{"disp-ghost"},
	}
	st, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := st.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	doc := RunDoctor(context.Background(), cfgPath)
	if !doc.ConfigValid || doc.ShareMode != domain.SharePinnedDisplay.String() {
		t.Fatalf("expected ConfigValid=true ShareMode=pinned_display, got %+v", doc)
	}

	// Verify per-display Authorized, AuthorizedDisplayIDs, and MissingDisplayIDs with live topology.
	displays := []domain.DisplayInfo{
		{ID: "disp-retina", IsPrimary: true, ScaleFactor: 2.0, LogicalBounds: domain.Rect{Width: 1440, Height: 900}, PhysicalBounds: domain.Rect{Width: 2880, Height: 1800}},
		{ID: "disp-dell-new", IsPrimary: false, ScaleFactor: 1.0, LogicalBounds: domain.Rect{X: 1440, Width: 1920, Height: 1080}, PhysicalBounds: domain.Rect{X: 1440, Width: 1920, Height: 1080}},
	}

	// Case 1: Mixed valid + ghost IDs under ShareExplicitDisplays.
	var rep1 DoctorReport
	populateDoctorDisplayReport(&rep1, config.ShareConfig{
		DefaultShareMode:     domain.ShareExplicitDisplays,
		AuthorizedDisplayIDs: []string{"disp-dell-new", "disp-dell-old", "disp-retina"},
		IncludeSecondaryTile: true,
	}, displays)
	if rep1.ShareMode != "explicit_displays" ||
		!slices.Equal(rep1.AuthorizedDisplayIDs, []string{"disp-dell-new", "disp-retina"}) ||
		!slices.Equal(rep1.MissingDisplayIDs, []string{"disp-dell-old"}) ||
		!rep1.Displays[0].Authorized || !rep1.Displays[1].Authorized {
		t.Fatalf("unexpected doctor report case 1: %+v", rep1)
	}

	// Case 2: Pinned to Retina only -> DELL must report Authorized=false.
	var rep2 DoctorReport
	populateDoctorDisplayReport(&rep2, config.ShareConfig{
		DefaultShareMode:     domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{"disp-retina"},
	}, displays)
	if rep2.ShareMode != "pinned_display" ||
		!slices.Equal(rep2.AuthorizedDisplayIDs, []string{"disp-retina"}) ||
		len(rep2.MissingDisplayIDs) != 0 ||
		!rep2.Displays[0].Authorized || rep2.Displays[1].Authorized {
		t.Fatalf("unexpected doctor report case 2: %+v", rep2)
	}

	// Case 3: Pinned to ghost only -> both displays Authorized=false, ghost reported in MissingDisplayIDs.
	var rep3 DoctorReport
	populateDoctorDisplayReport(&rep3, config.ShareConfig{
		DefaultShareMode:     domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{"disp-dell-old"},
	}, displays)
	if len(rep3.AuthorizedDisplayIDs) != 0 ||
		!slices.Equal(rep3.MissingDisplayIDs, []string{"disp-dell-old"}) ||
		rep3.Displays[0].Authorized || rep3.Displays[1].Authorized {
		t.Fatalf("unexpected doctor report case 3: %+v", rep3)
	}

	// Case 4: Disabled -> all Authorized=false.
	var rep4 DoctorReport
	populateDoctorDisplayReport(&rep4, config.ShareConfig{
		DefaultShareMode:     domain.ShareDisabled,
		AuthorizedDisplayIDs: []string{},
	}, displays)
	if rep4.ShareMode != "disabled" || rep4.Displays[0].Authorized || rep4.Displays[1].Authorized {
		t.Fatalf("unexpected doctor report case 4: %+v", rep4)
	}

	// Sanity check temp config file not leaked with anything unexpected.
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected temp config file to exist: %v", err)
	}
}
