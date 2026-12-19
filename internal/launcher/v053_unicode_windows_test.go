//go:build windows

package launcher

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/store"
)

func TestV053WindowsUnicodeUserPathEndToEnd(t *testing.T) {
	unicodeRoot := filepath.Join(t.TempDir(), "测试用户_张伟", "配置目录")
	if err := os.MkdirAll(unicodeRoot, 0o700); err != nil {
		t.Fatalf("MkdirAll unicode root: %v", err)
	}

	// 1. Config atomic persistence under Chinese Windows path.
	cfgPath := filepath.Join(unicodeRoot, "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("config.NewStore under Unicode path: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeLemonade
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("config.Store.Save under Unicode path: %v", err)
	}
	loaded, err := cfgStore.Load()
	if err != nil {
		t.Fatalf("config.Store.Load under Unicode path: %v", err)
	}
	if loaded.Config.LocalLLM.RuntimeMode != config.LocalRuntimeLemonade {
		t.Fatalf("expected Lemonade mode after reload, got %q", loaded.Config.LocalLLM.RuntimeMode)
	}

	// 2. SQLite WAL store under Chinese Windows path.
	dbPath := filepath.Join(unicodeRoot, "state.db")
	st, err := store.Open(dbPath, "win-unicode-inst-1")
	if err != nil {
		t.Fatalf("store.Open under Unicode path: %v", err)
	}
	defer func() { _ = st.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := st.CreateTask(ctx, "task_win_unicode_1", "中文任务测试", "测试中文路径持久化", "rt-win-1"); err != nil {
		t.Fatalf("CreateTask under Unicode path: %v", err)
	}

	// 3. Owner-private <=96B AF_UNIX runtime dir + exclusive ticket publication under Chinese path.
	// Point TEMP/TMP/USERPROFILE/LOCALAPPDATA beneath unicodeRoot so createShortRuntimeDir genuinely
	// exercises Unicode Windows user profile paths (Codex Shard A P2-6).
	unicodeTemp := filepath.Join(unicodeRoot, "Temp")
	if err := os.MkdirAll(unicodeTemp, 0o700); err != nil {
		t.Fatalf("MkdirAll unicodeTemp: %v", err)
	}
	t.Setenv("TEMP", unicodeTemp)
	t.Setenv("TMP", unicodeTemp)
	t.Setenv("USERPROFILE", unicodeRoot)
	t.Setenv("LOCALAPPDATA", unicodeRoot)

	rtDir, err := createShortRuntimeDir()
	if err != nil {
		t.Fatalf("createShortRuntimeDir under Unicode profile: %v", err)
	}
	defer func() { _ = os.RemoveAll(rtDir) }()
	sockPath := filepath.Join(rtDir, "b.sock")
	if err := ipc.ValidateSocketPath(sockPath); err != nil {
		t.Fatalf("ValidateSocketPath(%q): %v", sockPath, err)
	}

	auth := ipc.NewAuthenticator(30 * time.Second)
	selfPeer, err := ipc.CurrentPeerIdentity()
	if err != nil {
		t.Fatalf("CurrentPeerIdentity: %v", err)
	}
	secret, err := auth.RegisterPrincipal("ui-win-unicode", domain.RoleUI, selfPeer)
	if err != nil {
		t.Fatalf("RegisterPrincipal: %v", err)
	}
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sockPath,
		Authenticator: auth,
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, _ []byte) (any, error) {
			return map[string]string{"echo": msgType}, nil
		},
	})
	if err != nil {
		t.Fatalf("ipc.NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	ticketPath := filepath.Join(unicodeRoot, "ui-ticket.json")
	if err := ipc.WriteTicketFileExclusive(ticketPath, ipc.Ticket{
		PrincipalID: "ui-win-unicode",
		Role:        domain.RoleUI,
		SocketPath:  sockPath,
		SecretHex:   hex.EncodeToString(secret),
	}); err != nil {
		t.Fatalf("WriteTicketFileExclusive under Unicode path: %v", err)
	}
	tkt, secBytes, err := ipc.ConsumeTicketFile(ticketPath)
	if err != nil {
		t.Fatalf("ConsumeTicketFile under Unicode path: %v", err)
	}
	defer clear(secBytes)

	cli, err := ipc.Dial(ctx, tkt.SocketPath, tkt.PrincipalID, secBytes)
	if err != nil {
		t.Fatalf("ipc.Dial over Windows AF_UNIX: %v", err)
	}
	defer func() { _ = cli.Close() }()
	var reply map[string]string
	if err := cli.Call(ctx, ipc.MsgBrokerStatus, nil, &reply); err != nil {
		t.Fatalf("ipc.Call over Windows AF_UNIX: %v", err)
	}
	if reply["echo"] != ipc.MsgBrokerStatus {
		t.Fatalf("unexpected IPC echo reply: %+v", reply)
	}

	// 4. Verbatim path normalization preserves Unicode segments cleanly.
	got := NormalizeWindowsVerbatimPathForLegacyConsumer(`\\?\C:\Users\测试用户_张伟\AppData\Local\Temp`)
	want := `C:\Users\测试用户_张伟\AppData\Local\Temp`
	if got != want {
		t.Fatalf("NormalizeWindowsVerbatimPathForLegacyConsumer = %q, want %q", got, want)
	}
	gotUNC := NormalizeWindowsVerbatimPathForLegacyConsumer(`\\?\UNC\fileserver\共享\测试用户_张伟`)
	wantUNC := `\\fileserver\共享\测试用户_张伟`
	if gotUNC != wantUNC {
		t.Fatalf("NormalizeWindowsVerbatimPathForLegacyConsumer(UNC) = %q, want %q", gotUNC, wantUNC)
	}
}
