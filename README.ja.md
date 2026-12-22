<div align="center">

<p>
  <a href="./README.md">English</a> · <a href="./README.zh-CN.md">简体中文</a> · <a href="./README.zh-TW.md">繁體中文</a> · <strong>日本語</strong> · <a href="./README.ko.md">한국어</a> · <a href="./README.de.md">Deutsch</a> · <a href="./README.es.md">Español</a> · <a href="./README.fr.md">Français</a>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — ソースアベイラブル・クロスプラットフォームの Skydive 代替アプリ、100% Go + MyGo ネイティブ GPU リアルタイム視覚デスクトップチューター & 制御可能な AI Computer Use コンパニオン" />
</p>

<p>
  <strong>ソースアベイラブル・クロスプラットフォームの Skydive 代替（Skydive Alternative）</strong> — 100% 純 Go + MyGo ネイティブ GPU で構築されたリアルタイム画面案内チューター兼制御可能な AI Computer Use コンパニオン。macOS 14+、Windows 10/11、Linux（Wayland &amp; X11）にネイティブ対応。
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/Website-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="公式サイト dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="最新リリース" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI ステータス" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/Default%20Mode-M1%20Read--Only-059669?style=flat&labelColor=ECFDF5" alt="デフォルト M1 読み取り専用" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#ソースアベイラブルの-skydive-代替をお探しですか">Skydive 比較</a> ·
  <a href="#スクリーンショット">スクリーンショット</a> ·
  <a href="#v0712-の主な新機能">v0.7.12 新機能</a> ·
  <a href="https://dive.makeup/ja/skills">スキルカタログ</a> ·
  <a href="#ダウンロードと対応プラットフォーム">ダウンロード</a> ·
  <a href="#クイックスタート">クイックスタート</a> ·
  <a href="#マルチプロセス多層隔離アーキテクチャ">アーキテクチャ</a> ·
  <a href="#qaファジング実機-e2e">QA・検証</a> ·
  <a href="#ロードマップ">ロードマップ</a> ·
  <a href="#設計記録とコンプライアンス">コンプライアンス</a>
</p>

</div>

---

