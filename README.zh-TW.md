<div align="center">

<p>
  <a href="./README.md">English</a> · <a href="./README.zh-CN.md">简体中文</a> · <strong>繁體中文</strong> · <a href="./README.ja.md">日本語</a> · <a href="./README.ko.md">한국어</a> · <a href="./README.de.md">Deutsch</a> · <a href="./README.es.md">Español</a> · <a href="./README.fr.md">Français</a>
</p>

<p>
  <img src="./docs/assets/readme/zh/hero.svg" width="100%" alt="Dive Makeup — 原始碼可用跨平台 Skydive 替代方案，100% 原生 Go 即時螢幕教學夥伴與可控 AI 桌面協作引擎" />
</p>

<p>
  <strong>原始碼可用跨平台 Skydive 替代方案（Skydive Alternative）</strong>——100% 純 Go + MyGo 原生 GPU 即時螢幕教學夥伴與可控 AI 桌面協作引擎，原生支援 macOS 14+、Windows 10/11 與 Linux（Wayland &amp; X11）。
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/%E5%AE%98%E7%B6%B2-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="官網 dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="最新版本" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI 狀態" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/%E9%A0%90%E8%A8%AD%E6%A8%A1%E5%BC%8F-M1%20%E5%94%AF%E8%AE%80%E6%95%99%E5%AD%B8-059669?style=flat&labelColor=ECFDF5" alt="預設 M1 唯讀教學" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#為什麼選擇-dive-makeup-作為-skydive-替代方案">Skydive 替代對比</a> ·
  <a href="#產品真實截圖">產品截圖</a> ·
  <a href="#v0712-核心升級">v0.7.12 升級亮點</a> ·
  <a href="https://dive.makeup/zh-tw/skills">技能目錄</a> ·
  <a href="#下載與平台支援">下載安裝</a> ·
  <a href="#快速上手">快速上手</a> ·
  <a href="#多程序縱深隔離架構">架構與安全</a> ·
  <a href="#品質保證模糊測試與實機-e2e">品質與驗證</a> ·
  <a href="#路線圖">路線圖</a> ·
  <a href="#架構決策與合規文件">合規文件</a>
</p>

</div>

---

> [!WARNING]
> **官方網域與安全風險聲明**
>
> **[https://dive.makeup](https://dive.makeup)** 是 Dive Makeup **唯一**的官方網站，**[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** 是**唯一**官方原始碼倉庫與發佈管道。
>
> `divemakeup.cn`、`divemakeup.com` 及其他任何近似網域均**非本專案網域**，與本專案無任何關聯，可能存在**惡意程式碼、竄改安裝包或詐騙風險**。請務必僅透過 [GitHub Releases](https://github.com/web-casa/divemakeup/releases) 或官方網站 [https://dive.makeup](https://dive.makeup) 下載，並核對 `SHA256SUMS.txt` 校驗值。

## 為什麼選擇 Dive Makeup 作為 Skydive 替代方案？

如果您喜歡 **OpenAI Skydive** 的即時螢幕畫圈指引與語音桌面協作體驗，但希望在 **Windows 10/11**、**macOS 14+** 與 **Linux** 上開箱即用，或需要 **原始碼可用且可稽核**、**自帶 API Key（BYOK）自由選模型** 與 **$0 內嵌本地模型教學**，**Dive Makeup** 正是為此潔淨室從零打造的 **Skydive 替代方案**：

| 對比維度 | OpenAI Skydive（閉源商業版） | Dive Makeup v0.7.12（原始碼可用跨平台替代方案） |
| :--- | :--- | :--- |
| **系統支援** | 首發僅限 macOS 26+ | **macOS 14+ (`arm64`/`amd64`)**、**Windows 10/11 (`amd64`/`arm64`)**、**Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **授權與架構** | ChatGPT 內嵌閉源用戶端 | **100% 潔淨室 MITNC-1.0**（`LicenseRef-MITNC-1.0`，原始碼可用）純 Go + MyGo `v1.0.0-beta.14` 原生 GPU（約 30 MB 記憶體，零 Electron / WebView） |
| **模型與費用** | 綁定 ChatGPT Pro / Business Premium | **雙欄大師模型中心 + 5 後端本地引擎** — 即時多模態（通義千問 / Gemini Live / OpenAI `gpt-realtime-2.1` / 豆包 / 自訂）、L1 決策、L2 視覺定位（AX/UIA + SoM + VLM）、L3 規劃，以及內建 / Ollama / LM Studio / Lemonade / oMLX |
| **桌面技能生態** | 封閉工作流程 | **13 套官方簽章視覺技能**（[`dive.makeup/zh-tw/skills`](https://dive.makeup/zh-tw/skills)）— MITNC-1.0（`v0.6.0`–`v0.7.6` 歷史版本為 Apache-2.0）、唯讀（`guide_only` / `L0`）、零腳本，支援離線 Ed25519 驗簽、`agentskills.io` `SKILL.md` 相容與 **錄製技能** |
| **預設權限邊界** | 預設高權限桌面控制 | **M1 預設唯讀教學**（編譯期零寫入依賴，顯式二次確認開啟 M1.5，第三方雲端 AI 資料共用同意門禁，完整 **S01–S32** 安全矩陣） |
| **開放 Agent 生態** | 封閉執行期 | **MCP 2.0（`stdio` + 本地回環 HTTP/SSE）**，支援先觀察後行動守衛、`<15ms` 搶占急停、LIFO 復原堆疊與 SQLite WAL VFS |

---

## 產品真實截圖

以下截圖全部擷取自 Dive Makeup `v0.7.12` 在真實 macOS（2× Retina CoreText 原生字體）與 Windows 11 24H2（Direct3D 11）上的實際運作畫面：

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/macos-real-desktop.png" width="100%" alt="Dive Makeup 懸浮控制列運行在真實 macOS 桌面" />
      <br /><sub><strong>macOS 實機桌面（2× Retina）</strong> — 原生選單列 + 透明懸浮 LiveBar 控制列與控制中心</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/windows-real-desktop.png" width="100%" alt="Dive Makeup 運行在真實 Windows 11 24H2 桌面" />
      <br /><sub><strong>Windows 11 24H2 實機桌面（D3D11）</strong> — 原生真透明懸浮靈動島 + 最小權限引導頁</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/onboarding-models.png" width="100%" alt="Dive Makeup 對稱 2+2 模型設定新手引導" />
      <br /><sub><strong>對稱 2+2 模型設定（新增）</strong> — 多模型 AI 平台、唯讀 CLI 訂閱橋接、5 後端本地引擎與標準 API Key</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/skills-practice.png" width="100%" alt="Dive Makeup 8 語系桌面技能與練習面板" />
      <br /><sub><strong>8 語系桌面技能與練習（新增）</strong> — 13 套官方簽章視覺技能 + 錄製技能（Record a Skill）</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-cli-bridge.png" width="100%" alt="Dive Makeup 唯讀 CLI 訂閱橋接面板" />
      <br /><sub><strong>CLI 訂閱橋接（新增）</strong> — 唯讀實測校驗 Codex、OpenCode、Claude Code、Pi 與 Tier-2 CLI（官網 Direct 版）</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-models.png" width="100%" alt="Dive Makeup 控制中心主模型與一鍵場景畫像" />
      <br /><sub><strong>雙欄大師模型工作室（必填主模型）</strong> — 通義千問、Gemini Live、OpenAI Realtime、豆包即時語音與自訂 / Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-decision.png" width="100%" alt="Dive Makeup 進階分工與 L1 決策、L2 定位、L3 規劃路由設定" />
      <br /><sub><strong>進階分工（L1 / L2 / L3）</strong> — 獨立配置 L1 決策路由、L2 視覺定位、L3 深度規劃與語音鏈路</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-local-engine.png" width="100%" alt="Dive Makeup 5 後端本地推理引擎（內建 llama-server / Ollama / LM Studio / Lemonade / oMLX）" />
      <br /><sub><strong>統一 5 後端本地推理引擎</strong> — 受控 <code>llama-server</code>（Thin / Bundled）+ 自動偵測 Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-grounding.png" width="100%" alt="Dive Makeup 10 平台服務商金鑰保險庫" />
      <br /><sub><strong>10 平台 OS 金鑰庫</strong> — 全部 API Key 統一存放於系統憑證庫，支援逐項連通性測試</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-permissions.png" width="100%" alt="Dive Makeup 螢幕與權限視覺化多顯示器卡片" />
      <br /><sub><strong>螢幕與權限中心</strong> — 視覺化多顯示器逐屏授權，絕不越權擷取未授權螢幕</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/isolated-approval.png" width="100%" alt="Dive Makeup M1.5 460×280 安全角獨立隔離審批視窗" />
      <br /><sub><strong>460×280 安全角獨立審批窗</strong> — 獨立程序運行，透過 <code>MsgApprovalWindowBounds</code> 同步 + 350ms 武裝點擊確認</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/replay-timeline.png" width="100%" alt="Dive Makeup 原生 GPU 回放時間軸" />
      <br /><sub><strong>原生 GPU 回放時間軸</strong> — 脫敏步驟逐幀回放與標註層同步投影</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>更多 2× Retina 實機畫面（首次引導、離線沙盒、隱私防線與一般設定）</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/onboarding-welcome.png" width="100%" alt="Dive Makeup 首次歡迎引導頁" />
      <br /><sub><strong>零門檻首次引導</strong> — 預設 M1 唯讀教學說明與零金鑰離線練習沙盒入口</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/onboarding-practice.png" width="100%" alt="Dive Makeup 3 套內建離線沙盒" />
      <br /><sub><strong>3 套內建離線沙盒</strong> — 零 API 金鑰開箱體驗即時畫圈指引與結果核驗</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-privacy.png" width="100%" alt="Dive Makeup 隱私與預算護欄設定" />
      <br /><sub><strong>隱私與預算防線</strong> — 密碼管理器自動暫停擷取、單應用 Private Mode 與每日費用上限</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh-tw/control-center-general.png" width="100%" alt="Dive Makeup 一般設定（8 語系、外觀、懸浮列停靠與快捷鍵）" />
      <br /><sub><strong>一般設定</strong> — 8 語系介面切換、淺色/深色/跟隨系統主題、懸浮列停靠與全域快捷鍵</sub>
    </td>
  </tr>
</table>

</details>

---

## v0.7.12 核心升級

`v0.7.12` 帶來 **三層精準瀏覽器 `open_url` 路由**、**`One window only` 單視窗鎖 URL 邊界加固**、**macOS `proc_pidpath` 本地化免疫辨識**、**HTTP `413` 自適應縮圖重試** 與 **原生 `node24` GitHub Actions 工作流與 Gate 0 門禁**，延續 `v0.7.11`：

| 支柱 | v0.7.12 亮點 |
| :--- | :--- |
| **三層精準瀏覽器 `open_url` 路由** | `domain.Action.App`（僅限 `ActionOpenURL`）打通 Planner（HTTP + CLI Bridge）、MCP `divemakeup_propose_action` 與 0-Token 微指令；支援 `SafetyBroker` 持鎖即時前景瀏覽器繼承（`1 A`）與 `CheckpointState` 同任務 `LastOpenedBrowser` 記憶；全串錨定 `^...$` 複合微指令拒絕尾部多步子句避免截斷使用者意圖。 |
| **單視窗鎖防逃逸與可信瀏覽器啟動** | 開啟 `One window only`（`windowLock`）時同步攔截 `ActionOpenURL`（`ErrWindowLockActionOutsideScope`）；`ValidateOpenURLTarget` 拒絕原始 `"` 與 `\`（保留 `%22`）；macOS 強制走 `/usr/bin/open -b &lt;BundleID&gt;`、Windows 僅解析 `HKLM`/系統固定路徑（拒絕 `HKCU`/`LookPath`/重解析點）、Linux 校驗 `EvalSymlinks` 後非同步啟動。 |
| **本地化免疫視窗辨識** | macOS 透過唯讀 `proc_pidpath` + `Info.plist` 解析 `CFBundleIdentifier`（依 `(pid, startNano)` 快取、免 `NSRunLoop`、零私有 SPI），在繁中/德文/日文系統穩定辨識瀏覽器；Linux X11 快取 `/proc/&lt;pid&gt;/exe` 基名防 `WM_CLASS` 偽造。 |
| **HTTP `413` 自適應縮圖單次重試** | `OpenAICompatPlanner`、`AnthropicCompatPlanner`、`OpenAIResponsesPlanner` 收到 HTTP `413` 時執行最多 1 次純 Go JPEG 降質/降取樣重試，優先保 1:1 座標並在降取樣後自動反投影座標。 |
| **原生 `node24` CI/Release 與 Gate 0 門禁** | 全部 4 個工作流升級至原生 `node24`（`checkout@v7`、`setup-go@v7`、`upload-artifact@v7`、`download-artifact@v8`），`release.yml` 原樣讀取 `docs/releases/${TAG}.md`（禁 `..` 穿越、零 shell 插值），`scripts/check_gates.sh` Gate 0 內建自測強制校驗。 |

<details>
<summary><strong>v0.7.11 核心升級回顧（語音輸入與即時重連重構、Issue #18 瀏覽器與 macOS 可靠性）</strong></summary>

`v0.7.11` 帶來 **語音輸入與即時重連系統性重構** 以及 **GitHub Issue `#18` 瀏覽器與 macOS 桌面自動化可靠性專項**，延續 `v0.7.10` 的全雙工語音四件套守衛、9 線捲動校驗、單視窗鎖定、MCP 先觀察、`SenseVoice-Small int8` 與 **`MITNC-1.0`**：

| 支柱 | v0.7.11 亮點 |
| :--- | :--- |
| **輕點切換 + 長按對講雙模語音** | `LiveBar` 右側 `[🎤]` 升級為輕點（`&lt;300ms` 鎖定持續聆聽，切換視窗邊指邊說不斷麥，附 45s 安全看門狗與靜音斷句 VAD）+ 長按（`&gt;=300ms` 放開送出）；修復受控執行空閒態 `[🎤]` 消失問題，藍色 `[🎤]` 常駐可點。 |
| **三段式語音回饋與無感重連** | 新增 **準備語音 → 即時聲波聆聽 → 正在辨識** 三段式本地化狀態，消除開頭吞字與說完空窗期；雲端即時 WebSocket（Qwen Omni / OpenAI Realtime / Gemini Live / 豆包）空閒靜默回收並按需自動重連，重試自動同步控制中心未儲存草稿，百煉/千問 DashScope 金鑰同源備援，並區分 `IssueCaptureTransientBusy` 與 `IssueNetworkDisconnected`。 |
| **Planner 別名正規化與原子微批預校驗（`#18`）** | HTTP 與 CLI Bridge 共用必填欄位別名回退（`url`/`href`/`app`/`app_name`/`target`/`value` → `text`，嚴格執行原始 `ValidateOpenURLTarget`/`ValidateOpenAppTarget` 校驗），接觸 `SafetyBroker` 前完成整批原子預校驗，支援最多 2 次零額外截圖內聯修正重試。 |
| **非持鎖 `ErrObservationChanged` 有界重試（`#18`）** | `Observer` 釋放 `capMu` 鎖後以 `60ms → 110ms → 160ms` 退避重試瞬態擷取變化，隱私阻斷（`ErrCaptureBlockedSensitive`）立即 fail-closed 短路，並修復 `coldRetryUsed` 消耗順序。 |
| **macOS 幕前調度與鎖定模式加固（`#18`）** | 過濾 `WindowManager`/`Dock` 殼層並支援最小權限 `"desktop"` 喚醒路由（僅放行非指標 `ActionOpenApp`/`ActionOpenURL`/啟動熱鍵，指標動作保持 fail-closed）與雙次 `WindowID` + `Bounds` 沉降；鎖定模式新增 `AXFrontmost` 置頂回退與 5 行「檢查我的電腦」第 3 行唯讀 `LDMGlobalEnabled` 診斷。 |
| **`220ms` 輕點擊非同步複採樣熔斷（`#18`）** | 非 L3 普通點擊首次無變化時等待 `220ms` 複採一幀，支援軟無變化續行（`OutcomeSubmittedUnverifiedContinued`）並注入防重複點擊提示；連續無變化即觸發 `RunPausedUnchangedScreen` 熔斷暫停。 |

</details>

<details>
<summary><strong>v0.7.10 核心升級回顧（全雙工語音守衛、9 線捲動校驗、單視窗鎖定、MCP 先觀察與 SenseVoice-Small）</strong></summary>

## v0.7.10 核心升級

`v0.7.10` 推出 **全雙工語音四件套守衛**、**9 線方向捲動校驗與 120ms 沉降**、**「僅限單一視窗」作用域鎖定與 5 行「檢查我的電腦」自診斷**、**分塊輸入實體按鍵讓位與 Windows `GetWindowBand` UAC 讓位**、**MCP 先觀察後行動（`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`）、冷卻回退、會話成本 HUD 與 OpenAI `Priority` 檔位**，以及 **`SenseVoice-Small int8`（~166 MB）離線語音辨識**，延續 `v0.7.9` 的 4 檔操作安全、60fps 游標伴侶、OpenCode Go 預設與 **`MITNC-1.0`**：

| 支柱 | v0.7.10 亮點 |
| :--- | :--- |
| **全雙工語音四件套守衛** | 動作執行期間的投機音訊/轉寫閘門（`MaxSpeculativeAudioFrames=125` / `MaxSpeculativeTranscriptChunks=512`）、附和音壓低（`AudioDuckGain=0.15`）、誠實動作失敗提示與起音保護（`onset guard`），讓免持插話更穩健。 |
| **9 線方向捲動校驗與 120ms 沉降** | 平行 9 條掃描線像素相關性檢測（`verified` / `reversed` / `no_directional_shift` / `inconclusive_low_contrast`），搭配 120ms 捲動後沉降校驗，即時識別無變化或反向捲動。 |
| **「僅限單一視窗」鎖定與 5 行自診斷** | 僅限 `RoleLauncher` 的 `ipc.MsgSetWindowLock` 將執行嚴格鎖定至目前目標視窗（即使在 `full_auto` 下仍攔截 `open_app`、跨視窗聚焦與 `Alt+Tab`/`Cmd+Tab`，僅暴露脫敏 `locked_app_label`），並提供 5 行「檢查我的電腦」自診斷快速排錯。 |
| **分塊輸入實體按鍵讓位與 `GetWindowBand` UAC 讓位** | 分塊文字派發配合即時實體按鍵中斷追蹤（`DispatchedRunes`、`ProgressUnconfirmed` 與語意防重放），以及 Windows `GetWindowBand` 高權限/UAC 彈窗偵測與安全讓位。 |
| **MCP 先觀察、冷卻回退、成本 HUD 與 OpenAI `Priority`** | 新增第 9 個 MCP 工具 `divemakeup_observe` 簽發 30s 一次性 `obs-...` 權杖（即使在 `full_auto` 下亦強制隱私脫敏）並支援 `observe: true` 內嵌下一幀觀察、`--print-mcp-config --mcp-host antigravity|agy|claude|cursor|codex|opencode|all`、暫時性錯誤冷卻回退（HTTP 429/502/503/504/529 與逾時）、奈美元會話成本 HUD 與 OpenAI `Priority` 檔位。 |
| **`SenseVoice-Small int8`（~166 MB）離線語音** | 釘扎 SHA-256 的 `sherpa-onnx`（`v2.0.4`，`Apache-2.0`）零連接埠本地多語種離線語音辨識模型（僅限官網 Direct 建置；MAS/MSStore 建置停用）。 |

</details>

<details>
<summary><strong>v0.7.9 回顧（4 檔操作安全模式、60fps 游標伴侶、OpenCode Go 與 #16/#17/#18 修復）</strong></summary>

`v0.7.9` 推出 **4 檔操作安全模式（虛擬機專用 `全開放 Full Auto` + 零打擾 `AI 自動` + 懸浮列與審批視窗內嵌切換器）**、**Opensky / Freefall 60fps 滑鼠跟隨 AI 游標伴侶**、**Windows 11 MSIX 與多實例 `--mcp-stdio` 連線池強化（`#16`）**、**原生 OpenCode Go 多模型預設與推理模型深度相容（`#17`）** 以及 **macOS 審批後焦點恢復、像素補丁容差與觸控板防誤觸強化（`#18`）**，延續 `v0.7.8` 的 10x Skydive 引擎、單條合一絲滑互動、FluidCursor、即時語音直達與 **`MIT + NO CLAUDE License (MITNC-1.0)`**：

| 支柱 | v0.7.9 亮點 |
| :--- | :--- |
| **4 檔操作安全模式與內嵌切換器** | 新增虛擬機與沙盒專用 **`全開放`（`full_auto`）** 檔位：終端機、安裝、刪除、跨應用及未遮蔽虛擬機密碼/管理員提示 100% 零審批直通（搭配防按鍵注入的實體指標確認守衛，保留 `<15ms` `Esc` / `[■ 停止]` / 語音 `"停"` 急停與鎖屏 fail-closed 保護）；零打擾 **`AI 自動`（`relaxed_safe`）**：開啟日常應用與瀏覽器（`open_app "Safari"`、`Notes`、`VS Code`）、切換視窗（`Cmd+Tab` / `FocusWindow`）、關閉分頁（`Cmd+W`）及跨應用點擊在網頁污染會話中亦零彈窗流暢執行，僅針對真實終端機、付款、破壞性刪除、密碼管理器或完全結束應用跳出提示；並於 **懸浮列設定首頁** 與 **獨立 `dive-approval` 審批視窗** 內嵌一鍵 4 檔選擇器（`全開放 | AI 自動 | 逐項詢問 | 唯讀`），支援 8 語系即時響應。 |
| **60fps 滑鼠跟隨 AI 游標伴侶** | 開箱即用支援 macOS、Windows 與 Linux 的 60fps 滑鼠跟隨 AI 游標伴侶：AI 思考或執行期間，發光箭頭 + 2D FluidCursor 彗尾飄帶 + 即時狀態膠囊（`思考中...` / `點擊` / `輸入` / `✓`）追蹤即時滑鼠並平滑滑向目標控制項（含零游標 macOS `AXPress` 直點），搭配 `28ms` 快速視覺輪詢，閒置時完全隱藏（`0%` 閒置負載）。 |
| **Windows 11 MSIX 與多實例 `--mcp-stdio` 池強化（`#16`）** | 無控制代碼 Win32 `FindFirstFile` 重解析標籤校驗，可靠支援 MSIX `Wcifs` 虛擬化 `%LOCALAPPDATA%\Temp` 內的 `AF_UNIX` socket；自動每會話隔離 SQLite / `InputLedger` 狀態目錄（支援 `--data-dir` / `DIVE_DATA_DIR`），讓並行 MCP 連線池與 Dive Makeup GUI 同時運行零鎖衝突；並強化 1000Hz Windows 滑鼠勾點佇列韌性。 |
| **OpenCode Go 預設與推理模型相容（`#17`）** | 原生 **OpenCode Go**（`opencode.ai/inference/go/v1`）多模型平台預設（`deepseek-v4.1-flash`、`glm-5.4`、`kimi-k3.1-pro`、`minimax-m4`、`qwen3.8-flash` 及自訂模型）；於 Classic Planner、Realtime/Custom Tutor、L1 決策、L2 視覺定位、TurnJudge 與連線探針全鏈路自動附帶匿名每會話 `x-opencode-session` 路由標頭；模型感知推理抑制（預設 `thinking: {"type": "disabled"}`，強制推理模型自動回退 `reasoning_effort: "low"`，剝離 `<think>` 區塊，2048 token 預算與 45s 規劃逾時）；以及純文字模型自動降級文字 + Top-40 AX 控制項定位。 |
| **macOS 審批後焦點恢復、像素容差與觸控板強化（`#18`）** | 焦點恢復 RPC 前立即關閉 `dive-approval` 審批視窗；審批後 `TargetRevision` 焦點回彈容錯（嚴格保留視窗實例與邊界校驗）；`240x108` RGB 像素補丁驗證避免標題列 1-LSB SHA-256 tint 誤搶佔（附 90ms 審批後重繪沉降）；以及僅限審批彈窗內生效的觸控板微拖曳排除。 |

</details>

<details>
<summary><strong>v0.7.8 回顧（10x Skydive 執行引擎、FluidCursor 2D 彗尾動效與即時語音直達）</strong></summary>

`v0.7.8` *（合併 `v0.7.7` 後直接發佈）* 帶來 **10 倍開箱即用的 Skydive 級執行引擎**、**FluidCursor 2D 彗尾動效與 0ms 語畢即時視覺回饋**、**即時語音直達操作與 `<30ms` 本機語音急停/澄清續跑**，以及 **macOS / Windows / Linux 深度跨平台強化**，全面採用 **`MIT + NO CLAUDE License (MITNC-1.0)`**：

| 支柱 | v0.7.8 亮點 |
| :--- | :--- |
| **10x 開箱即用執行引擎** | Broker 稽核的 `open_url` / `open_app`（`<100ms` 直達導航）、單輪微批次執行（`actions[1..4]`）、即時 Top-40 輔助使用（AX）控制項索引與精確 `element_id` 定位、多信號 `PostVerifier`、單動作無變化迴圈熔斷器、捲動後落穩偵測，以及單 Key 預設視覺（Bailian、Gemini、OpenAI、OpenRouter、SiliconFlow、GLM 預設 `Planner.SendImage = true`），並附通用 OpenRouter 上游同意告知。 |
| **FluidCursor 2D 彗尾動效與 0ms 回饋** | 語音結束/Enter `0ms` 即時顯示旋轉 270° 冰藍思考掃描環、速度驅動 2D 彗尾拖影融合（`240–1050 px/s`）、5 種語意游標形態（`Thinking`、`Arrow`、`PressPulse`、`IBeam`、`ScrollChevron`）、克制的頂部居中接管提示（零閒置滑鼠洗版），以及實驗性 Windows 直繪系統級 FluidCursor。 |
| **即時語音直達操作與語音急停** | Qwen Omni 與 OpenAI Realtime `0ms` 語音直達執行（`input_audio_transcription` + `item_id` 隔離）、`<30ms` 本機 8 語系語音急停（`"停" / "stop"`）、單輪歧義澄清反問與續跑、一鍵本機 Whisper 語音回退，以及選單列即時任務計時器。 |
| **單條合一絲滑互動、滑鼠共存與 `<250ms` 零大模型微指令** | 統一懸浮單條喚起（`喚起 = 傾聽 + 輸入`，按鍵自動停麥）搭配自適應本機 Speak-and-Go VAD（短指令 `~340ms` / 長句 `~920ms` 靜音自動送出），送出後焦點即刻歸還目標視窗並保留固定 `停止` 槽位，任務失敗自動重開並保留原指令；預設 `coexist` 滑鼠共存模式（過濾桌面誤觸抖動，`Esc`/鍵盤/點擊/拖曳/滾輪/語音`"停"` 仍 `<15ms` 搶佔，控制中心可選 `strict` 模式）；macOS 零游標 `AXPress` 直點與不毀富文本剪貼簿快貼（`NSPasteboard` / Win32 保留格式並還原純文字）；`<250ms` 0 Token 桌面微指令（捲動、15 秒脈絡 `"再捲一點 / 捲回去"`、單步網址/應用直開、安全瀏覽器分頁熱鍵）、`"顯示編號"`（非同步渲染桌面與 Safari `AXWebArea` 控件 `1..24` 編號支援 `"點擊 2"`）及絲滑瀏覽器內 `AI 自動` 操作（付款、刪除、密碼、跨應用與終端提權維持硬性 L3 實體審批底線）。 |
| **跨平台深度強化與 MITNC-1.0** | macOS ScreenCaptureKit 應用程式級自排除（`excludingApplications`，消除誤判自污染攔截）、macOS 非美式鍵盤配置（`UCKeyTranslate` 支援 AZERTY/QWERTZ/Dvorak）與細粒度權限原因透傳、Windows 雙螢幕焦點等待、Linux 純 Go 原生 Wayland（`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal + X11 `XTEST`）與 `evdev` 實體接管守衛，並遷移至 **`MIT + NO CLAUDE License (MITNC-1.0)`**。 |

</details>

<details>
<summary><strong>v0.7.6 回顧（Direct 建置預設 AI 自動操作、一鍵模式切換器與安全強化）</strong></summary>

`v0.7.6` 將 **Direct 建置預設切換為 AI 自動操作模式**，於全介面提供 **一鍵模式切換器**，在執行模式下 **自動支援截圖上下文**，加入 **macOS 輔助使用與輸入監控一鍵直達授權**，並全面強化 **執行策略原子性與安全邊界**：

| 支柱 | v0.7.6 亮點 |
| :--- | :--- |
| **Direct 建置預設 AI 自動操作** | 啟動即進入 `controlled_exec` + `ApprovalTierRelaxedSafe`，同時保留 `SafetyBroker` 不可繞過硬底線（密碼、付款、刪除/發送、關閉視窗、終端機 Enter、滑鼠接管、`Esc` 急停）；Mac App Store 建置維持嚴格唯讀。 |
| **全介面一鍵模式切換器** | LiveBar 與 QuickInput 精簡模式徽章、QuickSettings（操作安全）三段切換器（`AI 自動` / `逐項審批` / `唯讀`）及控制中心 `執行模式與安全` 卡片（跨重啟持久化，不會靜默放寬既有的 `strict`/`standard` 檔位）。 |
| **執行模式自動截圖支援** | `vendor_fallback` 與 `config.provider.custom` 在連線本機迴圈推理或已授予 `<provider>:screen` 分級同意時自動發送截圖（移除冗餘 `Planner.SendImage` 開關，嚴格遵守 `ax_only`）。 |
| **macOS 權限一鍵直達與重試** | LiveBar、QuickInput、QuickSettings 與控制中心提供可操作橫幅，經由白名單 `dive-launcher` IPC 一鍵開啟系統設定（`Privacy_Accessibility` / `Privacy_ListenEvent`）並支援即時重試。 |
| **安全與可靠性強化** | `executor.Execute` 前原子傳遞 `policyRevision`、設定檔損壞 fail-closed 復原、`--mcp-stdio` 尊重已儲存 `approval_tier`、熱切換失敗執行 `reconcileBrokerTier` 回滾，以及共用單一事實來源 `ClassifyRemoteAIProviderID`。 |

</details>

<details>
<summary><strong>v0.7.4 回顧（Logo 呼應 AI 操作游標與 270° 引導環）</strong></summary>

`v0.7.4` 推出 **呼應品牌 Logo 的 AI 操作游標與 270° 引導環**，統一 M1 唯讀教學 / 桌面技能幽靈游標與 M1.5 受控執行即時視覺回饋，並提供零明文輸入徽章與 8 語系 4 檔動效控制：

| 支柱 | v0.7.4 亮點 |
| :--- | :--- |
| **Logo 呼應 AI 游標與 270° 引導環** | 統一品牌向量游標箭與 270° 引導環，涵蓋 M1 唯讀教學 / 桌面技能幽靈游標與 M1.5 即時執行回饋（`SafetyBroker` → 脫敏 `uiclient.ActionVisualFeedback` → `OverlayManager`）。 |
| **零明文輸入與 8 語系徽章** | 文字輸入動作固定顯示 `輸入中`（絕不顯示明文或金鑰）；狀態徽章（`待確認`、`未核准`、`已由你接管`）、動作標籤與安全快速鍵晶片完整支援 8 種語言。 |
| **4 檔動效強度與安全清除** | 提供 `跟隨系統` / `完整` / `克制` / `關閉` 四檔控制（控制中心與快速設定即時切換），具備過期 Epoch 過濾、終態 TTL 自動清除與停止/急停 `0ms` 瞬清。 |

</details>

<details>
<summary><strong>v0.7.3 回顧（Linux M1 原生唯讀擷取與推理模型修復）</strong></summary>

`v0.7.3` 帶來 **Linux M1 原生唯讀螢幕擷取（Issue #14，`purego` 純 Go `CGO_ENABLED=0`）**、**全平台閒置麥克風自動啟動** 與 **代理/安全/推理模型修復**（Linux M1.5 受控執行仍為 Preview / 規劃中，macOS 與 Windows 支援完整 M1.5）：

| 支柱 | v0.7.3 亮點 |
| :--- | :--- |
| **Linux M1 原生擷取（Issue #14）** | Wayland（Portal/PipeWire + `restore_token` + D-Bus 鎖屏偵測）與 X11（`libX11`/`libXrandr` + 自身/敏感視窗遮蔽），全程 `CGO_ENABLED=0`；套件維持 `-preview` 後綴，M1.5 受控執行為 Preview / 規劃中。 |
| **閒置麥克風與代理/更新韌性** | 閒置點選麥克風自動啟動會話（不再誤報 `"Sensitive Settings Changed"`）；OpenAI/Custom/Doubao 補齊 `http.ProxyFromEnvironment`；GitHub 更新檢查支援 403/429 限流與無鑑權 HTML 重新導向回退。 |
| **安全與推理模型修復** | 審批轉義與工作流變數拒絕韓文填充字元（`U+115F`/`U+1160`/`U+3164`/`U+FFA0`）；提升 `TurnJudge`（`512`/`128`）與 VLM 定位（`512`）`max_tokens` 餘量；設定檔解析支援 UTF-8 BOM；Gemini Live 傳送 `mediaResolution: "MEDIA_RESOLUTION_HIGH"`；升級 `cloudflare/circl v1.6.3`。 |

---

## v0.7.2 核心升級

`v0.7.2` 落地 **Windows 11 原生真透明懸浮靈動島與 MiniOrb 合成（零 DWM 壓克力底板/殘影）**、**探針前啟用 `WDA_EXCLUDEFROMCAPTURE`** 與 **AB-BA 死鎖消除**，並整合 `v0.7.1` 的 **對稱 2+2 模型設定**、**10 平台 OS 金鑰庫**、**8 語系桌面技能** 與 **Broker 同步 `460×280` 安全角獨立審批**：

| 能力支柱 | v0.7.1 – v0.7.2 已落地能力 |
| :--- | :--- |
| **260×44 懸浮靈動島 + 44×44 MiniOrb** | 流暢自由拖動，於 **Windows 11 實現真透明合成**（消除 DWM 壓克力底板與殘影），同步相容 **macOS 26 Tahoe**，搭配可摺疊 `44×44` 迷你圓球與 `368px` 快捷設定 `IslandSheet`。 |
| **對稱 2+2 模型設定引導** | 升級 4 步冰川陶瓷新手引導，對稱呈現 **多模型 AI 平台 / 唯讀訂閱 CLI 橋接（官網 Direct 版）/ 5 後端本地 LLM / 標準 API Key** 四條路徑，內建依角色篩選的推薦模型標籤與自訂模型 ID 輸入。 |
| **10 平台 OS 金鑰庫** | 統一原生系統鑰匙圈憑證庫涵蓋 10 大平台（含 **智譜 BigModel**、**魔搭 ModelScope**、**Vercel AI Gateway**、**AMD Lemonade**、**Apple oMLX**），並支援持久化自訂 **Ollama / LM Studio 回環連接埠**。 |
| **13 套官方桌面技能（8 語系介面）** | 統一 **「技能與練習」** 面板內全部 13 套官方簽章技能支援 **8 種介面語言**，保留 **規範英文 `SKILL.md` 定義** 與嚴格 **官方來源隔離**。 |
| **安全與穩定性強化** | Broker 即時同步 **`460×280` 安全角獨立審批窗**（`MsgApprovalWindowBounds`）、**探針前啟用 Windows `WDA_EXCLUDEFROMCAPTURE`**、**AB-BA 死鎖消除**、**8 語系 UAC 與系統錨定 Polkit 隱私硬下限**、無正則全串 **`RedactUserHomePath`** 脫敏與標準 **`Apache-2.0` `LICENSE`**。 |

</details>

<details>
<summary><strong>v0.7.0 基礎里程碑回顧（靈動島架構、10 平台註冊表與 Issues #11 / #12）</strong></summary>

`v0.7.0` 全面重構日常桌面陪伴體驗，帶來 **全新靈動島懸浮列（`260×44` LiveBar + `368px` IslandSheet + 8 列快捷設定）**、**四步電影感首次引導與 1+3 AI 設定**、**10 平台統一金鑰註冊表與程序外唯讀 CLI 訂閱橋接**、**即時音訊 RMS 驅動角色與新一代疊加層動效**，以及 **8 語系預設回覆與 macOS 多顯示器授權修復（Issues #11 &amp; #12）**：

| 能力支柱 | v0.7.0 已落地能力 |
| :--- | :--- |
| **全新靈動島懸浮列與 8 列快捷設定** | 常駐 **`260×44` 無焦點懸浮 LiveBar**（可摺疊為 `44×44` 迷你球，平滑貼邊吸附；`IslandSheet` 展開時自動隱藏杜絕雙列重疊），搭配可聚焦 **`368px` 磨砂玻璃 `IslandSheet`**、動態回覆高度、**8 列即時生效快捷設定抽屜**（你的 AI、桌面技能、語音與音效、安全、權限、快捷鍵、顯示位置 / 開機自啟、更多含即時自訂指令與可說指令）、**13 條零延遲（`0ms`）M1 安全本地指令**（中/英），以及去重精簡的原生系統匣 / 選單列選單。 |
| **四步電影感引導與 1+3 AI 選擇** | **`720×596` 深潛儀表板**線性 4 階段引導：`歡迎`（模擬預覽 + 3s 離線沙盒入口）→ `權限`（Finder 定位與純文字模式）→ `選擇你的 AI` 1+3 選擇器（依語言智慧推薦主卡：中文阿里雲百煉 / 英文及其他語言 Google Gemini 4 Live，背景本地模型下載、**10 平台 API Key 註冊表** 與 **零金鑰 CLI 訂閱橋接**）→ `練習` 教練卡片與統一 `CmdOrCtrl+Shift+Space` 快捷鍵。 |
| **10 平台金鑰註冊表與唯讀 CLI 橋接（`!mas && !msstore`）** | 統一交易式 **10 平台單金鑰註冊表**（`阿里雲百煉/DashScope`、`Google Gemini`、`OpenAI`、`火山豆包` 雙金鑰誠實隔離、`DeepSeek`、`智譜 BigModel`、`魔搭 ModelScope`、`OpenRouter`、`Vercel AI Gateway`、`自訂/區域網路` 含顯式 `AllowLANPlaintextHTTP` 且排除 IPv6 IMDS）。`cmd/dive-runtime` 內建程序外唯讀 **CLI 訂閱橋接**（`Codex App-Server`、`OpenCode ACP`、`Claude Code`、`Pi RPC` 及 Tier-2 ACP 橋接），嚴格隔離於 `MsgCLIBridge`（僅 `RoleUI`）之後，並於 Mac App Store（`-tags=mygo_appstore,mas`）與 Microsoft Store（`-tags=msstore`）建置中完整編譯剔除（Gate 7：商店二進位檔零 `os/exec`）。 |
| **即時音訊 RMS、防回音提示音與疊加動效** | 無鎖原子音訊 RMS 旁路驅動 **9 態表情吉祥物與即時波形**；經 `EchoGate` 門禁的防回音音訊提示音（`PlayCueFloat32`）；通過 **WCAG AA（`>= 4.5:1`）** 對比度校驗的主題權杖與原生圓角/毛玻璃質感；可穿透反色 **Spotlight 聚光遮罩**、雙描邊漸進標註、WCAG 自適應編號徽章（`1/2/3`）、**幽靈游標與點擊漣漪**，以及兩段式 `Esc` 急停控制。 |
| **安全強化、8 語系與 macOS 顯示修復（Issues #11 &amp; #12）** | 強化 `cmd/dive-approval`：單點有界 Unicode 控制符/雙向字元/`U+2028`/`U+2029` 轉義、fail-closed 截斷、僅在 `OnShow` 後啟動武裝計時，並支援完整 **8 語系本地化**。**Issue #11**：預設 AI 教學回覆現已完整跟隨系統/介面語言（`en`、`zh`、`zh-TW`、`ja`、`de`、`ko`、`es`、`fr`），涵蓋新手引導、快捷設定、系統匣與 `dive-approval`。**Issue #12**：切換或儲存顯示設定時自動清理失效斷線的 `CGDirectDisplayID` 幽靈項目（並顯示透明提示），修復桌面 `ShareFollowActive` 回退邏輯，將 ScreenCaptureKit 空顯示器靜默丟棄替換為可操作的螢幕錄製權限診斷，並升級 `--doctor` 精確回報已授權/缺失的顯示器 ID。 |

</details>

<details>
<summary><strong>v0.6.0 里程碑回顧（桌面技能生態、Ed25519 簽章與雙商店就緒）</strong></summary>

`v0.6.0` 正式推出 **桌面技能生態（Desktop Skills）** 與 **[`dive.makeup/zh-tw/skills`](https://dive.makeup/zh-tw/skills)** 線上目錄 —— 提供 **13 套官方 Apache-2.0、唯讀（`guide_only` / `L0`）、零腳本視覺指引技能包**，配備離線 **Ed25519 密碼學簽章驗證**、**`agentskills.io` `SKILL.md` 相容** 與互動式 **錄製技能（Record a Skill）**，並完成面向 Mac App Store 與 Microsoft Store 的 **雙商店合規與通道隔離打包就緒**：

| 能力支柱 | v0.6.0 已落地能力 |
| :--- | :--- |
| **桌面技能生態（[`dive.makeup/zh-tw/skills`](https://dive.makeup/zh-tw/skills)）** | **13 套官方 Apache-2.0、唯讀（`guide_only` / `L0`）、零腳本視覺指引技能包**：包含 6 套內建 Starter 技能與 7 套社群目錄技能，涵蓋 **Adobe Photoshop、Figma、Blender、DaVinci Resolve、OBS Studio、VS Code、Docker Desktop、GitHub Desktop、Proxmox VE、Cloudflare Dashboard、WordPress、Microsoft Excel 與 Finder / 檔案總管**；配套完整 **8 語系互動式 Web 技能目錄**與獨立詳情頁。 |
| **離線 Ed25519 簽章與防回滾校驗** | 每次目錄發佈皆採用離線 **Ed25519 密碼學簽章**（`release.json.sig`）、單調防回滾 **`release_seq`**、撤銷清單校驗，並於安裝前執行 **記憶體內 SHA-256 驗證**，杜絕未簽章或遭竄改的技能包寫入磁碟。 |
| **`SKILL.md` 相容、錄製技能與雙向步進** | 原生支援標準 **`agentskills.io` `SKILL.md` 相容回退**、雜湊綁定審批的互動式 **錄製技能（Record a Skill）** 草稿擷取，以及控制中心與 LiveBar 中的 **雙向步驟導覽（上一步 / 下一步 / 略過）與 Dry-Run 預覽**。 |
| **雙商店合規與雲端 AI 同意門禁** | 新增顯式 **第三方雲端 AI 資料共用同意門禁**（支援一鍵撤銷；本地推論與離線沙盒豁免），並發佈零遙測 **[隱私政策](https://dive.makeup/privacy)** 與 **[支援中心](https://dive.makeup/support)**。 |
| **通道隔離商店打包管線** | 嚴格隔離雙商店建置標籤：**`-tags=mygo_appstore,mas`**（Mac App Store，通過 **0-SPI 門禁**）與 **`-tags=msstore`**（Microsoft Store，內建 **PerMonitorV2 DPI 清單** 並通過 **WACK 24/24** 驗證管線）。 |

</details>

<details>
<summary><strong>v0.5.0 – v0.5.3 里程碑回顧（5 後端本地引擎、2× 縮放定位與 OS 安全強化）</strong></summary>

`v0.5.3` 將統一本地引擎擴充為 **5 後端（`內建引擎 | Ollama | LM Studio | AMD Lemonade | Apple oMLX`）** 並貫通主互動、決策 L1、定位 L2、規劃 L3 與獨立語音 STT/TTS，新增 **2× 局部縮放定位與 Classic 唯讀 `inspect_roi` / `inspect_region`**、全面強化 **OS 安全、鎖定畫面偵測、Windows Unicode 路徑與家目錄脫敏**，並落地 **Qwen 單事務工具對帳、短語音防誤觸發確認與官方 Host KV 快取鍵**：

| 能力支柱 | v0.5.0 – v0.5.3 已落地能力 |
| :--- | :--- |
| **5 後端本地引擎：AMD Lemonade 與 Apple oMLX（`v0.5.3`）** | 統一支援 **`內建引擎 | Ollama | LM Studio | Lemonade（:13305 自動 /v1 -> /api/v1 回退）| oMLX（:8000）`**（含 Lemonade Whisper/Kokoro 與 OpenAI TTS 預設），本機連接埠隔離鑰匙串槽位絕不與雲端金鑰混用，並新增 `catalog-verify.yml` 下載直鏈巡檢。 |
| **OS 安全、2× 縮放定位與語音協議加固（`v0.5.3`）** | macOS `primary+tab -> ctrl+tab`、`cmd/alt+tab` L3 + `NeedsHand` 強制審批、無座標捲動審批前權威解析、審批後嚴格新鮮度校驗、三態鎖定畫面/螢幕保護程式 fail-closed 偵測、游標閃爍過濾、Windows Unicode 短路徑降級與家目錄脫敏；2× 局部縮放與 Classic 唯讀 `inspect_roi` / `inspect_region` 確定性座標反映射；STT 靜音零合成注入、短語音入框確認（8 語種停止詞豁免）、Qwen 單事務工具對帳與多螢幕 LiveBar 視覺避讓。 |
| **統一本地引擎、下載安全與視覺降噪（`v0.5.2`）** | 主模型與 L1/L2/L3 統一支援本地引擎並嚴格隔離回環憑證；強化 HTTPS/443 CDN 白名單與啟動 SHA-256 校驗、以封閉錯誤碼 `local_llm_err:*` 杜絕預簽名 URL 洩漏；移除幻覺模型並統一兩級等高晶片與 16:10 多顯示器授權卡片。 |
| **豆包即時語音與 Responses API** | 新增 **`Doubao-Seed-Realtime-1.0`** 官方 JSON V3 即時主模型（與火山方舟 Ark 雙金鑰嚴格隔離、支援靜音保活提示）；全鏈路支援 **OpenAI `/v1/responses`**（強制 `store: false`）。 |
| **純 Go Voice UX 全雙工引擎** | 統一 `MicArbiter` 與 Hands-Free 連續擷取、兩級閒置省 Token（60s 軟休眠 + 400ms Pre-roll 零丟首字喚醒、10m 硬逾時斷線）、實驗性 `CorrelatedEchoFilter`、四態 `TurnJudge`、零自由文本 `SessionLedger` + `PoliteScheduler` 與離線 `--replay-turns`。 |
| **雙欄大師模型中心（Master-Detail）** | 左側清晰標註「必填主模型」與「可選增強角色（L1 決策 / L2 定位 / L3 規劃 / 語音 / 本地模型 / 金鑰庫）」；所有角色統一支援自訂模型名稱與草稿態一鍵連通性測試；內建免費額度與本地部署入口指引。 |
| **內嵌本地大模型引擎（Zero-Key）** | 內建受控本機 `llama-server` 生命週期管理器，附 `0600` 權限連接埠綁定 Token 與 macOS 管道 EOF 父程序死亡自動清理（Reaper）；同時提供 **Thin 輕量包** 與 **Bundled 預置模型包**，開箱即可離線運行。 |
| **金鑰持久穩定與跨平台細節打磨** | 徹底修復 API Key 重啟遺失與非預期清空；新增 OpenAI 相容 L2 VLM 視覺定位器；macOS 視窗預設可被系統截圖（並保留可選隱身防擷取開關）；Windows 全套 GUI 執行檔嵌入原生多尺寸圖示資源。 |
| **縱深安全體系（S01–S32）** | 不可繞過的 **`window_close` 硬下限**、Broker 單一可信邊界熱鍵正規化、`<=150ms` 有界落穩校驗 `VerifyTargetPatchStable`，以及可選 `<=24px` 溫和滑鼠微抖動死區。 |
| **原生多語系與互動控制** | 完整支援 8 種介面語言（簡體中文 / English / 繁體中文 / 日本語 / 한국어 / Deutsch / Español / Français）並預設跟隨系統語言；內建原生 `ui.ShortcutRecorder` 快捷鍵錄製與純按需檢查更新。 |
| **程式碼簽章合規政策** | 正式發佈 **[程式碼簽章政策（CODE_SIGNING_POLICY.md）](docs/CODE_SIGNING_POLICY.md)**，macOS 正式版啟用 Apple Developer ID 簽章與官方公證；因 `MITNC-1.0` 為原始碼可用而非 OSI 認證開源授權，未來 Windows 簽章將採用商業/組織 Authenticode 憑證或 Microsoft Store 簽章。 |

</details>

---

## 四步人機協同閉環

<p align="center">
  <img src="./docs/assets/readme/zh/workflow.svg" width="100%" alt="Dive Makeup 四步人機協同閉環：隱私邊界觀察、透明畫圈指引、隔離審批執行、隨時實體接管" />
</p>

- **系統級自畫面排除，零自污染**：在 macOS 使用 `SCContentFilter`、在 Windows 使用 `WDA_EXCLUDEFROMCAPTURE`、在 Linux 使用 Portal/X11 排除自身懸浮列與標註視窗，搭配區域遮蔽兜底與自污染自動偵測。
- **隱私安全硬下限**：前景切換至密碼管理器、系統認證視窗、安全輸入（SecureInput）、鎖定畫面或受保護終端機時自動暫停或遮蔽擷取；並支援單應用 **Private Mode** 將擷取嚴格裁剪至唯一授權應用 PID。
- **內建離線沙盒與原生 GPU 回放**：無需 API Key 即可在 3 套內建離線練習工作區體驗即時畫圈指引，並可在 100% 原生 GPU 時間軸中逐幀回放任務過程。

---

## 下載與平台支援

前往 **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)** 下載對應系統的預編譯安裝包（提供 Thin 輕量版與 Bundled 預置本地模型版）：

| 作業系統 | 支援架構 | 發佈產物 | 支援狀態 |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`、`.app.tar.gz` | **完整原生支援** — ScreenCaptureKit、CoreGraphics、AudioCapture、CGEventTap 與可選 AX 定位；正式發佈啟用 Apple Developer ID 簽章與官方公證 |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`、`-portable.zip` | **完整原生支援** — DXGI 桌面擷取、HDR LUT 映射、`WDA` 視窗排除、`SendInput`、Win32 UIA 定位與底層實體鍵鼠搶占鉤子 |
| **Linux（Wayland &amp; X11）** | `amd64`, `arm64` | `-preview.deb`、`-preview.rpm`、`-preview.pkg.tar.zst`、`-preview.tar.gz`、AUR `divemakeup-bin` / `divemakeup` | **M1 唯讀 + 原生 Wayland/X11 M1.5 預覽（`CGO_ENABLED=0` `purego`）** — Wayland（Portal/PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal）與 X11（`libX11`/`libXrandr`/`XTEST`）、`evdev` 實體接管守衛、wlroots 8 變換座標、`SO_PEERCRED` IPC 與 MCP 2.0。Arch Linux：`sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` 或 `yay -S divemakeup-bin`。 |

---

## 快速上手

### 1. 本地編譯與啟動

環境需求：**Go 1.27.5**（`GOTOOLCHAIN=local`）。請始終透過統一入口 `dive-launcher` 啟動，它會依最小權限原則預設僅拉起唯讀教學介面：

```bash
# 編譯全部 7 個兄弟程序二進位檔
go build -o bin/ ./cmd/...

# 啟動 Dive Makeup（預設進入 M1 唯讀教學模式；支援 8 種介面語言）
./bin/dive-launcher --lang zh-TW
```

### 2. 離線健檢、效能基準、零網路評測與 MCP 設定

```bash
# 嚴格唯讀健康檢查（零網路存取，絕不輸出任何憑證；支援 --json）
./bin/dive-launcher --doctor --json

# 執行內建本地微基準測試（DSL 解析 p95、畫布誤差、停頓率）
./bin/dive-launcher --bench --json

# 執行零網路確定性評測套件（3 套沙盒 + DSL 解析 + L0 決策規則）
./bin/dive-launcher --eval

# 輸出可直接貼上的 MCP stdio 設定（支援：default、antigravity、agy、claude、cursor、codex、opencode、all）
./bin/dive-launcher --print-mcp-config --mcp-host antigravity
```

<details>
<summary><strong>開發者完整門禁校驗、開源授權稽核與本地打包指令</strong></summary>

```bash
# 執行全部 CI 安全與 6 目標架構跨平台門禁
./scripts/check_gates.sh

# 稽核全部第三方 Go 相依授權（強制僅允許 MIT/BSD/ISC/Apache-2.0）
./scripts/check_third_party_licenses.sh

# 本地建置可重現桌面安裝包
VERSION=0.7.12 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## 多程序縱深隔離架構

Dive Makeup 將 MyGo 原生 GPU 介面層與 **零 MyGo 純 Go 核心引擎** 徹底解耦（涵蓋 `darwin/arm64`、`darwin/amd64`、`windows/amd64`、`windows/arm64`、`linux/amd64`、`linux/arm64` 全部 6 目標的 `CGO_ENABLED=0` 建置）。即便 UI 層未來替換或發生異常，寫入權限仍嚴格封鎖在作業系統級身分校驗 + HMAC 認證 IPC 與獨立審批程序之後。

<p align="center">
  <img src="./docs/assets/readme/zh/architecture.svg" width="100%" alt="Dive Makeup 多程序縱深安全隔離架構圖" />
</p>

| 二進位程序 | 核心職責 | 硬性安全隔離門禁 |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | `.app` / MSIX / Linux 唯一使用者入口、模式編排器、受控本地引擎管理與診斷子命令 | 零 MyGo（Gate 1）、嚴禁連結 Broker/Executor/Store/SQLite（Gate 2e） |
| `cmd/dive` | 原生 GPU 唯讀教學介面、Onboarding、雙欄模型控制中心、懸浮列、白板疊加層、原生回放 | ADR-0002/0004 白名單、AST 門禁 2b–2d + `uiclient-readonly`、零寫入/儲存/直連 IPC |
| `cmd/dive-broker` | 工作階段唯一 `SafetyBroker`、OS 身分 + HMAC-SHA256 雙向認證 AF_UNIX IPC、OS 執行器、SQLite 單寫者 | 零 MyGo（Gate 1）、接管監聽與目標校驗未就緒前拒絕啟動寫入 |
| `cmd/dive-approval` | 極簡常駐獨立互動審批視窗（讀到底部 + 350ms 武裝全新滑鼠按壓釋放手勢，封鎖鍵盤誤觸） | 嚴禁連結 DSL/UI/`uiclient`/launcher/Broker/Executor/Store（Gate 3） |
| `cmd/dive-supervisor` | Broker 看門狗與崩潰兜底 `InputLedger` 按鍵釋放器 | 零 MyGo（Gate 1） |
| `cmd/dive-runtime` | 雙引擎提議器（即時教學 + 經典規劃器、L0–L3 分層決策、AX/SoM/VLM 混合定位） | 零 MyGo（Gate 1）、嚴禁連結 Broker/Executor/Store（Gate 2e） |
| `cmd/dive-mcp` | 官方 Go MCP SDK（`stdio` + 本地回環 HTTP/SSE）服務，支援先觀察後行動守衛與 `<15ms` 搶占急停 | 零 MyGo（Gate 1）、嚴禁連結 Broker/Executor/Store（Gate 2e）、stdout 純淨 JSON-RPC |

---

## 品質保證、模糊測試與實機 E2E

Dive Makeup 結合了 Go 原生模糊測試、協議黃金契約樣本（`tests/fixtures/protocol_fixtures.jsonl`）、**S01–S32** 對抗安全矩陣、防漏跑視覺清單門禁與真實桌面作業系統 E2E 自動化驗證：

```bash
make fuzz FUZZ_TIME=10s
make bench
make visual-offline
```

實機桌面級自動化驗收詳情請參見 **[`qa/README.md`](qa/README.md)**。

---

## 路線圖

| 里程碑 | 狀態 | 核心目標 |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | 已發佈 | 多程序隔離（`ADR-0001`–`0006`）、M1 唯讀教學與 M1.5 `SafetyBroker`、四層模型中心、5 後端本地引擎、豆包/Responses、MCP 2.0、Linux M4 與 S01–S32 安全矩陣 |
| **`v0.6.0`** | 已發佈 | **桌面技能生態**（`dive.makeup/zh-tw/skills`，13 套簽章 Apache-2.0 視覺技能、`SKILL.md` 相容、錄製技能）與 **雙商店合規打包**（雲端 AI 同意門禁、MAS 0-SPI 與 Microsoft Store WACK 24/24） |
| **`v0.7.0`** | 已發佈 | **靈動島懸浮列（`260×44` + `368px` IslandSheet）與 8 列快捷設定**、四步引導與 1+3 AI 設定、10 平台金鑰註冊表、唯讀 CLI 橋接（`!mas && !msstore`）、音訊 RMS 吉祥物與疊加動效、8 語系強化 `dive-approval`，以及 **Issues #11 &amp; #12** 修復 |
| **`v0.7.1` – `v0.7.2`** | 已發佈 | **Windows 11 真透明懸浮靈動島與 `44×44` MiniOrb 合成**、**對稱 2+2 模型設定**、**10 平台 OS 金鑰庫** + 持久化自訂回環連接埠、**13 套官方桌面技能（8 語系介面）**、Broker 同步 `460×280` 安全角審批（`MsgApprovalWindowBounds`）、探針前 `WDA_EXCLUDEFROMCAPTURE`、AB-BA 死鎖消除、8 語系 UAC/Polkit 隱私底線、無正則 `RedactUserHomePath` 與標準 `Apache-2.0` `LICENSE` |
| **`v0.7.3`** | 已發佈 | **Linux M1 原生唯讀擷取（Issue #14，Wayland Portal/PipeWire + X11 `purego`，`CGO_ENABLED=0`；M1.5 為 Preview/規劃中）**、**全平台閒置麥克風自動啟動**、`ProxyFromEnvironment`（OpenAI/Custom/Doubao）、韓文填充字元防護、推理模型 `max_tokens` 餘量、UTF-8 BOM 容錯、Gemini Live `mediaResolution`、GitHub 403/429 回退與 `cloudflare/circl v1.6.3` |
| **`v0.7.4`** | 已發佈 | **Logo 呼應 AI 操作游標與 270° 引導環**（M1 教學/技能幽靈游標 + M1.5 即時執行回饋）、零明文 `輸入中` 徽章與安全快速鍵晶片、4 檔動效強度與 8 語系徽章 |
| **`v0.7.5`** | 已發佈 | **LiveBar 受控執行端到端**（`dive-runtime -stdin-bootstrap` + 持久化 `MsgActionResult` 審批續跑 + 廠商 Chat/VL 回退）、**Qwen3.8-Omni-Flash-Realtime** 嵌套 `tools` schema + 真實 `ApplyResultCh` 疊加確認 + 反幻覺提示、`LocalLLMManager.CancelDownload` 秒級取消（`downloadGen` 與分塊進度）、8 語系離線沙盒（零 25px 偏移）、macOS 純透明 LiveBar/QuickInput 與控制中心可點擊模式藥丸 |
| **`v0.7.6`** | 已發佈 | **Direct 建置預設 AI 自動操作**（`controlled_exec` + `ApprovalTierRelaxedSafe`；保留不可繞過 `SafetyBroker` 硬底線；MAS 嚴格唯讀）、**全介面一鍵模式切換器**（LiveBar/QuickInput 徽章、QuickSettings 三段切換、控制中心卡片）、**執行模式自動截圖**（本機迴圈或 `<provider>:screen` 同意；尊重 `ax_only`）、**macOS 輔助使用/輸入監控一鍵開啟授權**（白名單 IPC + 即時重試），以及 **`policyRevision` 原子交接 / 設定檔損壞 fail-closed / `--mcp-stdio` 檔位 / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID` 安全強化** |
| **`v0.7.8`** | 已發佈 | **10x 開箱即用 Skydive 執行引擎**（Broker 稽核 `open_url`/`open_app` `<100ms`、`actions[1..4]` 微批次、Top-40 AX `element_id` 索引、多信號 `PostVerifier`、無變化熔斷器、單 Key 預設視覺）、**FluidCursor 2D 彗尾動效**（`0ms` 270° 冰藍掃描環、`240–1050 px/s` 拖影融合、5 種語意形態、克制接管提示、實驗性 Windows 直繪系統級 FluidCursor）、**即時語音直達操作**（Qwen Omni/OpenAI Realtime `0ms` 執行、`<30ms` 8 語系語音急停、澄清反問續跑、一鍵本機 Whisper 回退、選單列計時器）、**跨平台深度強化**（macOS `excludingApplications`、`UCKeyTranslate` AZERTY/QWERTZ/Dvorak、Windows 雙螢幕焦點等待、Linux 純 Go Wayland/X11 `zwlr_virtual_pointer_v1`/`zwp_virtual_keyboard_v1`/`RemoteDesktop`/`XTEST` + `evdev` 守衛）與 **`MITNC-1.0`** *（合併 `v0.7.7`）* |
| **`v0.7.9`** | 已發佈 | **4 檔操作安全模式**（虛擬機專用 `全開放` + 實體指標確認守衛、零打擾 `AI 自動`、懸浮列設定首頁與 `dive-approval` 內嵌一鍵 4 檔切換器、8 語系即時響應）、**60fps 滑鼠跟隨 AI 游標伴侶**（發光箭頭 + 2D 彗尾飄帶 + 狀態膠囊、`28ms` 輪詢、`0%` 閒置負載）、**Windows 11 MSIX 與多實例 `--mcp-stdio` 池強化（`#16`）**（無控制代碼 `FindFirstFile` 重解析標籤校驗、每會話隔離 SQLite/`InputLedger` 目錄 + `--data-dir`/`DIVE_DATA_DIR`、1000Hz 勾點佇列）、**OpenCode Go 預設與推理模型相容（`#17`）**（`opencode.ai/inference/go/v1`、5 大預設 + 自訂模型、匿名 `x-opencode-session`、推理抑制與 `<think>` 剝離、2048 token / 45s、文字 + Top-40 AX 回退）與 **macOS 審批後焦點恢復、像素容差與觸控板強化（`#18`）**（RPC 前即時關閉審批視窗、`TargetRevision` 焦點回彈容錯、`240x108` RGB 校驗與 90ms 沉降、彈窗內微拖曳排除） |
| **`v0.7.10`** | 已發佈 | **全雙工語音四件套守衛**（投機音訊/轉寫閘門、`0.15` 附和音壓低、誠實失敗提示與起音保護）、**9 線方向捲動校驗與 120ms 沉降**（像素相關性捕獲反向/無變化捲動）、**「僅限單一視窗」作用域鎖定與 5 行「檢查我的電腦」自診斷**（`ipc.MsgSetWindowLock`、脫敏 `locked_app_label`）、**分塊輸入實體按鍵讓位與 `GetWindowBand` UAC 讓位**（`DispatchedRunes`、語意防重放、高權限彈窗讓位）、**MCP 先觀察（`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`）、冷卻回退、會話成本 HUD 與 OpenAI `Priority` 檔位** 與 **`SenseVoice-Small int8`（~166 MB）離線語音辨識**（`sherpa-onnx` `v2.0.4`，Direct 建置） |
| **`v0.7.11`** | 已發佈 | **語音輸入與即時重連重構**（輕點 `&lt;300ms`/長按 `&gt;=300ms` 雙模語音、受控執行空閒態藍色 `[🎤]` 常駐、三段式準備/聆聽/辨識回饋、空閒 WebSocket 靜默回收與自動重連、重試自動同步未儲存草稿、百煉/千問金鑰備援與 `IssueCaptureTransientBusy` 解耦）與 **瀏覽器/macOS 規劃器穩定性（`#18`）**（HTTP+CLI Bridge 共用別名正規化與原子微批預校驗/2 次零截圖重試、非持鎖 `ErrObservationChanged` 退避 `60→110→160ms`、macOS 幕前調度殼層過濾 + 最小權限 `"desktop"` 喚醒 + 雙採樣 `Bounds` 沉降、鎖定模式 `AXFrontmost` 回退與唯讀 `LDMGlobalEnabled` 診斷、`220ms` 輕點擊非同步複採樣與防重複熔斷） |
| **`v0.7.12`** | **已發佈（目前版本）** | **三層精準瀏覽器 `open_url` 路由**（顯式 `Action.App`、`SafetyBroker` 持鎖前景瀏覽器繼承 `1 A` 與 `LastOpenedBrowser` 記憶、全串錨定複合 0-Token 微指令）、**單視窗鎖 `open_url` 攔截與可信瀏覽器啟動**（禁引號/反斜線 URL、macOS `-b &lt;BundleID&gt;`、Windows `HKLM`/系統路徑、Linux 非同步可信前綴）、**macOS `proc_pidpath` 本地化免疫辨識**、**HTTP `413` 自適應縮圖重試** 與 **原生 `node24` 工作流 + Gate 0 門禁** |
| **`v0.8` – `v0.9`** | 規劃中 | 任務級加密上下文記憶、**`Dive Runtime`** 無頭 Go SDK 與 **`Dive Benchmark`** 可重現公開評測基準 |
| **`v1.0`** | 規劃中 | 全平台穩定性認證、第三方安全稽核與全通路商店/套件管理器分發 |

---

## 架構決策與合規文件

Dive Makeup 為 **100% 潔淨室（Clean-Room）** 實作，目前採用 **MIT + NO CLAUDE License（`MITNC-1.0` / `LicenseRef-MITNC-1.0`，原始碼可用）**——向除 Anthropic, PBC 及其關聯企業、自動化爬蟲與訓練管線之外的所有人授予類似 MIT 的權限——不含任何 AGPL、GPL、未授權或閉源商業程式碼及素材。歷史版本 **`v0.2.0`–`v0.7.6`** 仍適用其原 **Apache-2.0** 授權；第三方相依元件保留各自授權（見 [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)）。

- [桌面技能目錄（`dive.makeup/zh-tw/skills`）](https://dive.makeup/zh-tw/skills)
- [隱私政策（`dive.makeup/privacy`）](https://dive.makeup/privacy)
- [支援中心（`dive.makeup/support`）](https://dive.makeup/support)
- [Glacier 陶瓷與液態玻璃介面設計規範](docs/DESIGN.md)
- [產品演進路線圖 Roadmap（`v0.7.12` – `v1.0`）](docs/ROADMAP.md)
- [ADR-0001：架構基線](docs/adr/0001-architecture-baseline.md)
- [ADR-0002：M1 唯讀隔離邊界](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003：M1.5 受控執行與 SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004：統一多程序啟動器與唯讀 RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005：M1.5 可選輔助功能定位邊界](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006：可選 CLI 訂閱橋接信任邊界](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Clean-Room 來源與合規聲明](docs/CLEANROOM.md)
- [程式碼簽章政策（Apple 公證與 Windows Authenticode）](docs/CODE_SIGNING_POLICY.md)
- [Microsoft Store 7.20 合規揭露草案](docs/compliance/ms-store-7.20-draft.md)
- [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)

> **商標與獨立性聲明**：*Skydive* 與 *ChatGPT* 為 OpenAI 旗下產品/商標。**Dive Makeup** 是一款獨立研發、100% 潔淨室 `MITNC-1.0` 原始碼可用的 Skydive 替代專案，與 OpenAI 無任何隸屬、贊助或背書關係。