> [!WARNING]
> **公式ドメインおよびなりすましサイトに関する注意**
>
> **[https://dive.makeup](https://dive.makeup)** は Dive Makeup の**唯一**の公式サイトであり、**[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** が**唯一**の公式リポジトリおよび配布元です。
>
> `divemakeup.cn`、`divemakeup.com` などの類似ドメインは**本プロジェクトとは一切関係ありません**。マルウェアの混入、改ざんインストーラー、詐欺等のリスクがあるためアクセス・ダウンロードしないでください。バイナリは必ず [GitHub Releases](https://github.com/web-casa/divemakeup/releases) または [https://dive.makeup](https://dive.makeup) から入手し、`SHA256SUMS.txt` を検証してください。

## ソースアベイラブルの Skydive 代替をお探しですか？

**OpenAI Skydive** が切り開いたリアルタイム画面注釈と音声デスクトップ案内ワークフローが気に入っているものの、**Windows 10/11 や Linux 対応**、**macOS 14+ 互換性**、**ソースコードの監査可能性**、あるいは **BYOK（自分の API キー持ち込み）や内蔵ローカルモデルによる $0 指導** を求める方のために、**Dive Makeup** はゼロからクリーンルーム設計で開発されました。

| 比較項目 | OpenAI Skydive（プロプライエタリ） | Dive Makeup v0.7.12（ソースアベイラブル代替） |
| :--- | :--- | :--- |
| **対応 OS** | ローンチ時は macOS 26+ 限定 | **macOS 14+ (`arm64`/`amd64`)**、**Windows 10/11 (`amd64`/`arm64`)**、**Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **ライセンス・基盤** | ChatGPT 付属のクローズドクライアント | **100% クリーンルーム MITNC-1.0**（`LicenseRef-MITNC-1.0`、ソースアベイラブル）純 Go + MyGo `v1.0.0-beta.14` ネイティブ GPU（約 30 MB RSS、Electron/WebView 不使用） |
| **モデルとコスト** | ChatGPT Pro / Business Premium 固定 | **2 ペイン Master-Detail モデルスタジオ + 5 バックエンドローカルエンジン** — リアルタイム（Qwen Omni / Gemini Live / OpenAI `gpt-realtime-2.1` / Doubao / Custom）、L1 判断、L2 グラウンディング（AX/UIA + SoM + VLM）、L3 プランナー、内蔵 / Ollama / LM Studio / Lemonade / oMLX |
| **デスクトップスキル** | クローズドワークフロー | **13 種の公式署名済み視覚スキル**（[`dive.makeup/ja/skills`](https://dive.makeup/ja/skills)）— MITNC-1.0（`v0.6.0`–`v0.7.6` は従来の Apache-2.0）、読み取り専用（`guide_only` / `L0`）、スクリプトゼロ、オフライン Ed25519 署名検証・`agentskills.io` `SKILL.md` 互換・**Record a Skill** |
| **デフォルト権限** | 高権限デスクトップ操作 | **M1 デフォルト読み取り専用**（OS 書き込み依存ゼロ、M1.5 書き込みは明示承認制、クラウド AI データ共有同意ゲート、**S01–S32** セキュリティマトリクス） |
| **エージェント連携** | クローズドランタイム | **MCP 2.0（`stdio` + ローカル HTTP/SSE）**、Observe-First ガード、`<15ms` 割り込み停止、LIFO `ActionJournal` 取り消し、SQLite WAL VFS |

---

## スクリーンショット

以下のスクリーンショットはすべて、実機の macOS（2× Retina CoreText）および Windows 11 24H2（Direct3D 11）上で動作する Dive Makeup `v0.7.12` から直接取得したものです。

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/macos-real-desktop.png" width="100%" alt="macOS 実機デスクトップ上の Dive Makeup LiveBar" />
      <br /><sub><strong>実機 macOS (2× Retina)</strong> — ネイティブメニューバー + クリック透過 LiveBar＆コントロールセンター</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/windows-real-desktop.png" width="100%" alt="Windows 11 24H2 実機デスクトップ上の Dive Makeup" />
      <br /><sub><strong>実機 Windows 11 24H2 (D3D11)</strong> — 真透過フローティングアイランド + 最小権限オンボーディング</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/onboarding-models.png" width="100%" alt="Dive Makeup 対称 2+2 モデルセットアップ" />
      <br /><sub><strong>対称 2+2 モデル設定（新着）</strong> — マルチモデル AI プラットフォーム、読み取り専用 CLI ブリッジ、5 バックエンドローカル LLM、API キー</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/skills-practice.png" width="100%" alt="Dive Makeup 8 言語デスクトップスキルと練習" />
      <br /><sub><strong>8 言語デスクトップスキルと練習（新着）</strong> — 13 種の公式署名済み視覚スキル + Record a Skill</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-cli-bridge.png" width="100%" alt="Dive Makeup 読み取り専用 CLI サブスクリプションブリッジ" />
      <br /><sub><strong>CLI サブスクリプションブリッジ（新着）</strong> — 検証済み読み取り専用 Codex / OpenCode / Claude Code / Pi / Tier-2 CLI（Direct ビルド）</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-models.png" width="100%" alt="Dive Makeup モデルとキー設定画面" />
      <br /><sub><strong>2 ペインモデルスタジオ（必須メインモデル）</strong> — Qwen3.8 Omni・Gemini 4 Live・OpenAI Realtime・Doubao-Seed-Realtime-1.0・Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-decision.png" width="100%" alt="L1/L2/L3 ロールルーティング設定画面" />
      <br /><sub><strong>ロールルーティング (L1 / L2 / L3)</strong> — 判断・視覚位置特定・詳細計画・音声を個別に設定</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-local-engine.png" width="100%" alt="Dive Makeup 5 バックエンド統一ローカルエンジン（内蔵 llama-server / Ollama / LM Studio / Lemonade / oMLX）" />
      <br /><sub><strong>5 バックエンド統一ローカルエンジン</strong> — マネージド <code>llama-server</code>（Thin / Bundled）＋ Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-grounding.png" width="100%" alt="OS キーチェーン連携 10 プラットフォーム API キー保管庫" />
      <br /><sub><strong>10 プラットフォーム OS キーチェーン保管庫</strong> — 統合資格情報管理 + プロバイダー別接続テスト</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-permissions.png" width="100%" alt="マルチディスプレイ権限管理画面" />
      <br /><sub><strong>画面と権限管理</strong> — ディスプレイ単位の視覚的許可で未許可画面のキャプチャを防止</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/isolated-approval.png" width="100%" alt="M1.5 460×280 安全コーナー独立プロセス承認ウィンドウ" />
      <br /><sub><strong>460×280 安全コーナー独立承認窓</strong> — <code>MsgApprovalWindowBounds</code> 同期 + 350ms アーム済みクリック</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/replay-timeline.png" width="100%" alt="ネイティブ GPU リプレイタイムライン" />
      <br /><sub><strong>ネイティブ GPU リプレイタイムライン</strong> — マスク済み監査ステップのオーバーレイ同期再生</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>その他の 2× Retina 画面（オンボーディング・サンドボックス・プライバシー・一般設定）</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/onboarding-welcome.png" width="100%" alt="Dive Makeup オンボーディング画面" />
      <br /><sub><strong>スムーズな初回ガイド</strong> — M1 読み取り専用チューター案内＆キー不要オフラインサンドボックス</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/onboarding-practice.png" width="100%" alt="Dive Makeup オフライン練習サンドボックス" />
      <br /><sub><strong>3 つのオフライン練習サンドボックス</strong> — API キー不要ですぐに画面マーキングを体験</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-privacy.png" width="100%" alt="プライバシーと予算ガードレール" />
      <br /><sub><strong>プライバシー＆予算ガードレール</strong> — パスワード管理アプリ自動一時停止・Private Mode・日次上限</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ja/control-center-general.png" width="100%" alt="Dive Makeup 一般設定（8 言語・外観・LiveBar 配置・ショートカット）" />
      <br /><sub><strong>一般設定</strong> — 8 言語切替、ライト/ダーク/システム外観、LiveBar 配置＆グローバルショートカット</sub>
    </td>
  </tr>
</table>

</details>

---

## v0.7.12 の主な新機能

`v0.7.12` では **3 層ブラウザ指定 `open_url` ルーティング**、**`One window only` の URL スコープ強制**、**macOS `proc_pidpath` によるロケール非依存のウィンドウ判定**、**HTTP `413` 適応的スクショ再試行**、および **ネイティブ `node24` CI/Release パイプライン** を導入し、`v0.7.11` を継承します。

| 柱 | v0.7.12 の主な改善 |
| :--- | :--- |
| **3 層ブラウザ指定 `open_url` ルーティング** | Planner（HTTP + CLI Bridge）・MCP `divemakeup_propose_action`・0-Token マイクロコマンドで明示的な `domain.Action.App`（`ActionOpenURL` 限定）に対応。`SafetyBroker` ロック検証済みの前面ブラウザ継承（`1 A`）＋ `CheckpointState` の `LastOpenedBrowser` 記憶、さらに後続の複数ステップ句を拒否する全体アンカー `^...$` 複合マイクロコマンドを搭載。 |
| **単一ウィンドウロック＆信頼済み起動** | `windowLock` 有効時に `ActionOpenURL` も `ErrWindowLockActionOutsideScope` で遮断。`ValidateOpenURLTarget` が生の `"` と `\` を拒否（`%22` は維持）。macOS は `/usr/bin/open -b &lt;BundleID&gt;`、Windows は `HKLM`/システム固定パスのみ（`HKCU`/`LookPath`/リパースポイント拒否）、Linux は `EvalSymlinks` 検証付き非同期起動を徹底。 |
| **ロケール非依存ウィンドウ検出** | macOS 読み取り専用 `proc_pidpath` + `Info.plist` `CFBundleIdentifier` 解決（`(pid, startNano)` キャッシュ、`NSRunLoop` 不要・プライベート SPI ゼロ）により日本語/中国語/ドイツ語環境でもブラウザ判定を安定化。Linux X11 は `/proc/&lt;pid&gt;/exe` をキャッシュ。 |
| **HTTP `413` 適応的スクショ再試行** | OpenAI 互換 / Anthropic 互換 / OpenAI Responses の 3 Planner で HTTP `413` 時に最大 1 回の純粋 Go JPEG 圧縮・縮小再試行を行い、縮小時も返却座標を自動逆投影します。 |
| **ネイティブ `node24` ワークフロー＆Gate 0** | 全 4 ワークフローをネイティブ `node24`（`checkout@v7`、`setup-go@v7`、`upload-artifact@v7`、`download-artifact@v8`）へ移行し、`release.yml` はタグをチェックアウトして `docs/releases/${TAG}.md` をそのまま使用（`..` 拒否・シェル補間ゼロ）。`scripts/check_gates.sh` Gate 0 で自動検証。 |

<details>
<summary><strong>v0.7.11 の主な新機能（音声入力＆リアルタイム再接続刷新・Issue #18 ブラウザ＆macOS 信頼性強化）</strong></summary>

`v0.7.11` では **音声入力とリアルタイム再接続の刷新** および **GitHub Issue `#18` ブラウザ＆macOS 自動化の信頼性強化** を行い、`v0.7.10` の全二重音声 4 点ガード・9 ラインスクロール検証・ウィンドウロック・MCP Observe-First・`SenseVoice-Small int8`・**`MITNC-1.0`** を継承します。

| 柱 | v0.7.11 の主な改善 |
| :--- | :--- |
| **タップ＆ホールド両対応のハイブリッド音声** | `LiveBar` の `[🎤]` をタップ（`&lt;300ms` で継続聴取ロック、ウィンドウ切り替え後も継続、45 秒ウォッチドッグ＋無音 VAD）＋長押し（`&gt;=300ms` 離して送信）に対応。制御実行待機中も青い `[🎤]` を常時表示します。 |
| **3 段階音声状態＆サイレント再接続** | **音声準備中 → 波形リスニング → 書き起こし中** の 3 段階表示で冒頭切れと無音待ちを解消。Qwen Omni / OpenAI Realtime / Gemini Live / Doubao のアイドル WebSocket を静かに回収し必要時に自動再接続、再試行時の未保存下書き自動同期、Bailian/Qwen DashScope キー相互フォールバック、`IssueCaptureTransientBusy` と `IssueNetworkDisconnected` の分離を実装。 |
| **Planner 別名正規化＆原子マイクロバッチ検証（`#18`）** | HTTP と CLI Bridge 共通の必須項目別名フォールバック（`url`/`href`/`app`/`app_name`/`target`/`value` → `text`、生の `ValidateOpenURLTarget`/`ValidateOpenAppTarget` 検証を維持）、`SafetyBroker` 呼び出し前の一括検証、最大 2 回のゼロスクショ修正リトライを追加。 |
| **非ロック `ErrObservationChanged` リトライ（`#18`）** | `Observer` が `capMu` を解放して `60ms → 110ms → 160ms` で再試行し、プライバシー遮断（`ErrCaptureBlockedSensitive`）は即座に fail-closed。`coldRetryUsed` の消費順序も修正。 |
| **macOS ステージマネージャ＆ロックダウンモード対応（`#18`）** | `WindowManager`/`Dock` シェル層を除外し最小権限 `"desktop"` 起動ルーティング（非ポインタ `ActionOpenApp`/`ActionOpenURL`/起動ホットキーのみ許可、ポインタ操作は fail-closed）と 2 回連続 `WindowID` + `Bounds` 安定判定を追加。ロックダウンモード向けに `AXFrontmost` フォールバックと 5 行自己診断の読み取り専用 `LDMGlobalEnabled` 判定を実装。 |
| **`220ms` 非同期クリック再サンプリング遮断（`#18`）** | 非 L3 の通常クリックは変化なし時に `220ms` 後へ再サンプリングし、ソフト続行（`OutcomeSubmittedUnverifiedContinued`）＋同一座標再クリック抑止プロンプトと連続未変化時の `RunPausedUnchangedScreen` 停止を実装。 |

</details>

<details>
<summary><strong>v0.7.10 の主な新機能（全二重音声ガード・9 ラインスクロール検証・ウィンドウロック・MCP Observe-First・SenseVoice-Small）</strong></summary>

`v0.7.10` では **全二重音声 4 点ガード**、**9 ライン方向スクロール検証＆120ms 安定待機**、**`One window only` スコープロック＆5 行 `Check my computer` 自己診断**、**チャンク入力の物理キー譲渡＆Windows `GetWindowBand` UAC 譲渡**、**MCP Observe-First（`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`）・クールダウンフォールバック・セッションコスト HUD・OpenAI `Priority` ティア**、および **`SenseVoice-Small int8`（~166 MB）オフライン音声認識** を追加し、`v0.7.9` の 4 モード安全・60fps カーソルコンパニオン・OpenCode Go プリセット・**`MITNC-1.0`** を継承します。

| 柱 | v0.7.10 の主な改善 |
| :--- | :--- |
| **全二重音声 4 点ガード** | アクション実行中の投機音声／書き起こしゲーティング（`MaxSpeculativeAudioFrames=125` / `MaxSpeculativeTranscriptChunks=512`）、相槌ダッキング（`AudioDuckGain=0.15`）、率直な失敗通知、発話オンセット保護によりハンズフリー割り込みを安定化。 |
| **9 ライン方向スクロール検証＆120ms 待機** | 並列 9 スキャンライン画素相関（`verified` / `reversed` / `no_directional_shift` / `inconclusive_low_contrast`）と 120ms 安定待機により、無反応や逆方向スクロールを即座に検出。 |
| **`One window only` ロック＆5 行自己診断** | `RoleLauncher` 専用の `ipc.MsgSetWindowLock` で対象ウィンドウに厳密ロック（`full_auto` でも `open_app`・別ウィンドウフォーカス・`Alt+Tab`/`Cmd+Tab` を遮断、サニタイズ済み `locked_app_label` のみ公開）。さらに 5 行 `Check my computer` 自己診断で迅速な切り分けが可能。 |
| **チャンク入力の物理キー譲渡＆`GetWindowBand` UAC 譲渡** | 物理キー割り込み追跡（`DispatchedRunes`・`ProgressUnconfirmed`・意味的リプレイ防止）付きチャンク入力と、Windows `GetWindowBand` による昇格/UAC プロンプト検出・安全譲渡。 |
| **MCP Observe-First・クールダウン・コスト HUD・OpenAI `Priority`** | 第 9 の MCP ツール `divemakeup_observe` で 30 秒使い捨て `obs-...` トークンを発行（`full_auto` でもプライバシーマスク必須）＋ `observe: true` のインライン後続観測、`--print-mcp-config --mcp-host antigravity|agy|claude|cursor|codex|opencode|all`、一時障害クールダウンフォールバック（HTTP 429/502/503/504/529・タイムアウト）、ナノドル単位のセッションコスト HUD、OpenAI `Priority` ティアに対応。 |
| **`SenseVoice-Small int8`（~166 MB）オフライン音声** | SHA-256 固定の `sherpa-onnx`（`v2.0.4`、`Apache-2.0`）ゼロポート多言語ローカル STT モデル（Direct ビルド専用、MAS/MSStore では無効）。 |

</details>

<details>
<summary><strong>v0.7.9 の主な新機能（4 モード操作安全・60fps カーソルコンパニオン・OpenCode Go・#16/#17/#18 修正）</strong></summary>

`v0.7.9` では **4 モード操作安全（VM 向け `Full Auto` + ストレスフリー `AI Auto` + フローティングバー／承認ダイアログ内切替）**、**Opensky / Freefall 60fps マウス追従 AI カーソルコンパニオン**、**Windows 11 MSIX &amp; マルチインスタンス `--mcp-stdio` プール強化（`#16`）**、**ファーストクラスの OpenCode Go マルチモデルプリセット＆推論モデル互換（`#17`）**、および **macOS 承認後フォーカス復帰・パッチ許容度・トラックパッドクリック強化（`#18`）** を追加し、`v0.7.8` の 10x Skydive エンジン、統合ワンバー UX、FluidCursor、リアルタイム音声実行、および **`MIT + NO CLAUDE License (MITNC-1.0)`** を継承します。

| 柱 | v0.7.9 の主な改善 |
| :--- | :--- |
| **4 モード操作安全＆インライン切替** | VM・サンドボックス向け新ティア **`Full Auto`（`full_auto`）**：ターミナル・インストール・削除・アプリ横断・マスクなし VM パスワード/管理者プロンプトを含め承認ポップアップ 0 回（キー入力誤爆防止の物理ポインタ確認ガード付き、`<15ms` `Esc` / `[■ 停止]` / 音声 `"stop"` 緊急停止および OS ロック画面 fail-closed 保護は維持）。ストレスフリー **`AI Auto`（`relaxed_safe`）**：日常アプリ起動（`open_app "Safari"`、`Notes`、`VS Code`）、ウィンドウ切替（`Cmd+Tab` / `FocusWindow`）、タブ閉じ（`Cmd+W`）、アプリ横断クリックは Web 汚染セッション中でも承認ポップアップなし（実シェル/ターミナル、決済、破壊的削除、パスワードマネージャー、アプリ完全終了時のみ確認）。さらに **フローティングバー設定の最初の画面** と **独立 `dive-approval` ダイアログ内** にワンクリック 4 モード切替（`Full Auto | AI Auto | 毎回確認 | 読み取り専用`）を搭載（8 言語リアクティブ対応）。 |
| **60fps マウス追従 AI カーソルコンパニオン** | macOS・Windows・Linux で標準搭載の 60fps マウス追従 AI カーソルコンパニオン。AI の思考・実行中に発光アロー + 2D FluidCursor コメットリボン + ライブフェーズピル（`思考中...` / `クリック` / `入力` / `✓`）がカーソルを追従し、対象コントロールへ滑らかに移動（ゼロカーソル macOS `AXPress` 直接クリック対応）。`28ms` 高速視覚ポーリングを備え、アイドル時は完全非表示（負荷 `0%`）。 |
| **Windows 11 MSIX &amp; `--mcp-stdio` プール強化（`#16`）** | MSIX `Wcifs` 仮想化 `%LOCALAPPDATA%\Temp` 内の `AF_UNIX` ソケットに対するハンドル不要 Win32 `FindFirstFile` リパースタグ検証、並列 MCP ホスト接続プールと Dive Makeup GUI のロック競合をゼロにするセッション別 SQLite/`InputLedger` 分離ディレクトリ（`--data-dir` / `DIVE_DATA_DIR` 対応）、および 1000Hz Windows マウスフックキュー耐性強化。 |
| **OpenCode Go プリセット＆推論モデル互換（`#17`）** | ネイティブ **OpenCode Go**（`opencode.ai/inference/go/v1`）マルチモデルプリセット（`deepseek-v4.1-flash`、`glm-5.4`、`kimi-k3.1-pro`、`minimax-m4`、`qwen3.8-flash`＋カスタムモデル入力）。Classic Planner、Realtime/Custom Tutor、L1 決定、L2 視覚グラウンディング、TurnJudge、接続プローブ全体で匿名セッション単位の `x-opencode-session` ルーティングヘッダーを自動付与。モデル認識型の推論抑制（`thinking: {"type": "disabled"}`、常時推論モデルは `reasoning_effort: "low"` へ自動フォールバック、`<think>` ブロック除去、2048 トークン予算＆45s タイムアウト）。テキスト専用モデルはテキスト＋Top-40 AX コントロールへ自動フォールバック。 |
| **macOS 承認後フォーカス復帰・パッチ許容度＆トラックパッド強化（`#18`）** | フォーカス復帰 RPC の直前に `dive-approval` を即時終了。ウィンドウインスタンスと境界の厳格チェックを維持した承認後 `TargetRevision` フォーカスバウンス耐性。1-LSB SHA-256 タイトルバー色調変化による誤奪還を防ぐ `240x108` RGB ピクセルパッチ検証（承認後 90ms 再描画待機付き）。承認ダイアログ内部限定のトラックパッド微小ドラッグ除外。 |

</details>

<details>
<summary><strong>v0.7.8 の主な新機能（10x Skydive 実行エンジン・FluidCursor 2D コメット・リアルタイム音声実行）</strong></summary>

`v0.7.8` *（`v0.7.7` を統合して直接リリース）* では、**10 倍速・即戦力の Skydive 実行エンジン**、**FluidCursor 2D コメットモーション＆発話後 0ms の視覚フィードバック**、**リアルタイム音声実行と `<30ms` ローカル音声停止・確認再開**、および **macOS / Windows / Linux の徹底強化** を **`MIT + NO CLAUDE License (MITNC-1.0)`** の下で提供します。

| 柱 | v0.7.8 の主な改善 |
| :--- | :--- |
| **10x Skydive 実行エンジン** | Broker 監査済みの `open_url` / `open_app`（`<100ms` 直接遷移）、1 ターン微細バッチ（`actions[1..4]`）、ライブ Top-40 AX コントロール索引と正確な `element_id` ターゲティング、マルチシグナル `PostVerifier`、無変化ループ遮断器、スクロール後安定待機、単一キーでのビジョン既定化（Bailian/Gemini/OpenAI/OpenRouter/SiliconFlow/GLM で `Planner.SendImage = true`、OpenRouter 上流同意告知付き）。 |
| **FluidCursor 2D コメット＆0ms フィードバック** | 発話完了/Enter で `0ms` 即座に回転する 270° アイスブルー思考リング、速度駆動の 2D コメットトレイル融合（`240–1050 px/s`）、5 種の意味論的カーソル形状（`Thinking`/`Arrow`/`PressPulse`/`IBeam`/`ScrollChevron`）、控えめな上部中央の引き継ぎトースト（アイドル時のスパムゼロ）、実験的な Windows Direct System FluidCursor。 |
| **リアルタイム音声実行＆音声ストップ** | Qwen Omni / OpenAI Realtime の `0ms` 音声実行（`input_audio_transcription` + `item_id` 分離）、`<30ms` ローカル 8 言語音声停止（`"停" / "stop"`）、1 ターン曖昧性確認と再開、ワンクリックローカル Whisper フォールバック、メニューバーのライブタイマー。 |
| **統合ワンバー操作・マウス共存・`<250ms` マイクロコマンド** | 単一フローティングバー召喚（`起動 = 傾聴 + 入力`、タイピングでマイク自動停止）と適応型ローカル Speak-and-Go VAD（短文 `~340ms` / 長文 `~920ms` 無音自動送信）、送信後は即座に対象ウィンドウへフォーカスを返しつつ固定 `停止` スロットを維持、失敗時は元の指示を保持したまま自動再表示；既定の `coexist` マウス共存モード（机の誤接触を無視し `Esc`/キー/クリック/ドラッグ/ホイール/音声`"stop"` は `<15ms` で即座に奪還、`strict` モード切替可）；macOS ゼロカーソル `AXPress` 直接クリック＆リッチ形式保持の安全クリップボード高速貼付（`NSPasteboard` / Win32）；`<250ms` の 0 トークンマイクロコマンド（スクロール、15 秒文脈 `"もう少し / 戻して"`、単発 URL/アプリ起動、安全なタブ操作）、`"番号を表示"`（デスクトップ＆Safari `AXWebArea` に `1..24` 番号を非同期表示し `"2 をクリック"`）とブラウザ内スムーズ `AI 自動` 操作（決済・削除・パスワード・アプリ横断/ターミナル昇格は硬性 L3 物理承認を維持）。 |
| **クロスプラットフォーム強化＆MITNC-1.0** | macOS ScreenCaptureKit アプリ単位の自己除外（`excludingApplications`、誤った自己汚染ブロックを解消）、macOS 非 US 配列（`UCKeyTranslate`: AZERTY/QWERTZ/Dvorak）＆細粒度権限エラー伝播、Windows デュアルモニターフォーカス待機、Linux 純 Go ネイティブ Wayland（`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal + X11 `XTEST`）＆`evdev` 物理操作ガード、および **`MITNC-1.0`** への移行。 |

</details>

<details>
<summary><strong>v0.7.6 の主な改善（AI 自動操作の既定化・ワンクリック切替・強化）</strong></summary>

`v0.7.6` では **直接配布ビルドで AI 自動操作モードを既定化**し、すべての画面に **ワンクリックのモード切替** を配置。実行モード時の **自動スクリーンショット対応**、**macOS アクセシビリティ / 入力監視のワンクリック許可導線**、および **セキュリティ強化** を導入しました。

| 柱 | v0.7.6 の主な改善 |
| :--- | :--- |
| **AI 自動操作の既定化（直接配布ビルド）** | `controlled_exec` + `ApprovalTierRelaxedSafe` で起動しつつ、`SafetyBroker` の回避不能な安全下限（パスワード、決済、削除/送信、ウィンドウ閉鎖、ターミナル Enter、マウス乗っ取り検知、`Esc` 緊急停止）を維持。Mac App Store 版は厳格に読み取り専用。 |
| **全画面のワンクリック切替** | LiveBar / QuickInput のコンパクトモードバッジ、QuickSettings（操作安全）の 3 セグメント切替（`AI 自動` / `承認` / `読み取り専用`）、コントロールセンターの `Execution Mode &amp; Safety` カードを搭載（再起動後も保持し、`strict`/`standard` を黙って緩和しない）。 |
| **実行モードの自動スクリーンショット** | `vendor_fallback` および `config.provider.custom` は、ループバックのローカル推論または `&lt;provider&gt;:screen` 同意が付与されている場合に自動でスクリーンショットを送信（冗長な `Planner.SendImage` トグルを廃止し、`ax_only` を厳守）。 |
| **macOS 権限設定へのワンクリック導線** | LiveBar・QuickInput・QuickSettings・コントロールセンターから、許可リスト化された `dive-launcher` IPC 経由でシステム設定（`Privacy_Accessibility` / `Privacy_ListenEvent`）を直接開いて即時再試行可能。 |
| **セキュリティと堅牢性の強化** | `executor.Execute` 前のアトミックな `policyRevision` 受け渡し、設定破損時の fail-closed 復旧、`--mcp-stdio` での保存済み `approval_tier` 適用、ホット切替失敗時の `reconcileBrokerTier`、および `ClassifyRemoteAIProviderID` による単一情報源化。 |

</details>

<details>
<summary><strong>v0.7.4 の主な改善（ロゴ呼応 AI アクションカーソル＆270° ガイドリング）</strong></summary>

`v0.7.4` では **ロゴに呼応する AI アクションカーソル＆270° ガイドリング** を導入し、M1 読み取り専用チュートリアル/デスクトップスキルのゴーストカーソルと M1.5 制御実行のリアルタイム視覚フィードバックを統一しました。

| 柱 | v0.7.4 の主な改善 |
| :--- | :--- |
| **ロゴ呼応 AI カーソル＆270° リング** | ブランドロゴの幾何形状を反映したベクターカーソルと 270° オープンリングを M1 ゴーストカーソルおよび M1.5 リアルタイム実行フィードバックで共有。 |
| **ゼロ平文入力＆8 言語バッジ** | 文字入力は常に `入力中` バッジのみ表示（平文・秘密情報は非表示）。`承認待ち` / `未承認` / `手動操作中` やショートカットチップを 8 言語に対応。 |
| **4 段階モーション強度** | `システムに従う` / `フル` / `控えめ` / `オフ` を設定画面とクイック設定に搭載し、古い Epoch の破棄・終端 TTL 消去・停止時 `0ms` 即時クリアを実装。 |

</details>

<details>
<summary><strong>v0.7.3 の主な改善（Linux M1 ネイティブキャプチャ・待機時マイク自動開始）</strong></summary>

`v0.7.3` では **Linux M1 ネイティブ読み取り専用キャプチャ（Issue #14、`purego`・`CGO_ENABLED=0`）**、**全プラットフォームでの待機時マイク自動開始**、**プロキシ/セキュリティ/推論モデル改善** を提供します（Linux M1.5 制御実行は Preview / 計画中、macOS/Windows は完全 M1.5 対応）。

| 柱 | v0.7.3 の主な改善 |
| :--- | :--- |
| **Linux M1 ネイティブキャプチャ（Issue #14）** | Wayland（Portal/PipeWire + `restore_token` + D-Bus ロック確認）&amp; X11（`libX11`/`libXrandr` + 自窓/機密窓マスク）を `CGO_ENABLED=0` で実装。配布物は `-preview` を維持。 |
| **待機時マイク &amp; プロキシ / 更新耐性** | 待機時のマイク操作で誤った `"Sensitive Settings Changed"` を出さず自動開始；OpenAI/Custom/Doubao に `http.ProxyFromEnvironment` を追加；GitHub 403/429 レート制限時に無認証 HTML リダイレクトへフォールバック。 |
| **セキュリティ &amp; 推論モデル** | ハングルフィラー（`U+115F`/`U+1160`/`U+3164`/`U+FFA0`）の承認エスケープ/ワークフロー拒否；`TurnJudge`（`512`/`128`）・VLM（`512`）の `max_tokens` 拡張；UTF-8 BOM 対応；Gemini Live `mediaResolution`；`cloudflare/circl v1.6.3`。 |

---

## v0.7.2 の主な新機能

`v0.7.2` では **Windows 11 での真透過フローティングアイランド＆MiniOrb 合成（DWM アクリル板・残像ゼロ）**、**プローブ前の `WDA_EXCLUDEFROMCAPTURE` 有効化**、**AB-BA デッドロック解消** を実装し、`v0.7.1` の **対称 2+2 モデルセットアップ**、**10 プラットフォーム OS キーチェーン保管庫**、**8 言語デスクトップスキル**、**Broker 同期 `460×280` 安全コーナー承認** を統合しています：

| 柱 | v0.7.1 – v0.7.2 の実装内容 |
| :--- | :--- |
| **260×44 フローティングアイランド + 44×44 MiniOrb** | スムーズな自由ドラッグと **Windows 11 での真透過コンポジティング**（DWM アクリル板・残像ゼロ）および **macOS 26 Tahoe** 対応。折りたたみ可能な `44×44` MiniOrb と `368px` クイック設定 `IslandSheet` を備えます。 |
| **対称 2+2 モデルセットアップ** | 4 ステップオンボーディングで **マルチモデル AI プラットフォーム / 読み取り専用 CLI サブスクリプションブリッジ（Direct ビルド）/ 5 バックエンドローカル LLM / 標準 API キー** を対称に選択でき、役割別推奨モデルチップとカスタムモデル ID に対応。 |
| **10 プラットフォーム OS キーチェーン保管庫** | **Zhipu BigModel**・**ModelScope**・**Vercel AI Gateway**・**AMD Lemonade**・**Apple oMLX** を含む 10 プラットフォーム統合キーチェーン保管庫に加え、**Ollama / LM Studio カスタムループバックポート** の永続保存に対応。 |
| **13 種の公式デスクトップスキル（8 言語 UI）** | 統一された **「スキルと練習」** パネル内で全 13 種の公式スキルを **8 言語 UI** にローカライズし、**正規英語 `SKILL.md` 定義** と **公式出自アイソレーション** を維持。 |
| **セキュリティと安定性の強化** | Broker 同期 **`460×280` 安全コーナー独立承認窓**（`MsgApprovalWindowBounds`）、**プローブ前の Windows `WDA_EXCLUDEFROMCAPTURE` 有効化**、**AB-BA デッドロック解消**、**8 言語 UAC &amp; システム固定 Polkit プライバシーフロア**、正規表現ゼロの全文字列 **`RedactUserHomePath`**、標準 **`Apache-2.0` `LICENSE`** を実装。 |

</details>

<details>
<summary><strong>v0.7.0 基盤ハイライト（フローティングアイランド・10 プラットフォームレジストリ・Issues #11 &amp; #12）</strong></summary>

`v0.7.0` では日常のデスクトップ体験を刷新し、**再設計されたフローティングアイランド（`260×44` LiveBar + `368px` IslandSheet + 8 行クイック設定）**、**4 ステップのオンボーディングと 1+3 AI セットアップ**、**10 プラットフォーム統一キーレジストリ＆読み取り専用 CLI サブスクリプションブリッジ**、**リアルタイム音声 RMS マスコット＆次世代オーバーレイモーション**、さらに **8 言語対応と macOS ディスプレイ認証修正（Issues #11 &amp; #12）** を提供します：

| 柱 | v0.7.0 の実装内容 |
| :--- | :--- |
| **フローティングアイランド &amp; 8 行クイック設定** | 常時アクセスできる **`260×44` 非フォーカス LiveBar**（`44×44` ミニオーブへ折りたたみ・画面端スナップ吸着・`IslandSheet` 展開時の自動非表示で二重バー重複ゼロ）と、フォーカス可能な **`368px` すりガラス `IslandSheet`**（動的返信高さ）。**8 行の即時反映クイック設定ドロワー**（AI、デスクトップスキル、音声とサウンド、安全性、アクセス、ショートカット、表示位置／ログイン時起動、詳細のライブ `Custom Instructions` &amp; `What you can say`）、**13 種のゼロ遅延（`0ms`）M1 安全ローカルコマンド**（英/中）、重複整理済みのネイティブトレイ／メニューバーを搭載。 |
| **4 ステップオンボーディング &amp; 1+3 AI セットアップ** | **`720×596` Deep-Dive Gauge** リニア 4 段階ガイド：`ようこそ`（シミュレーション＆3 秒オフラインサンドボックス）→ `権限`（Finder 表示＆テキストのみモード）→ `AI を選択` 1+3 ピッカー（言語連動ヒーローカード：中国語は Alibaba Cloud Bailian / 英語等は Google Gemini 4 Live、バックグラウンドローカルモデルダウンロード、**10 プラットフォーム API キーレジストリ**、**キー不要 CLI サブスクリプションブリッジ**）→ `練習` コーチカード＆統一 `CmdOrCtrl+Shift+Space` ショートカット。 |
| **10 プラットフォームキーレジストリ &amp; CLI ブリッジ（`!mas && !msstore`）** | 統一トランザクション型 **10 プラットフォームキーレジストリ**（`Bailian/DashScope`、`Google Gemini`、`OpenAI`、デュアルキー明確分離の `Volcengine Doubao`、`DeepSeek`、`Zhipu BigModel`、`ModelScope`、`OpenRouter`、`Vercel AI Gateway`、IPv6 IMDS を除外したオプトイン `AllowLANPlaintextHTTP` 対応 `Custom/LAN`）。`cmd/dive-runtime` 内のプロセス外読み取り専用 **CLI サブスクリプションブリッジ**（`Codex App-Server`、`OpenCode ACP`、`Claude Code`、`Pi RPC`、Tier-2 ACP）を `MsgCLIBridge`（`RoleUI` 専用）背後に隔離し、Mac App Store（`-tags=mygo_appstore,mas`）と Microsoft Store（`-tags=msstore`）ビルドからは完全除外（Gate 7：ストアバイナリ内 `os/exec` ゼロ）。 |
| **リアルタイム音声 RMS・エコー対策効果音・オーバーレイ演出** | ロックフリー原子的音声 RMS サイドタップで **9 状態マスコット＆ライブ波形**を駆動；`EchoGate` 制御のエコー安全効果音（`PlayCueFloat32`）；**WCAG AA（`>= 4.5:1`）** コントラスト検証済みテーマトークンと OS ネイティブ角丸／半透明表現；クリック透過の反転 **Spotlight スクリム**、二重ストローク描画、WCAG 適応番号バッジ（`1/2/3`）、**ゴーストカーソル＋クリックリップル**、2 段階 `Esc` 制御を実装。 |
| **セキュリティ・8 言語化・macOS ディスプレイ修正（Issues #11 &amp; #12）** | `cmd/dive-approval` を強化（単一箇所での有界 Unicode 制御文字／双方向文字／`U+2028`/`U+2029` エスケープ、fail-closed 切り詰め、`OnShow` 専用アーム開始、**8 言語完全対応**）。**Issue #11**：既定の AI チューター応答がシステム／UI 言語（`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`）に自動追従し、オンボーディング・クイック設定・トレイ・`dive-approval` を 8 言語化。**Issue #12**：切断済み `CGDirectDisplayID` ゴースト項目を切替／保存時に自動削除（透明警告表示付き）、`ShareFollowActive` フォールバック修正、ScreenCaptureKit 空ディスプレイ時の明確な診断案内、`--doctor` での許可済み／不足ディスプレイ ID 表示に対応。 |

</details>

<details>
<summary><strong>v0.6.0 の主な機能（デスクトップスキルエコシステム・Ed25519 署名・デュアルストア対応）</strong></summary>

`v0.6.0` では **デスクトップスキルエコシステム** を **[`dive.makeup/ja/skills`](https://dive.makeup/ja/skills)** で公開 —— **13 種の公式 Apache-2.0・読み取り専用（`guide_only` / `L0`）・スクリプトゼロの視覚ガイドパック** にオフライン **Ed25519 暗号署名検証**、**`agentskills.io` `SKILL.md` 互換**、対話型 **Record a Skill** を備え、さらに Mac App Store / Microsoft Store 向けの **デュアルストア準拠とチャネル分離パッケージング** を完了しました：

| 柱 | v0.6.0 の実装内容 |
| :--- | :--- |
| **デスクトップスキル（[`dive.makeup/ja/skills`](https://dive.makeup/ja/skills)）** | **13 種の公式 Apache-2.0・読み取り専用（`guide_only` / `L0`）・スクリプトゼロの視覚ガイドパック**（内蔵 Starter 6 種＋コミュニティカタログ 7 種）。**Adobe Photoshop、Figma、Blender、DaVinci Resolve、OBS Studio、VS Code、Docker Desktop、GitHub Desktop、Proxmox VE、Cloudflare Dashboard、WordPress、Microsoft Excel、Finder / エクスプローラー** に対応し、専用詳細ページ付きの **8 言語対話型 Web カタログ** を提供。 |
| **オフライン Ed25519 署名と改ざん防止** | 各リリースをオフライン **Ed25519 暗号署名**（`release.json.sig`）、単調増加のアンチロールバック **`release_seq`**、失効リスト、およびインストール前の **メモリ内 SHA-256 検証** で保護し、未署名・改ざんパックのディスク保存を遮断。 |
| **`SKILL.md` 互換・Record a Skill・双方向ナビ** | 標準 **`agentskills.io` `SKILL.md` 互換フォールバック**、ハッシュ紐付け承認付きの対話型 **Record a Skill** ドラフト記録、およびコントロールセンターと LiveBar での **双方向ステップ移動（前へ / 次へ / スキップ）＋ Dry-Run プレビュー** を実装。 |
| **デュアルストア準拠と同意ゲート** | 明示的な **サードパーティ製クラウド AI データ共有同意ゲート**（ワンクリック撤回対応；ローカル・サンドボックスは対象外）を追加し、ゼロテレメトリの **[プライバシーポリシー](https://dive.makeup/privacy)** と **[サポートセンター](https://dive.makeup/support)** を公開。 |
| **チャネル分離ストアパッケージング** | ビルドタグを厳密分離：**`-tags=mygo_appstore,mas`**（Mac App Store・**0-SPI ゲート**）および **`-tags=msstore`**（Microsoft Store・**PerMonitorV2 DPI マニフェスト**＋ **WACK 24/24** 検証済みパイプライン）。 |

</details>

<details>
<summary><strong>v0.5.0 – v0.5.3 の主な機能（5 バックエンドローカルエンジン・2× ズーム位置特定・OS 安全強化）</strong></summary>

`v0.5.3` では統一ローカルエンジンを **5 バックエンド（`内蔵 | Ollama | LM Studio | AMD Lemonade | Apple oMLX`）** へ拡張し、メインモデル・L1 判断・L2 視覚グラウンディング・L3 プランナー・独立 STT/TTS を一貫接続。さらに **2× ズームグラウンディングと読み取り専用 Classic `inspect_roi` / `inspect_region`**、**OS セキュリティ・ロック画面検出・Windows Unicode パス／ホームパス匿名化**、**Qwen 単一トランザクションツール照合・短音声誤爆防止確認・公式ホスト KV キャッシュキー** を実装しました：

| 柱 | v0.5.0 – v0.5.3 の実装内容 |
| :--- | :--- |
| **5 バックエンド統一ローカルエンジン（`v0.5.3`）** | **`内蔵 | Ollama | LM Studio | Lemonade（:13305、/v1 -> /api/v1 自動フォールバック）| oMLX（:8000）`** を全ロール＋ Lemonade Whisper/Kokoro・OpenAI TTS プリセットで統一サポート；ポート別ローカルキーチェーン隔離と定期 CDN 監視 `catalog-verify.yml` を追加。 |
| **OS 安全強化・2× ズーム位置特定・音声プロトコル強化（`v0.5.3`）** | macOS `primary+tab -> ctrl+tab`、`cmd/alt+tab` の L3 + `NeedsHand` 承認下限、無座標スクロールの承認前権威解決、承認後鮮度検証、3 状態ロック/スクリーンセーバー fail-closed 検出（AST 監視付き）、キャレット点滅フィルタ、Windows Unicode 短パスおよびホームパス匿名化；2× ズームクロップ（圧縮爆弾防御＋機密領域 fail-closed）と Classic `inspect_roi` / `inspect_region` 確定座標逆写像；無音 STT 合成プロンプト抑止、短音声確認トグル（8 言語停止語免除）、Qwen 単一トランザクション照合、マルチモニタ一括 LiveBar 視覚回避を実装。 |
| **統一ローカルエンジン・CDN 保護・UI 刷新（`v0.5.2`）** | メインモデルと L1/L2/L3 でローカルエンジンを統合しループバック認証情報を厳格隔離；HTTPS/443 CDN リダイレクト許可リスト・起動時 SHA-256 検証・閉域エラーコード `local_llm_err:*`（署名 URL 非漏洩）を実装；検証済み単一モデルカタログ、2 段階統一チップ高、16:10 マルチディスプレイ許可カードへ刷新。 |
| **Doubao リアルタイム & Responses API** | **`Doubao-Seed-Realtime-1.0`** JSON V3 ネイティブ対応（Volcengine Ark との厳格なキー分離・無音ミュート通知付き）および **OpenAI `/v1/responses`**（`store: false`）全経路対応。 |
| **純 Go Voice UX 全二重エンジン** | 統合 `MicArbiter` + Hands-Free 連続録音、2 段階アイドル節電（60 秒ソフトスリープ + 400ms Pre-roll 復帰／10 分ハード切断）、実験的 `CorrelatedEchoFilter`、4 状態 `TurnJudge`、自由テキストゼロの `SessionLedger` + `PoliteScheduler`、オフライン `--replay-turns` を搭載。 |
| **Master-Detail モデルスタジオ** | 左サイドバーで「必須メインモデル」と「任意拡張ロール（L1 / L2 / L3 / 音声 / ローカル / キー庫）」を明確分離。全ロールでカスタムモデル名入力と下書き接続テストに対応し、無料モデル枠ガイドへの導線も搭載。 |
| **内蔵ローカル LLM エンジン（ゼロキー）** | 管理型 `llama-server` ライフサイクル管理、ポート紐付け `0600` トークン認証、macOS パイプ EOF 親プロセス監視リーパーを搭載。軽量な **Thin 版** と即利用可能な **Bundled 版** の 2 形態で配布。 |
| **認証情報永続化と OS 品質向上** | API キー保存時の再起動消失を解消し、OpenAI 互換 L2 VLM グラウンダーを追加。macOS ウィンドウはデフォルトでスクリーンショット可能（任意のステルス保護切替対応）、Windows 全 GUI バイナリにネイティブマルチサイズアイコンを埋め込み。 |
| **多層防御セキュリティ (S01–S32)** | バイパス不能な **`window_close` ハードフロア**、信頼境界でのホットキー正規化、`<=150ms` 安定性検証 `VerifyTargetPatchStable`、任意の `<=24px` マウス微揺れデッドゾーンを標準装備。 |
| **8 言語ネイティブ UI** | 日本語を含む 8 言語に対応し OS 言語に自動追従。ネイティブ `ui.ShortcutRecorder` とオプトイン型の更新確認も内蔵。 |
| **コード署名ポリシー** | **[コード署名ポリシー（CODE_SIGNING_POLICY.md）](docs/CODE_SIGNING_POLICY.md)** を公開。macOS リリースでは Apple Developer ID 署名と公証を自動適用。`MITNC-1.0` はソースアベイラブル（非 OSI 認定）のため、将来の Windows 署名は商用/組織 Authenticode 証明書または Microsoft Store 署名を使用します。 |

</details>

---

## 動作フロー

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="プライバシー保護下の観察、視覚的案内、分離承認、いつでも即座に人間が引き継ぎ可能な 4 ステップワークフロー" />
</p>

- **自己汚染ゼロ**：macOS `SCContentFilter`、Windows `WDA_EXCLUDEFROMCAPTURE`、Linux Portal/X11 により自身の LiveBar や注釈オーバーレイをキャプチャ対象から除外し、自動自己汚染検出を併用。
- **プライバシーハードフロア**：パスワードマネージャー、OS 認証ダイアログ、SecureInput 入力欄、ロック画面、保護ターミナルにフォーカスが移ると自動一時停止・マスク。単一 PID 限定の **Private Mode** も搭載。
- **内蔵オフラインサンドボックス＆リプレイ**：API キー・ネットワーク不要で 3 種の練習ワークスペースとネイティブ GPU リプレイタイムラインを試用可能。

---

## ダウンロードと対応プラットフォーム

ビルド済みインストーラーは **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)** からダウンロードできます（Thin 版 / Bundled 版を提供）。

| プラットフォーム | アーキテクチャ | 配布形式 | ステータス |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **完全ネイティブ** — ScreenCaptureKit、CoreGraphics、AudioCapture、CGEventTap、任意 AX 位置特定；Apple Developer ID 署名＆公証済み |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **完全ネイティブ** — DXGI Desktop Duplication、HDR LUT トーンマッピング、`WDA` 除外、`SendInput`、Win32 UIA、低レベル入力フック |
| **Linux (Wayland &amp; X11)** | `amd64`, `arm64` | `-preview.deb`, `-preview.rpm`, `-preview.pkg.tar.zst`, `-preview.tar.gz`, AUR `divemakeup-bin` / `divemakeup` | **M1 読み取り専用 + ネイティブ Wayland/X11 M1.5 プレビュー（`CGO_ENABLED=0` `purego`）** — Wayland（Portal/PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal）&amp; X11（`libX11`/`libXrandr`/`XTEST`）、`evdev` 物理操作ガード、wlroots 8 変換幾何、`SO_PEERCRED` IPC、MCP 2.0。Arch Linux：`sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` または `yay -S divemakeup-bin`。 |

---

## クイックスタート

### 1. ローカルビルドと起動

必要環境：**Go 1.27.5**（`GOTOOLCHAIN=local`）。常に統合エントリポイント `dive-launcher` から起動してください（デフォルトは安全な M1 読み取り専用モード）。

```bash
# 全 7 バイナリをビルド
go build -o bin/ ./cmd/...

# Dive Makeup を起動（日本語 UI で開始）
./bin/dive-launcher --lang ja
```

### 2. 診断・ベンチマーク・オフライン評価・MCP 設定

```bash
# 完全読み取り専用のヘルスチェック（通信ゼロ・秘密情報出力ゼロ）
./bin/dive-launcher --doctor --json

# 内蔵マイクロベンチマーク（DSL パース p95、描画誤差、停止率）
./bin/dive-launcher --bench --json

# ネットワーク不要の決定論的評価スイート
./bin/dive-launcher --eval

# MCP stdio 設定を出力（対応: default, antigravity, agy, claude, cursor, codex, opencode, all）
./bin/dive-launcher --print-mcp-config --mcp-host antigravity
```

<details>
<summary><strong>開発者ゲート・ライセンス監査・ローカルパッケージング</strong></summary>

```bash
./scripts/check_gates.sh
./scripts/check_third_party_licenses.sh
VERSION=0.7.12 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## マルチプロセス多層隔離アーキテクチャ

Dive Makeup は MyGo ネイティブ GPU 界面と **Zero-MyGo 純 Go コア** を厳格に分離しています（全 6 ターゲット `darwin/windows/linux` × `amd64/arm64` で `CGO_ENABLED=0` ビルド）。

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Dive Makeup マルチプロセス多層防御隔離アーキテクチャ" />
</p>

| バイナリ | 役割 | ハード隔離ゲート |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | 統合起動エントリポイント、モード統括、ローカル LLM 管理、`--doctor`/`--bench`/`--eval`/`--mcp-stdio` | Zero-MyGo (Gate 1)、Broker/Executor/Store/SQLite 非リンク (Gate 2e) |
| `cmd/dive` | ネイティブ GPU 読み取り専用 UI、オンボーディング、モデル管理、LiveBar、ホワイトボード、リプレイ | ADR-0002/0004 許可リスト、AST Gates 2b–2d、書き込み・直接 IPC ゼロ |
| `cmd/dive-broker` | 単一 `SafetyBroker`、OS ピア認証 + HMAC-SHA256 IPC、OS 実行器、`ActionJournal`、SQLite WAL | Zero-MyGo (Gate 1)、Fail-Closed テイクオーバー監視＆対象検証 |
| `cmd/dive-approval` | 最小構成の独立承認ウィンドウ（末尾閲覧 + 350ms アーム済みマウス押下・解放のみ許可） | DSL/UI/`uiclient`/Broker/Executor/Store 完全非リンク (Gate 3) |
| `cmd/dive-supervisor` | Broker 監視＆クラッシュ時の `InputLedger` キー/ボタン強制解放 | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | デュアルエンジン提案器（Realtime + Classic プランナー、L0–L3 判断、AX/SoM/VLM グラウンディング） | Zero-MyGo (Gate 1)、Broker/Executor/Store 非リンク (Gate 2e) |
| `cmd/dive-mcp` | 公式 Go MCP SDK（`stdio` + ローカル HTTP/SSE）サーバー、Observe-First ガード＆`<15ms` 停止 | Zero-MyGo (Gate 1)、stdout 純粋 JSON-RPC |

---

## QA・ファジング・実機 E2E

```bash
make fuzz FUZZ_TIME=10s
make bench
make visual-offline
```

実機 OS での自動化検証（Windows 11 `pywinauto`、macOS `CGWindow`/`AXUIElement`、Ubuntu X11/Wayland、`@midscene/computer` 探索テスト）の詳細は **[`qa/README.md`](qa/README.md)** をご覧ください。

---

## ロードマップ

| マイルストーン | ステータス | 内容 |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | 提供済み | マルチプロセス隔離（`ADR-0001`–`0006`）、M1 読み取り専用＆M1.5 `SafetyBroker`、4 層モデルスタジオ、5 バックエンドローカルエンジン、Doubao/Responses、MCP 2.0、Linux M4、S01–S32 防御 |
| **`v0.6.0`** | 提供済み | **デスクトップスキルエコシステム**（`dive.makeup/ja/skills`、13 種の署名済み視覚パック、`SKILL.md` 互換、Record a Skill）＆ **デュアルストア準拠／パッケージング**（同意ゲート・MAS 0-SPI・MS Store WACK 24/24） |
| **`v0.7.0`** | 提供済み | **フローティングアイランド（`260×44` + `368px` IslandSheet）＆ 8 行クイック設定**、4 ステップオンボーディング＆ 1+3 AI 設定、10 プラットフォームキーレジストリ、読み取り専用 CLI ブリッジ（`!mas && !msstore`）、音声 RMS マスコット＆オーバーレイ演出、8 言語化 `dive-approval`、**Issues #11 &amp; #12** 修正 |
| **`v0.7.1` – `v0.7.2`** | 提供済み | **Windows 11 真透過フローティングアイランド＆ `44×44` MiniOrb 合成**、**対称 2+2 モデル設定**、**10 プラットフォーム OS キーチェーン** + カスタムループバックポート永続化、**13 種の公式デスクトップスキル（8 言語 UI）**、Broker 同期 `460×280` 承認（`MsgApprovalWindowBounds`）、プローブ前 `WDA_EXCLUDEFROMCAPTURE`、AB-BA デッドロック解消、8 言語 UAC/Polkit フロア、正規表現ゼロ `RedactUserHomePath`、標準 `Apache-2.0` `LICENSE` |
| **`v0.7.3`** | 提供済み | **Linux M1 ネイティブ読み取り専用キャプチャ（Issue #14、`purego`・`CGO_ENABLED=0`、M1.5 は Preview/計画中）**、待機時マイク自動開始、`ProxyFromEnvironment`、ハングルフィラー防護、推論モデル `max_tokens` 拡張、UTF-8 BOM 対応、Gemini Live `mediaResolution`、GitHub 403/429 フォールバック、`cloudflare/circl v1.6.3` |
| **`v0.7.4`** | 提供済み | **ロゴ呼応 AI アクションカーソル＆270° ガイドリング**（M1 ゴーストカーソル + M1.5 リアルタイム実行フィードバック）、ゼロ平文 `入力中` バッジ、4 段階モーション強度、8 言語バッジ |
| **`v0.7.5`** | 提供済み | **LiveBar 制御実行 E2E**（`dive-runtime -stdin-bootstrap` + 永続 `MsgActionResult` 継続 + ベンダー Chat/VL フォールバック）、**Qwen3.8-Omni-Flash-Realtime** ネスト `tools` + 実 `ApplyResultCh` 確認 + 反ハルシネーション、`LocalLLMManager.CancelDownload` 即時中止、8 言語オフラインサンドボックス（25px オフセットゼロ）、macOS 純透過 LiveBar / QuickInput、コントロールセンターのモードピル |
| **`v0.7.6`** | 提供済み | **直接配布ビルドで AI 自動操作を既定化**（`controlled_exec` + `ApprovalTierRelaxedSafe`・`SafetyBroker` 下限厳守・MAS は読み取り専用）、**ワンクリックモード切替**（LiveBar/QuickInput バッジ・QuickSettings 3 セグメント・コントロールセンターカード）、**実行モード自動スクリーンショット**（ループバックまたは `&lt;provider&gt;:screen` 同意・`ax_only` 尊重）、**macOS アクセシビリティ/入力監視のワンクリック許可導線**（許可リスト IPC + 即時再試行）、および **アトミック `policyRevision` / fail-closed 設定復旧 / `--mcp-stdio` tier / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID` 強化** |
| **`v0.7.8`** | 提供済み | **10x Skydive 実行エンジン**（Broker 監査 `open_url`/`open_app` `<100ms`、`actions[1..4]` バッチ、Top-40 AX `element_id`、マルチシグナル `PostVerifier`、無変化遮断器、単一キービジョン既定）、**FluidCursor 2D コメット**（`0ms` 270° 思考リング、`240–1050 px/s` 残像融合、5 形状、控えめな引き継ぎトースト、実験的 Windows Direct System FluidCursor）、**リアルタイム音声実行**（Qwen Omni/OpenAI Realtime `0ms`、`<30ms` 8 言語音声停止、確認再開、Whisper フォールバック、ライブタイマー）、**クロスプラットフォーム強化**（macOS `excludingApplications`、`UCKeyTranslate` AZERTY/QWERTZ/Dvorak、Windows デュアルモニター待機、Linux 純 Go Wayland/X11 + `evdev` ガード）＆ **`MITNC-1.0`** *（`v0.7.7` を統合）* |
| **`v0.7.9`** | 提供済み | **4 モード操作安全**（VM 向け `Full Auto`＋物理ポインタ確認ガード、ストレスフリー `AI Auto`、フローティングバー設定初回画面＆`dive-approval` 内 4 モード切替、8 言語対応）、**60fps マウス追従 AI カーソルコンパニオン**（発光アロー＋2D コメット＋フェーズピル、`28ms` ポーリング、アイドル `0%`）、**Windows 11 MSIX &amp; `--mcp-stdio` プール強化（`#16`）**（`FindFirstFile` リパースタグ検証、セッション別 SQLite/`InputLedger` 分離＋`--data-dir`/`DIVE_DATA_DIR`、1000Hz フックキュー）、**OpenCode Go プリセット＆推論モデル互換（`#17`）**（`opencode.ai/inference/go/v1`、5 プリセット＋カスタム、匿名 `x-opencode-session`、推論抑制＆`<think>` 除去、2048 トークン / 45s、テキスト＋Top-40 AX）＆ **macOS 承認後フォーカス復帰・パッチ許容度＆トラックパッド強化（`#18`）**（RPC 前即時終了、`TargetRevision` 耐性、`240x108` RGB 検証＆90ms 待機、ダイアログ内微小ドラッグ除外） |
| **`v0.7.10`** | 提供済み | **全二重音声 4 点ガード**（投機音声/書き起こしゲーティング、`0.15` 相槌ダッキング、率直な失敗通知＆オンセット保護）、**9 ライン方向スクロール検証＆120ms 安定待機**（画素相関で逆方向・無反応を検出）、**`One window only` スコープロック＆5 行自己診断**（`ipc.MsgSetWindowLock`・サニタイズ済み `locked_app_label`）、**チャンク入力物理キー譲渡＆`GetWindowBand` UAC 譲渡**（`DispatchedRunes`・意味的リプレイ防止）、**MCP Observe-First（`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`）・クールダウン・コスト HUD・OpenAI `Priority`** ＆ **`SenseVoice-Small int8`（~166 MB）オフライン音声**（`sherpa-onnx` `v2.0.4`、Direct ビルド） |
| **`v0.7.11`** | 提供済み | **音声入力＆リアルタイム再接続刷新**（タップ `&lt;300ms`/ホールド `&gt;=300ms` 両対応、制御実行待機中の青い `[🎤]` 常時表示、準備/聴取/書き起こし 3 段階表示、アイドル WebSocket 回収＆自動再接続、未保存下書き自動同期、Bailian/Qwen キー相互フォールバック＆`IssueCaptureTransientBusy` 分離）＆ **ブラウザ/macOS 安定性（`#18`）**（HTTP+CLI Bridge 別名正規化＆原子マイクロバッチ検証・2 回ゼロスクショ再試行、非ロック `ErrObservationChanged` 再試行 `60→110→160ms`、macOS ステージマネージャシェル除外＋`"desktop"` 起動＋2 回 `Bounds` 安定判定、ロックダウンモード `AXFrontmost`＆`LDMGlobalEnabled` 診断、`220ms` クリック再サンプリング遮断） |
| **`v0.7.12`** | **提供済み（最新）** | **3 層ブラウザ指定 `open_url` ルーティング**（明示 `Action.App`、`SafetyBroker` 前面ブラウザ継承 `1 A`＋`LastOpenedBrowser` 記憶、全体アンカー複合マイクロコマンド）、**`windowLock` の `open_url` 遮断＆信頼済みブラウザ起動**（引用符拒否、macOS `-b &lt;BundleID&gt;`、Windows `HKLM`/固定パス、Linux 非同期起動）、**macOS `proc_pidpath` ロケール非依存検出**、**HTTP `413` 適応的再試行**＆**ネイティブ `node24` CI＋Gate 0** |
| **`v0.8` – `v0.9`** | 計画中 | タスク単位暗号化コンテキストメモリ、**`Dive Runtime`** ヘッドレス Go SDK ＆ **`Dive Benchmark`** 再現可能な公開評価ベンチマーク |
| **`v1.0`** | 計画中 | クロスプラットフォーム安定版認定、第三者セキュリティ監査＆各ストア・パッケージマネージャー配信 |

---

## 設計記録とコンプライアンス

Dive Makeup は AGPL・GPL・未許諾・プロプライエタリコードを一切含まない **100% クリーンルーム `MIT + NO CLAUDE License (MITNC-1.0)`**（`LicenseRef-MITNC-1.0`、ソースアベイラブル：Anthropic, PBC とその関連会社・クローラー・学習パイプラインを除くすべての利用者に MIT 相当の権限を許諾）実装です。過去のリリース **`v0.2.0`–`v0.7.6`** は引き続き元の **Apache-2.0** ライセンスが適用され、サードパーティ依存関係は [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md) に記載の各ライセンスを維持します。

- [デスクトップスキルカタログ（`dive.makeup/ja/skills`）](https://dive.makeup/ja/skills)
- [プライバシーポリシー（`dive.makeup/privacy`）](https://dive.makeup/privacy)
- [サポートセンター（`dive.makeup/support`）](https://dive.makeup/support)
- [Glacier Ceramic &amp; Liquid Glass デザイン仕様](docs/DESIGN.md)
- [プロダクトロードマップ（`v0.7.12` – `v1.0`）](docs/ROADMAP.md)
- [ADR-0001: アーキテクチャベースライン](docs/adr/0001-architecture-baseline.md)
- [ADR-0002: M1 読み取り専用境界](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: M1.5 制御実行と SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: 統合マルチプロセスランチャーと RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005: M1.5 任意アクセシビリティ境界](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006: オプトイン CLI サブスクリプションブリッジ信頼境界](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Clean-Room 由来とコンプライアンス](docs/CLEANROOM.md)
- [コード署名ポリシー](docs/CODE_SIGNING_POLICY.md)
- [Microsoft Store 7.20 開示ドラフト](docs/compliance/ms-store-7.20-draft.md)
- [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)

> **商標および独立性に関する注記**：*Skydive* および *ChatGPT* は OpenAI の製品・商標です。**Dive Makeup** は独立して開発されたクリーンルーム `MITNC-1.0` ソースアベイラブルの Skydive 代替プロジェクトであり、OpenAI との提携・協賛・承認関係はありません。
