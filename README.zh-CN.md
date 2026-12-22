<div align="center">

<p>
  <a href="./README.md">English</a> · <strong>简体中文</strong> · <a href="./README.zh-TW.md">繁體中文</a> · <a href="./README.ja.md">日本語</a> · <a href="./README.ko.md">한국어</a> · <a href="./README.de.md">Deutsch</a> · <a href="./README.es.md">Español</a> · <a href="./README.fr.md">Français</a>
</p>

<p>
  <img src="./docs/assets/readme/zh/hero.svg" width="100%" alt="Dive Makeup — 源代码可用跨平台 Skydive 替代方案，100% 原生 Go 实时屏幕教学伙伴与可控 AI 桌面协作引擎" />
</p>

<p>
  <strong>源代码可用跨平台 Skydive 替代方案（Skydive Alternative）</strong>——100% 纯 Go + MyGo 原生 GPU 实时屏幕教学伙伴与可控 AI 桌面协作引擎，原生支持 macOS 14+、Windows 10/11 与 Linux（Wayland &amp; X11）。
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/%E5%AE%98%E7%BD%91-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="官网 dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="最新版本" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI 状态" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/%E9%BB%98%E8%AE%A4%E6%A8%A1%E5%BC%8F-M1%20%E5%8F%AA%E8%AF%BB%E6%95%99%E5%AD%A6-059669?style=flat&labelColor=ECFDF5" alt="默认 M1 只读教学" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#为什么选择-dive-makeup-作为-skydive-替代方案">Skydive 替代对比</a> ·
  <a href="#产品真实截图">产品截图</a> ·
  <a href="#v0712-核心升级">v0.7.12 升级亮点</a> ·
  <a href="https://dive.makeup/zh/skills">技能商店</a> ·
  <a href="#下载与平台支持">下载安装</a> ·
  <a href="#快速上手">快速上手</a> ·
  <a href="#多进程纵深隔离架构">架构与安全</a> ·
  <a href="#质量保障模糊测试与真机-e2e">质量与验证</a> ·
  <a href="#路线图">路线图</a> ·
  <a href="#架构决策与合规文档">合规文档</a>
</p>

</div>

---

> [!WARNING]
> **官方域名与安全风险声明**
>
> **[https://dive.makeup](https://dive.makeup)** 是 Dive Makeup **唯一**的官方网站，**[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** 是**唯一**官方源码仓库与发布渠道。
>
> `divemakeup.cn`、`divemakeup.com` 及其他任何近似域名均**非本项目域名**，与本项目无任何关联，可能存在**恶意代码、篡改安装包或诈骗风险**。请务必仅通过 [GitHub Releases](https://github.com/web-casa/divemakeup/releases) 或官方网站 [https://dive.makeup](https://dive.makeup) 下载，并核对 `SHA256SUMS.txt` 校验值。

## 为什么选择 Dive Makeup 作为 Skydive 替代方案？

如果您喜欢 **OpenAI Skydive** 的实时屏幕画圈指引与语音桌面协作体验，但希望在 **Windows 10/11**、**macOS 14+** 与 **Linux** 上开箱使用，或者需要 **源代码可用且可审计**、**自带 API Key（BYOK）自由选模型** 与 **$0 本地教学引导**，**Dive Makeup** 正是为此洁净室从零打造的 **Skydive 替代方案**：

| 对比维度 | OpenAI Skydive（闭源商业版） | Dive Makeup v0.7.12（源代码可用跨平台替代方案） |
| :--- | :--- | :--- |
| **系统支持** | 首发仅限 macOS 26+ | **macOS 14+ (`arm64`/`amd64`)**、**Windows 10/11 (`amd64`/`arm64`)**、**Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **协议与架构** | ChatGPT 内嵌闭源客户端 | **100% 洁净室 MITNC-1.0**（`LicenseRef-MITNC-1.0`，源代码可用）纯 Go + MyGo `v1.0.0-beta.14` 原生 GPU（约 30 MB 内存，零 Electron / WebView） |
| **模型与费用** | 绑定 ChatGPT Pro / Business Premium | **四层 BYOK 模型中心 + 5 后端本地引擎** — 实时多模态（通义千问 / Gemini Live / OpenAI `gpt-realtime-2.1` / 豆包 / 自定义）、L1 决策、L2 定位（`ParentTitle > Name` AX/UIA + SoM + VLM）、L3 规划，以及内置 / Ollama / LM Studio / Lemonade / oMLX |
| **桌面技能生态** | 封闭工作流 | **13 套官方签名视觉技能**（[`dive.makeup/zh/skills`](https://dive.makeup/zh/skills)）— MITNC-1.0（`v0.6.0`–`v0.7.6` 历史版本为 Apache-2.0）、只读（`guide_only` / `L0`）、零脚本，支持离线 Ed25519 验签、`agentskills.io` `SKILL.md` 兼容与 **录制技能** |
| **默认权限边界** | 默认高权限桌面控制 | **M1 默认只读教学**（编译期零写入依赖，显式二次确认开启 M1.5，第三方云端 AI 数据共享同意门禁，完整 **S01–S32** 安全矩阵） |
| **开放 Agent 生态** | 封闭运行时 | **MCP 2.0（`stdio` + 本地回环 HTTP/SSE）**，支持先观察后行动守卫、`<15ms` 抢占急停、LIFO 撤销栈与 SQLite WAL VFS |

---

## 产品真实截图

以下截图全部采集自 Dive Makeup `v0.7.12` 在真实 macOS（2× Retina CoreText 苹方 / SF Pro 原生字体）与 Windows 11 24H2（Direct3D 11）上的实际运行画面：

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/macos-real-desktop.png" width="100%" alt="Dive Makeup 悬浮控制条运行在真实 macOS 桌面" />
      <br /><sub><strong>macOS 真机桌面（2× Retina）</strong> — 原生菜单栏 + 透明悬浮 LiveBar 控制条与控制中心</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/windows-real-desktop.png" width="100%" alt="Dive Makeup 悬浮条与双栏控制中心运行在真实 Windows 11 24H2 桌面" />
      <br /><sub><strong>Windows 11 24H2 真机桌面（D3D11）</strong> — 原生真透明悬浮灵动岛 + 双栏控制中心与原生图标</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/onboarding-models.png" width="100%" alt="Dive Makeup 对称 2+2 模型设置新手引导" />
      <br /><sub><strong>对称 2+2 模型设置（新增）</strong> — 多模型 AI 平台、只读 CLI 订阅桥接、5 后端本地引擎与标准 API Key</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/skills-practice.png" width="100%" alt="Dive Makeup 8 语种桌面技能与练习面板" />
      <br /><sub><strong>8 语种桌面技能与练习（新增）</strong> — 13 套官方签名视觉技能 + 录制技能（Record a Skill）</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-cli-bridge.png" width="100%" alt="Dive Makeup 只读 CLI 订阅桥接面板" />
      <br /><sub><strong>CLI 订阅桥接（新增）</strong> — 只读实测校验 Codex、OpenCode、Claude Code、Pi 与 Tier-2 CLI（官网 Direct 构建）</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-models.png" width="100%" alt="Dive Makeup 控制中心主模型与一键场景画像" />
      <br /><sub><strong>双栏大师模型工作室（必填主模型）</strong> — 通义千问、Gemini Live、OpenAI Realtime、豆包实时语音与自定义 / Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-decision.png" width="100%" alt="Dive Makeup 进阶分工与 L1 决策、L2 定位、L3 规划路由配置" />
      <br /><sub><strong>进阶分工（L1 / L2 / L3）</strong> — 独立配置 L1 决策路由、L2 视觉定位、L3 深度规划与语音链路</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-local-engine.png" width="100%" alt="Dive Makeup 5 后端本地推理引擎（内置 llama-server / Ollama / LM Studio / Lemonade / oMLX）" />
      <br /><sub><strong>统一 5 后端本地推理引擎</strong> — 受控 <code>llama-server</code>（Thin / Bundled）+ 自动发现 Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-grounding.png" width="100%" alt="Dive Makeup 10 平台服务商密钥保险库" />
      <br /><sub><strong>10 平台 OS 密钥库</strong> — 全部 API Key 统一存放在系统凭据库，支持逐项连通性测试</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-permissions.png" width="100%" alt="Dive Makeup 屏幕与权限可视化多显示器卡片" />
      <br /><sub><strong>屏幕与权限中心</strong> — 可视化多显示器逐屏授权，绝不越权采集未授权屏幕</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/isolated-approval.png" width="100%" alt="Dive Makeup M1.5 460×280 安全角独立隔离审批窗" />
      <br /><sub><strong>460×280 安全角独立审批窗</strong> — 独立进程运行，通过 <code>MsgApprovalWindowBounds</code> 同步 + 350ms 武装点击确认</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/replay-timeline.png" width="100%" alt="Dive Makeup 原生 GPU 回放时间轴" />
      <br /><sub><strong>原生 GPU 回放时间轴</strong> — 脱敏步骤逐帧回放与标注层同步投影</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>更多 2× Retina 实机画面（首次引导、离线沙盒、隐私防线与常规设置）</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/onboarding-welcome.png" width="100%" alt="Dive Makeup 首次欢迎引导页" />
      <br /><sub><strong>零门槛首次引导</strong> — 默认 M1 只读教学说明与零密钥离线练习沙盒入口</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/onboarding-practice.png" width="100%" alt="Dive Makeup 3 套内置离线沙盒" />
      <br /><sub><strong>3 套内置离线沙盒</strong> — 零 API 密钥开箱体验实时画圈引导与结果核验</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-privacy.png" width="100%" alt="Dive Makeup 隐私与预算护栏设置" />
      <br /><sub><strong>隐私与预算防线</strong> — 密码管理器自动暂停采集、单应用 Private Mode 与每日费用上限</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/zh/control-center-general.png" width="100%" alt="Dive Makeup 常规设置（8 语种、外观、悬浮条停靠与快捷键）" />
      <br /><sub><strong>常规设置</strong> — 8 语种界面切换、浅色/深色/跟随系统主题、悬浮条停靠与全局快捷键</sub>
    </td>
  </tr>
</table>

</details>

---

## v0.7.12 核心升级

`v0.7.12` 带来 **三层精准浏览器 `open_url` 路由**、**`One window only` 单窗口锁 URL 边界加固**、**macOS `proc_pidpath` 本地化免疫识别**、**HTTP `413` 自适应缩图重试** 以及 **原生 `node24` GitHub Actions 工作流与 Gate 0 门禁**，延续 `v0.7.11`：

| 能力支柱 | v0.7.12 已落地能力 |
| :--- | :--- |
| **三层精准浏览器 `open_url` 路由** | `domain.Action.App`（仅限 `ActionOpenURL`）打通 Planner（HTTP + CLI Bridge）、MCP `divemakeup_propose_action` 与 0-Token 微指令；支持 `SafetyBroker` 持锁实时前台浏览器继承（`1 A`）与 `CheckpointState` 同任务 `LastOpenedBrowser` 记忆；全串锚定 `^...$` 复合微指令（如“帮我打开 Safari，然后打开 google.com”）拒绝尾部多步子句避免截断用户意图。 |
| **单窗口锁防逃逸与可信浏览器启动** | 开启 `One window only`（`windowLock`）时同步拦截 `ActionOpenURL`（`ErrWindowLockActionOutsideScope`）；`ValidateOpenURLTarget` 拒绝原始 `"` 与 `\`（保留 `%22`）；macOS 强制走 `/usr/bin/open -b &lt;BundleID&gt;`、Windows 仅解析 `HKLM`/系统固定路径（拒绝 `HKCU`/`LookPath`/重解析点）、Linux 校验 `EvalSymlinks` 后异步启动，并在 `FullAuto` 与常规模式下统一校验 `Action.App`。 |
| **本地化免疫窗口识别** | macOS 通过只读 `proc_pidpath` + `Info.plist` 解析 `CFBundleIdentifier`（按 `(pid, startNano)` 缓存、免 `NSRunLoop`、零私有 SPI），在中文/德文/日文系统下稳定识别浏览器；Linux X11 缓存 `/proc/&lt;pid&gt;/exe` 基名防 `WM_CLASS` 伪造。 |
| **HTTP `413` 自适应缩图单次重试** | `OpenAICompatPlanner`、`AnthropicCompatPlanner`、`OpenAIResponsesPlanner` 收到 HTTP `413` 时执行最多 1 次纯 Go JPEG 降质/降采样重试，优先保 1:1 坐标并在降采样后自动按 `(origW/downW, origH/downH)` 反投影坐标。 |
| **原生 `node24` CI/Release 与 Gate 0 门禁** | 全部 4 个工作流升级至原生 `node24`（`checkout@v7`、`setup-go@v7`、`upload-artifact@v7`、`download-artifact@v8`），`release.yml` 安全检出 Tag 并原样读取 `docs/releases/${TAG}.md`（禁 `..` 穿越、零 shell 变量插值），`scripts/check_gates.sh` Gate 0 内置自测强制校验。 |

<details>
<summary><strong>v0.7.11 核心升级回顾（语音输入与实时重连重构、Issue #18 浏览器与 macOS 可靠性）</strong></summary>

`v0.7.11` 带来 **语音输入与实时重连系统性重构** 以及 **GitHub Issue `#18` 浏览器与 macOS 桌面自动化可靠性专项**，延续 `v0.7.10` 的全双工语音四件套守卫、9 线滚动校验、单窗口锁定、MCP 先观察、`SenseVoice-Small int8` 与 **`MITNC-1.0`**：

| 能力支柱 | v0.7.11 已落地能力 |
| :--- | :--- |
| **轻点切换 + 长按对讲双模语音** | `LiveBar` 右侧 `[🎤]` 升级为轻点（`&lt;300ms` 锁定持续聆听，切窗边指边说不断麦，挂载 45s 安全看门狗与静音断句 VAD）+ 长按（`&gt;=300ms` 松手发送）；修复受控执行空闲态 `[🎤]` 永久消失问题，蓝色 `[🎤]` 常驻可点。 |
| **三段式语音反馈与无感重连** | 新增 **正在准备语音 → 实时声波聆听 → 正在识别** 三段式本地化状态，消除开头吞字与说完空窗期；云端实时 WebSocket（Qwen Omni / OpenAI Realtime / Gemini Live / 豆包）空闲静默回收并按需自动重连，悬浮条重试自动同步控制中心未保存草稿，百炼/千问 DashScope 密钥同源兜底，并将 `IssueCaptureTransientBusy` 与 `IssueNetworkDisconnected` 严格解耦。 |
| **Planner 字段别名归一化与原子微批预校验（`#18`）** | HTTP 与 CLI Bridge 共享必填字段别名回退（`url`/`href`/`app`/`app_name`/`target`/`value` → `text`，严格执行原始 `ValidateOpenURLTarget`/`ValidateOpenAppTarget` 校验），在接触 `SafetyBroker` 前完成整批原子预校验，并支持最多 2 次零额外截图内联修正重试。 |
| **非持锁 `ErrObservationChanged` 有界重试（`#18`）** | `Observer` 释放 `capMu` 锁后按 `60ms → 110ms → 160ms` 退避重试抓帧瞬态变化，遇到隐私阻断（`ErrCaptureBlockedSensitive`）立即 fail-closed 短路，并修复 `coldRetryUsed` 消耗顺序。 |
| **macOS 台前调度与锁定模式加固（`#18`）** | 过滤 `WindowManager`/`Dock` 系统壳层并支持最小权限 `"desktop"` 唤醒路由（仅放行非指针的 `ActionOpenApp`/`ActionOpenURL`/启动热键，指针动作保持 fail-closed）与连续两次 `WindowID` + `Bounds` 几何沉降校验；锁定模式新增 `AXFrontmost` 置顶回退与 5 行「检查我的电脑」第 3 行只读 `LDMGlobalEnabled` 诊断。 |
| **`220ms` 轻点击异步复采样熔断（`#18`）** | 非 L3 普通点击在首次无变化时等待 `220ms` 复采一帧，支持软无变化继续（`OutcomeSubmittedUnverifiedContinued`）并注入防重复点击坐标提示；连续第二步仍无变化即触发 `RunPausedUnchangedScreen` 熔断暂停。 |

</details>

<details>
<summary><strong>v0.7.10 回顾（全双工语音四件套守卫、9 线滚动校验、单窗口锁定、MCP 先观察与 SenseVoice-Small）</strong></summary>

`v0.7.10` 带来 **全双工语音四件套守卫**、**9 线方向滚动校验与 120ms 沉降**、**「仅限单个窗口」作用域锁定与 5 行「检查我的电脑」自诊断**、**分块输入物理按键让位与 Windows `GetWindowBand` UAC 让位**、**MCP 先观察后行动（`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`）、冷却回退、会话成本 HUD 与 OpenAI `Priority` 档位**，以及 **`SenseVoice-Small int8`（~166 MB）离线语音识别**，延续 `v0.7.9` 的 4 档操作安全、60fps 光标伴侣、OpenCode Go 预设与 **`MITNC-1.0`**：

| 能力支柱 | v0.7.10 已落地能力 |
| :--- | :--- |
| **全双工语音四件套守卫** | 动作执行期间的投机音频/转写门控（`MaxSpeculativeAudioFrames=125` / `MaxSpeculativeTranscriptChunks=512`）、附和音压低（`AudioDuckGain=0.15`）、诚实动作失败提示与起音保护（`onset guard`），让免提插话更稳健。 |
| **9 线方向滚动校验与 120ms 沉降** | 并行 9 条扫描线像素相关性检测（`verified` / `reversed` / `no_directional_shift` / `inconclusive_low_contrast`），配合 120ms 滚动后沉降校验，即时识别无变化或反向滚动。 |
| **「仅限单个窗口」锁定与 5 行自诊断** | 仅限 `RoleLauncher` 的 `ipc.MsgSetWindowLock` 将执行严格锁定至当前目标窗口（即便在 `full_auto` 下仍拦截 `open_app`、跨窗聚焦与 `Alt+Tab`/`Cmd+Tab`，仅暴露脱敏 `locked_app_label`），并提供 5 行「检查我的电脑」自诊断快速排障。 |
| **分块输入物理按键让位与 `GetWindowBand` UAC 让位** | 分块文本派发配合实时物理按键打断追踪（`DispatchedRunes`、`ProgressUnconfirmed` 与语义防重放），以及 Windows `GetWindowBand` 高权限/UAC 弹窗检测与安全让位。 |
| **MCP 先观察、冷却回退、成本 HUD 与 OpenAI `Priority`** | 新增第 9 个 MCP 工具 `divemakeup_observe` 签发 30s 一次性 `obs-...` 令牌（即便在 `full_auto` 下亦强制隐私脱敏）并支持 `observe: true` 内联返回下一帧观察、`--print-mcp-config --mcp-host antigravity|agy|claude|cursor|codex|opencode|all`、瞬时错误冷却回退（HTTP 429/502/503/504/529 与超时）、纳美元会话成本 HUD 与 OpenAI `Priority` 档位。 |
| **`SenseVoice-Small int8`（~166 MB）离线语音** | 钉扎 SHA-256 的 `sherpa-onnx`（`v2.0.4`，`Apache-2.0`）零端口本地多语种离线语音识别模型（仅限官网 Direct 构建；MAS/MSStore 构建禁用）。 |

</details>

<details>
<summary><strong>v0.7.9 回顾（4 档操作安全模式、60fps 光标伴侣、OpenCode Go 与 #16/#17/#18 修复）</strong></summary>

`v0.7.9` 全面推出 **4 档操作安全模式（虚拟机专用 `全开放 Full Auto` + 零打扰 `AI 自动` + 悬浮条与审批窗内联切换器）**、**Opensky / Freefall 60fps 鼠标跟随 AI 光标伴侣**、**Windows 11 MSIX 与多实例 `--mcp-stdio` 连接池加固（`#16`）**、**一流原生 OpenCode Go 多模型预设与推理模型深度兼容（`#17`）** 以及 **macOS 审批后焦点恢复、像素补丁容差与触控板防误触加固（`#18`）**，延续 `v0.7.8` 的 10x Skydive 引擎、单条合一丝滑交互、FluidCursor、实时语音直达与 **`MIT + NO CLAUDE License (MITNC-1.0)`**：

| 能力支柱 | v0.7.9 已落地能力 |
| :--- | :--- |
| **4 档操作安全模式与内联切换器** | 新增虚拟机与沙盒专属 **`全开放`（`full_auto`）** 档位：终端、安装、删除、跨应用及未遮蔽虚拟机密码/管理员弹窗 100% 零审批直通（配备防按键注入的物理指针确认门禁，保留 `<15ms` `Esc` / `[■ 停止]` / 语音 `"停"` 急停与系统锁屏 fail-closed 保护）；升级零打扰 **`AI 自动`（`relaxed_safe`）**：打开常用桌面应用与浏览器（`open_app "Safari"`、`Notes`、`VS Code`）、切换窗口（`Cmd+Tab` / `FocusWindow`）、关闭标签页（`Cmd+W`）及跨应用点击在网页污染会话下同样零弹窗顺滑执行，仅对真实终端、支付、破坏性删除、密码管理器或退出整个应用弹窗；并在 **悬浮条设置首屏** 与 **独立 `dive-approval` 审批窗** 内嵌一键 4 档选择器（`全开放 | AI 自动 | 逐项询问 | 只读`），完整支持 8 语种实时响应。 |
| **60fps 鼠标跟随 AI 光标伴侣** | 开箱即用的 macOS、Windows 与 Linux 全平台 60fps 鼠标跟随 AI 光标伴侣：AI 思考或执行期间，发光箭头 + 2D FluidCursor 彗尾飘带 + 实时状态胶囊（`思考中...` / `点击` / `输入` / `✓`）紧随鼠标轨迹并丝滑滑向目标控件（含零光标 macOS `AXPress` 直点），配合 `28ms` 快速视觉轮询，空闲时完全隐藏（`0%` 空闲负载）。 |
| **Windows 11 MSIX 与多实例 `--mcp-stdio` 池加固（`#16`）** | 无句柄 Win32 `FindFirstFile` 重解析标签校验，可靠支持 MSIX `Wcifs` 虚拟化 `%LOCALAPPDATA%\Temp` 下的 `AF_UNIX` 套接字；自动每会话隔离 SQLite / `InputLedger` 状态目录（支持 `--data-dir` / `DIVE_DATA_DIR`），确保并发 MCP 连接池与 Dive Makeup GUI 同时运行零锁冲突；并强化 1000Hz Windows 鼠标钩子队列抗压能力。 |
| **OpenCode Go 预设与推理模型兼容（`#17`）** | 原生 **OpenCode Go**（`opencode.ai/inference/go/v1`）多模型平台预设（`deepseek-v4.1-flash`、`glm-5.4`、`kimi-k3.1-pro`、`minimax-m4`、`qwen3.8-flash` 及自定义模型）；在 Classic Planner、Realtime/Custom Tutor、L1 决策、L2 视觉定位、TurnJudge 与连通性探针全链路自动附带匿名每会话 `x-opencode-session` 路由头；模型感知推理抑制（默认 `thinking: {"type": "disabled"}`，强制推理模型自动回退 `reasoning_effort: "low"`，剥离 `<think>` 块，2048 token 预算与 45s 规划超时）；以及纯文本模型自动降级文本 + Top-40 AX 控件定位。 |
| **macOS 审批后焦点恢复、像素容差与触控板加固（`#18`）** | 焦点恢复 RPC 前立即关闭 `dive-approval` 审批窗；审批后 `TargetRevision` 焦点回弹容错（仍严格保留窗口实例与边界校验）；`240x108` RGB 像素补丁验证避免标题栏 1-LSB SHA-256 着色误抢占（附带 90ms 审批后重绘沉降）；以及仅限审批弹窗内部生效的触控板微拖拽排除。 |

</details>

<details>
<summary><strong>v0.7.8 回顾（10x Skydive 执行引擎、FluidCursor 2D 彗尾动效与实时语音直达）</strong></summary>

`v0.7.8` *（合并 `v0.7.7` 后直接发布）* 带来 **10 倍开箱即用的 Skydive 级执行引擎**、**FluidCursor 2D 彗尾动效与 0ms 语毕即时视觉反馈**、**实时语音直达操作与 `<30ms` 本地语音急停/澄清续跑**，以及 **macOS / Windows / Linux 深度跨平台加固**，全面采用 **`MIT + NO CLAUDE License (MITNC-1.0)`**：

| 能力支柱 | v0.7.8 已落地能力 |
| :--- | :--- |
| **10x 开箱即用执行引擎** | Broker 审计的 `open_url` / `open_app`（`<100ms` 直达导航）、单轮微批次执行（`actions[1..4]`）、实时 Top-40 辅助功能（AX）控件索引与精确 `element_id` 定位、多信号 `PostVerifier`、单动作无变化循环熔断器、滚动后落稳检测，以及单 Key 视觉默认开启（Bailian、Gemini、OpenAI、OpenRouter、SiliconFlow、GLM 默认 `Planner.SendImage = true`），附带通用 OpenRouter 上游同意告知。 |
| **FluidCursor 2D 彗尾动效与 0ms 反馈** | 语音结束/回车 `0ms` 即时显示旋转 270° 冰蓝思考扫描环、速度驱动 2D 彗尾拖影融合（`240–1050 px/s`）、5 种语义光标形态（`Thinking`、`Arrow`、`PressPulse`、`IBeam`、`ScrollChevron`）、克制的顶部居中接管提示（零空闲鼠标抖动刷屏），以及实验性 Windows 直绘系统级 FluidCursor。 |
| **实时语音直达操作与语音急停** | Qwen Omni 与 OpenAI Realtime `0ms` 语音直达执行（`input_audio_transcription` + `item_id` 隔离）、`<30ms` 本地 8 语种语音急停（`"停" / "stop"`）、单轮歧义澄清反问与续跑、一键本地 Whisper 语音回退，以及菜单栏实时任务计时器。 |
| **单条合一丝滑交互、鼠标共存与 `<250ms` 零大模型微指令** | 统一悬浮单条召唤（`唤起 = 倾听 + 输入`，按键即自动停麦）配合自适应本地 Speak-and-Go VAD（短指令 `~340ms` / 长句 `~920ms` 静音自动提交），提交后焦点即刻归还目标窗口并保留固定 `停止` 槽位，任务失败自动重开并保留原指令；默认 `coexist` 鼠标共存模式（过滤桌面误碰抖动，`Esc`/键盘/点击/拖拽/滚轮/语音`"停"` 仍 `<15ms` 抢占，控制中心可选 `strict` 严格模式）；macOS 零光标 `AXPress` 直点与不毁富文本剪贴板快贴（`NSPasteboard` / Win32 剪贴板保留格式并还原纯文本）；`<250ms` 0 Token 桌面微指令（滚动、15 秒上下文 `"再滚一点 / 滚回去"`、单步网址/应用直开、安全浏览器标签热键）、`"显示编号"`（异步渲染桌面与 Safari `AXWebArea` 实时控件 `1..24` 编号并支持 `"点击 2"`）及丝滑浏览器内 `AI 自动` 操作（支付、删除、密码、跨应用与终端提权仍保留硬性 L3 物理审批底线）。 |
| **跨平台深度加固与 MITNC-1.0** | macOS ScreenCaptureKit 应用级自排除（`excludingApplications`，消除误报自污染拦截）、macOS 非美式键盘布局支持（`UCKeyTranslate` 兼容 AZERTY/QWERTZ/Dvorak）与细粒度权限原因透传、Windows 双屏焦点等待、Linux 纯 Go 原生 Wayland（`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal + X11 `XTEST`）与 `evdev` 物理接管守卫，并迁移至 **`MIT + NO CLAUDE License (MITNC-1.0)`**。 |

</details>

<details>
<summary><strong>v0.7.6 回顾（Direct 构建默认 AI 自动操作、一键模式切换器与安全加固）</strong></summary>

`v0.7.6` 将 **Direct 构建默认切换为 AI 自动操作模式**，在全界面落地 **一键模式切换器**，在执行模式下 **自动支持截图上下文**，提供 **macOS 辅助功能与输入监控一键直达授权**，并全面加固 **执行策略原子性与安全边界**：

| 能力支柱 | v0.7.6 已落地能力 |
| :--- | :--- |
| **Direct 构建默认 AI 自动操作** | 直接启动即进入 `controlled_exec` + `ApprovalTierRelaxedSafe`，同时完整保留 `SafetyBroker` 不可绕过硬底线（密码、支付、删除/发送、关闭窗口、终端回车、鼠标接管、`Esc` 急停）；Mac App Store 构建保持严格只读。 |
| **全界面一键模式切换器** | LiveBar 与 QuickInput 紧凑模式徽章、QuickSettings（操作安全）三段切换器（`AI 自动` / `逐项审批` / `只读`）及控制中心 `执行模式与安全` 卡片（跨重启持久化，不会静默放宽已设的 `strict`/`standard` 档位）。 |
| **执行模式自动截图支持** | `vendor_fallback` 与 `config.provider.custom` 在命中本地回环推理或已授予 `<provider>:screen` 分级同意时自动发送截图（移除冗余 `Planner.SendImage` 开关，严格尊重 `ax_only`）。 |
| **macOS 权限一键直达与重试** | LiveBar、QuickInput、QuickSettings 与控制中心提供可操作提示横幅，经由白名单 `dive-launcher` IPC 一键跳转系统设置（`Privacy_Accessibility` / `Privacy_ListenEvent`）并支持即时重试。 |
| **安全与可靠性加固** | `executor.Execute` 前原子传递 `policyRevision`、配置损坏 fail-closed 恢复、`--mcp-stdio` 尊重已保存 `approval_tier`、热切换失败执行 `reconcileBrokerTier` 回滚，以及统一单一事实来源 `ClassifyRemoteAIProviderID`。 |

</details>

<details>
<summary><strong>v0.7.4 回顾（Logo 呼应 AI 操作光标与 270° 引导环）</strong></summary>

`v0.7.4` 推出 **呼应品牌 Logo 的 AI 操作光标与 270° 引导环**，统一 M1 只读教学 / 桌面技能幽灵光标与 M1.5 受控执行实时视觉反馈，并提供零明文输入徽章与 8 语种 4 档动效强度控制：

| 能力支柱 | v0.7.4 已落地能力 |
| :--- | :--- |
| **Logo 呼应 AI 光标与 270° 引导环** | 提取品牌图标几何轮廓的矢量光标箭与 270° 缺口引导环，统一应用于 M1 只读教学 / 桌面技能幽灵光标与 M1.5 实时执行反馈（`SafetyBroker` → 脱敏 `uiclient.ActionVisualFeedback` → `OverlayManager`）。 |
| **零明文输入与 8 语种微徽章** | 文本输入动作始终仅显示本地化 `输入中` 徽章（绝不回显明文或密钥）；状态徽章（`待确认`、`未批准`、`已由你接管`）、动作动词与安全快捷键芯片完整支持全部 8 种界面语言。 |
| **4 档动效强度与安全清除** | 控制中心「通用」与快捷设置内置 `跟随系统` / `完整` / `克制` / `关闭` 四档即时切换，配备陈旧 Epoch 拦截、终态 TTL 自动淡出（`650ms`/`750ms`/`1800ms`）及停止/急停 `0ms` 瞬清。 |

</details>

<details>
<summary><strong>v0.7.3 回顾（Linux M1 原生只读采集、空闲麦克风自动启动与推理模型修复）</strong></summary>

`v0.7.3` 落地 **Linux M1 原生只读屏幕采集（Issue #14，基于 `purego` 纯 Go `CGO_ENABLED=0`）**、**全平台空闲态麦克风一键自动启动** 与 **代理/安全/推理模型关键修复**：

| 能力支柱 | v0.7.3 已落地能力 |
| :--- | :--- |
| **Linux M1 原生采集（Issue #14）** | Wayland（`org.freedesktop.portal.ScreenCast` + PipeWire + 持久化 `restore_token` + D-Bus ScreenSaver 锁屏检测）与 X11（`libX11` + `libXrandr` + 自身/敏感窗口遮蔽），全程 `CGO_ENABLED=0`。Linux `.deb`/`.rpm`/`.pkg.tar.zst`/`.tar.gz` 产物保留 `-preview` 后缀（Arch AUR：`divemakeup-bin` / `divemakeup`）；**Linux M1.5 受控执行仍为 Preview / 规划中**（macOS 与 Windows 已具备完整 M1.5 执行能力）。 |
| **全平台空闲麦克风自动启动** | 空闲状态点击麦克风按钮即可直接启动会话，不再误报 `"Sensitive Settings Changed"`。 |
| **代理与更新检查韧性** | 为 **OpenAI / Custom / Doubao** HTTP 传输层补齐 `http.ProxyFromEnvironment`（支持 `HTTPS_PROXY` / `NO_PROXY`）；更新检查新增 GitHub API 403/429 限流识别与无鉴权官方 HTML 重定向回退。 |
| **安全与推理模型修复** | 在 `cmd/dive-approval` 转义韩文填充隐形字符（`U+115F`/`U+1160`/`U+3164`/`U+FFA0`）并在工作流变量渲染中拒绝；提升推理模型 `max_tokens` 余量（`TurnJudge` 为 `512` / 禁用思考时 `128`，OpenAI 兼容 VLM 定位为 `512`）；严格 JSON 配置解析兼容 UTF-8 BOM；Gemini Live 允许录屏时发送 `mediaResolution: "MEDIA_RESOLUTION_HIGH"`；升级 `cloudflare/circl v1.6.3`。 |

</details>

<details>
<summary><strong>v0.7.1 – v0.7.2 回顾（Windows 11 真透明灵动岛、2+2 模型设置与 10 平台密钥库）</strong></summary>

`v0.7.2` 落地 **Windows 11 原生真透明悬浮灵动岛与 MiniOrb 合成（零 DWM 亚克力底板/残影）**、**探针前启用 `WDA_EXCLUDEFROMCAPTURE`** 与 **AB-BA 死锁消除**，并全面整合 `v0.7.1` 的 **对称 2+2 模型设置**、**10 平台 OS 密钥库**、**8 语种桌面技能** 与 **Broker 同步 `460×280` 安全角独立审批**：

| 能力支柱 | v0.7.1 – v0.7.2 已落地能力 |
| :--- | :--- |
| **260×44 悬浮灵动岛 + 44×44 MiniOrb** | 流畅自由拖动，并在 **Windows 11 实现真透明合成**（彻底消除 DWM 亚克力底板与残影），同时兼容 **macOS 26 Tahoe**，搭配可折叠 `44×44` 迷你圆球与 `368px` 快捷设置 `IslandSheet`。 |
| **对称 2+2 模型设置引导** | 升级 4 步冰川陶瓷新手引导，清晰呈现 **多模型 AI 平台 / 只读订阅 CLI 桥接（官网 Direct 构建）/ 5 后端本地 LLM / 标准 API Key** 四条对称路径，内置按角色筛选的推荐模型标签与自定义模型 ID 输入。 |
| **10 平台 OS 密钥库** | 统一原生系统钥匙串凭据库覆盖 10 大平台（含 **智谱 BigModel**、**魔搭 ModelScope**、**Vercel AI Gateway**、**AMD Lemonade**、**Apple oMLX**），并支持持久化自定义 **Ollama / LM Studio 回环端口**。 |
| **13 套官方桌面技能（8 语种界面）** | 统一 **「技能与练习」** 面板内全部 13 套官方签名技能完整适配 **8 种界面语言**，同时保留 **规范英文 `SKILL.md` 定义** 与严格 **官方来源隔离**。 |
| **安全与稳定性加固** | Broker 实时同步 **`460×280` 安全角独立审批窗**（`MsgApprovalWindowBounds`）、**探针前启用 Windows `WDA_EXCLUDEFROMCAPTURE`**、**AB-BA 死锁消除**、**8 语种 UAC 与系统锚定 Polkit 隐私硬下限**、无正则全串 **`RedactUserHomePath`** 脱敏与标准 **`Apache-2.0` `LICENSE`**。 |

</details>

<details>
<summary><strong>v0.7.0 基础里程碑回顾（灵动岛架构、10 平台注册表与 Issues #11 / #12）</strong></summary>

`v0.7.0` 全面重构日常桌面陪伴体验，带来 **全新灵动岛悬浮条（`260×44` LiveBar + `368px` IslandSheet + 8 行快捷设置）**、**四步电影感首次引导与 1+3 AI 配置**、**10 平台统一密钥注册表与进程外只读 CLI 订阅桥接**、**实时音频 RMS 驱动角色与新一代叠加层动效**，以及 **8 语种默认回复与 macOS 多显示器授权修复（Issues #11 &amp; #12）**：

| 能力支柱 | v0.7.0 已落地能力 |
| :--- | :--- |
| **全新灵动岛悬浮条与 8 行快捷设置** | 常驻 **`260×44` 无焦点悬浮 LiveBar**（可折叠为 `44×44` 迷你球，平滑贴边吸附；`IslandSheet` 展开时自动隐藏杜绝双条重叠），搭配可聚焦 **`368px` 磨砂玻璃 `IslandSheet`**、动态回复高度、**8 行即时生效快捷设置抽屉**（你的 AI、桌面技能、语音与音效、安全、权限、快捷键、显示位置 / 开机自启、更多含实时自定义指令与可说命令）、**13 条零延迟（`0ms`）M1 安全本地指令**（中/英），以及去重精简的原生系统托盘 / 菜单栏菜单。 |
| **四步电影感引导与 1+3 AI 选择** | **`720×596` 深潜仪表盘**线性 4 阶段引导：`欢迎`（模拟预览 + 3s 离线沙盒入口）→ `权限`（访达定位与纯文本模式）→ `选择你的 AI` 1+3 选择器（按语言智能推荐主卡：中文阿里云百炼 / 英文及其他语言 Google Gemini 4 Live，后台本地模型下载、**10 平台 API Key 注册表** 与 **零密钥 CLI 订阅桥接**）→ `练习` 教练卡片与统一 `CmdOrCtrl+Shift+Space` 快捷键。 |
| **10 平台密钥注册表与只读 CLI 桥接（`!mas && !msstore`）** | 统一事务化 **10 平台单密钥注册表**（`阿里云百炼/DashScope`、`Google Gemini`、`OpenAI`、`火山豆包` 双密钥坦诚隔离、`DeepSeek`、`智谱 BigModel`、`魔搭 ModelScope`、`OpenRouter`、`Vercel AI Gateway`、`自定义/局域网` 含显式 `AllowLANPlaintextHTTP` 且排除 IPv6 IMDS）。`cmd/dive-runtime` 内置进程外只读 **CLI 订阅桥接**（`Codex App-Server`、`OpenCode ACP`、`Claude Code`、`Pi RPC` 及 Tier-2 ACP 桥接），严格隔离在 `MsgCLIBridge`（仅 `RoleUI`）之后，并在 Mac App Store（`-tags=mygo_appstore,mas`）与 Microsoft Store（`-tags=msstore`）构建中完整编译剔除（Gate 7：商店二进制零 `os/exec`）。 |
| **实时音频 RMS、防回声提示音与叠加动效** | 无锁原子音频 RMS 旁路驱动 **9 态表情吉祥物与实时波形**；经 `EchoGate` 门禁的防回声音频提示音（`PlayCueFloat32`）；通过 **WCAG AA（`>= 4.5:1`）** 对比度校验的主题令牌与原生圆角/毛玻璃质感；可穿透反色 **Spotlight 聚光遮罩**、双描边渐进标注、WCAG 自适应编号徽章（`1/2/3`）、**幽灵光标与点击涟漪**，以及两段式 `Esc` 急停控制。 |
| **安全加固、8 语种与 macOS 显示修复（Issues #11 &amp; #12）** | 加固 `cmd/dive-approval`：单点有界 Unicode 控制符/双向字符/`U+2028`/`U+2029` 转义、fail-closed 截断、仅在 `OnShow` 后启动武装计时，并支持完整 **8 语种本地化**。**Issue #11**：默认 AI 教学回复现已完整跟随系统/界面语言（`en`、`zh`、`zh-TW`、`ja`、`de`、`ko`、`es`、`fr`），覆盖新手引导、快捷设置、托盘与 `dive-approval`。**Issue #12**：切换或保存显示配置时自动清理失效断连的 `CGDirectDisplayID` 幽灵条目（并弹出透明提示），修复桌面 `ShareFollowActive` 回退逻辑，将 ScreenCaptureKit 空显示器静默丢弃替换为可操作的录屏权限诊断，并升级 `--doctor` 精确报告已授权/缺失的显示器 ID。 |

</details>

<details>
<summary><strong>v0.6.0 里程碑回顾（桌面技能生态、Ed25519 签名与双商店就绪）</strong></summary>

`v0.6.0` 正式发布 **桌面技能生态（Desktop Skills）** 与 **[`dive.makeup/zh/skills`](https://dive.makeup/zh/skills)** 在线目录 —— 提供 **13 套官方 Apache-2.0、只读（`guide_only` / `L0`）、零脚本视觉指引技能包**，配备离线 **Ed25519 密码学签名验证**、**`agentskills.io` `SKILL.md` 兼容** 与交互式 **录制技能（Record a Skill）**，并完成面向 Mac App Store 与 Microsoft Store 的 **双商店合规与通道隔离打包就绪**：

| 能力支柱 | v0.6.0 已落地能力 |
| :--- | :--- |
| **桌面技能生态（[`dive.makeup/zh/skills`](https://dive.makeup/zh/skills)）** | **13 套官方 Apache-2.0、只读（`guide_only` / `L0`）、零脚本视觉指引技能包**：包含 6 套内置 Starter 技能与 7 套社区目录技能，覆盖 **Adobe Photoshop、Figma、Blender、DaVinci Resolve、OBS Studio、VS Code、Docker Desktop、GitHub Desktop、Proxmox VE、Cloudflare Dashboard、WordPress、Microsoft Excel 与 Finder / 文件资源管理器**；配套完整 **8 语种交互式 Web 技能目录**与独立详情页。 |
| **离线 Ed25519 签名与防回滚校验** | 每次目录发布均采用离线 **Ed25519 密码学签名**（`release.json.sig`）、单调防回滚 **`release_seq`**、吊销列表校验，并在安装前执行 **内存级 SHA-256 校验**，确保未签名或被篡改的技能包无法落盘。 |
| **`SKILL.md` 兼容、录制技能与双向步进** | 原生支持标准 **`agentskills.io` `SKILL.md` 兼容回退**、带哈希绑定审批的交互式 **录制技能（Record a Skill）** 草稿捕获，以及控制中心与 LiveBar 中的 **双向步骤导航（上一步 / 下一步 / 跳过）与 Dry-Run 演练预览**。 |
| **双商店合规与云端 AI 同意门禁** | 新增显式 **第三方云端 AI 数据共享同意门禁**（支持一键撤销；本地推理与离线沙盒豁免），并发布零遥测 **[隐私政策](https://dive.makeup/privacy)** 与 **[支持中心](https://dive.makeup/support)**。 |
| **通道隔离商店打包管线** | 严格隔离双商店构建标签：**`-tags=mygo_appstore,mas`**（Mac App Store，通过 **0-SPI 门禁**）与 **`-tags=msstore`**（Microsoft Store，内置 **PerMonitorV2 DPI 清单** 并通过 **WACK 24/24** 打包校验流水线）。 |

</details>

<details>
<summary><strong>v0.5.0 – v0.5.3 里程碑回顾（5 后端本地引擎、2× 缩放定位与 OS 安全加固）</strong></summary>

`v0.5.3` 将统一本地引擎扩展为 **5 后端（`内置引擎 | Ollama | LM Studio | AMD Lemonade | Apple oMLX`）** 并贯通主交互、决策 L1、定位 L2、规划 L3 与独立语音 STT/TTS，新增 **2× 局部缩放定位与 Classic 只读 `inspect_roi` / `inspect_region`**，全面硬化 **OS 安全、锁屏检测、Windows Unicode 路径与家目录路径脱敏**，并落地 **Qwen 单事务工具对账、短语音防误触发确认与官方 Host KV 缓存键**：

| 能力支柱 | v0.5.0 – v0.5.3 已落地能力 |
| :--- | :--- |
| **5 后端本地引擎：AMD Lemonade 与 Apple oMLX（`v0.5.3`）** | 主模型、L1 决策、L2 定位、L3 规划与语音 STT/TTS 统一支持 **`内置引擎 | Ollama | LM Studio | Lemonade（:13305 自动 /v1 -> /api/v1 回退）| oMLX（:8000）`**（内置 Lemonade Whisper/Kokoro 与 OpenAI TTS 一键预设）；本机端口隔离钥匙串槽位严格不与云端密钥混用（兼容无钥匙串 Linux 环境），新增 `catalog-verify.yml` 周期巡检下载直链。 |
| **OS 安全、局部缩放定位与语音协议加固（`v0.5.3`）** | macOS `primary+tab -> ctrl+tab`、`cmd/alt+tab` 强制 L3 高危+物理手势确认（`NeedsHand`）、无坐标滚动审批前权威解析、审批后严格新鲜度校验、三态锁屏/屏保 fail-closed 检测（`SystemParametersInfoW` AST 常量守卫）、仅限 settle 的光标闪烁过滤、Windows Unicode 短路径降级与跨平台家目录脱敏；2× 双线性缩放裁剪（`DecodeConfig` 解压炸弹防护 + 敏感区/多 Tile 敏感帧 fail-closed）、Classic 只读 `inspect_roi` / Anthropic `inspect_region` 确定性坐标反映射与 `/v1/responses` 定位；STT 静音零合成注入、可选短语音入框确认（8 语种紧急停止词豁免）、Qwen 单事务工具对账、多屏整批 LiveBar 视觉避让与官方 Host KV 缓存优化。 |
| **统一本地引擎、下载安全与视觉降噪（`v0.5.2`）** | 主模型与 L1/L2/L3 统一接入本地引擎，严格隔离本机回环凭据并无损保留云端自定义草稿；加固 HTTPS/443 CDN 重定向白名单（`xethub` / `cdn-lfs` / GitHub Releases，17/17 实链探测通过）、symlink 防护与 `Start()` 模型 SHA-256 校验，以封闭错误码 `local_llm_err:*` 彻底杜绝预签名 URL/路径/stderr 泄露；移除幻觉模型并收口核实版单一目录，统一两级等高芯片与折叠式信息层级，并重绘 252px 16:10 比例显示器授权卡片。 |
| **豆包实时原生接入与 Responses API** | 新增 **`Doubao-Seed-Realtime-1.0`** 官方 JSON V3 实时主模型适配器，严格隔离豆包语音（`openspeech.bytedance.com`）与火山方舟（Ark）双密钥槽、支持响应 ID 隔离与静音保活提示；自定义主模型、L3 规划器与 `dive-runtime` 全链路支持 **OpenAI `/v1/responses`**（强制 `"store": false`）。 |
| **纯 Go Voice UX 全双工引擎** | 统一 `MicArbiter` / `MicLease` 与生产态 Hands-Free 连续采集；两级空闲省 Token（**60s 软休眠 + 400ms Pre-roll 环形预缓冲**零重复零丢首字本地唤醒、**10 分钟硬超时自动断开**）；解码器读出驱动的 `PlaybackReference` + 可选实验性 `CorrelatedEchoFilter`；按真实能力分层的四态 `TurnJudge`；零自由文本纯枚举 `SessionLedger` + `PoliteScheduler`；以及零联网离线评测 `dive-launcher --replay-turns`。 |
| **双栏大师工作室与内嵌本地大模型** | 左栏按角色分组 + 必填/可选徽章，支持全角色草稿态可取消一键连通性测试、920×640 紧凑预设折叠、内嵌 `llama-server` 本地 GGUF 引擎（Thin / Bundled 双包发布）、macOS 默认可截屏与 Windows 原生图标，并提供完整 8 语种软件界面与多语言 README。 |
| **系统焦点、音频与诊断全面加固** | Broker 审批后 `<=400ms` 有界焦点恢复等待、Broker 权威注入 `TargetPID` 与 macOS/Windows `ActionFocusWindow` 精确句柄/PID 校验、WASAPI 蓝牙麦克风瞬态自动重连、LiveBar `WorkArea` 安全区停靠持久化、Qwen `response.done` 工具缓冲、Gemini `inputTranscription`、全屏语义 vs 光标指代区分与零剪贴板脱敏诊断报告原子 `0600` 导出。 |

</details>

<details>
<summary><strong>v0.4.1 – v0.4.2 里程碑回顾（Glacier Silk 视觉、S01–S32 安全与签名）</strong></summary>

`v0.4.2` 基于 **MyGo `v1.0.0-beta.14`** 全面重构了模型配置体验，新增 Glacier Silk 质感视觉打磨与 Apple Developer ID 签名公证正式版，并将对抗安全矩阵强化至 **S01–S32**：

| 能力支柱 | v0.4.1 – v0.4.2 已落地能力 |
| :--- | :--- |
| **Glacier Silk 视觉与三栏模型中心** | 将 **模型与密钥** 重构为清晰的 **主模型（含 4 套一键场景画像）/ 进阶分工（L1/L2/L3 与语音）/ 服务商密钥保险库** 三页签，搭配 Fluent 质感冰川表面与 macOS CoreText / Windows DirectWrite 2× 高分字体。 |
| **MyGo `beta.14` 与交互式配置** | **控制中心 → 常规** 新增原生 `ui.ShortcutRecorder` 快捷键录制器（先注册新键再注销旧键的原子热替换 + 系统冲突拦截与失败回滚）；**关于** 页新增纯按需手动 **检查更新**（零后台联网、SSRF 严格锁死官方 Release API）。 |
| **实时能力目录与 Harness 韧性** | 内置实时多模态能力目录（显式标注 GLM 视频模式无 Function Calling 等限制、强化 OpenAI `gpt-realtime-2.1` 协议契约测试）；Classic 引擎新增结构化澄清暂停（`RunPausedClarification`）、3 轮未提交规划拒绝熔断、排除边缘 8% 的屏幕无变化提示与 Fail-Closed 断点续跑校验（`CheckpointState`）。 |
| **纵深安全体系（S01–S32）** | 新增不可绕过的 **`window_close` 硬下限**（拦截 `Cmd+Q` / `Ctrl+Q` / `Alt+F4` / `Cmd+W` / `Ctrl+W` / `AXCloseButton` 及 8 语种关闭窗口/退出应用操作）、Broker 可信边界一次性热键归一化（`primary+x`、`shift+enter`）、`<=150ms` 有界落稳单次 `VerifyTargetPatchStable`（漂移永久拒绝绝不重试）与可选 `<=24px` 有界微抖动死区。 |
| **白板指示指针与 AX 父容器消歧** | 新增只读 **`AnnotPointer`** 指针光标标注（含密码框避让与 Epoch 清屏），macOS/Windows 辅助功能快照新增经脱敏截断的 **`ParentTitle > Name`** 父容器消歧定位。 |
| **代码签名合规政策** | 正式发布 **[代码签名政策（CODE_SIGNING_POLICY.md）](docs/CODE_SIGNING_POLICY.md)**（macOS 正式版已启用 Apple Developer ID 签名与官方公证；因 `MITNC-1.0` 为源代码可用而非 OSI 认证开源协议，未来 Windows 签名将采用商业/组织 Authenticode 证书或 Microsoft Store 签名）。 |

</details>

<details>
<summary><strong>v0.4.0 架构基线回顾（5 阶段核心能力）</strong></summary>

- **四层模型中心与场景画像**：4 套一键场景画像（离线练习 / 本地隐私 / 混合推荐 / 云端旗舰），完整 L0/L1/L2/L3 与独立 STT/TTS 路由，可选 CLI 订阅桥接（[ADR-0006](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)），切换 `BaseURL` 自动清空旧 Key 防串号。
- **精准感知与混合定位**：AX/UIA → SoM → 编号导航 → VLM 混合定位管线（[ADR-0005](docs/adr/0005-m15-optional-accessibility-boundaries.md)）、36 槽防重叠 Set-of-Mark、Windows HDR SDR 白点亮度 LUT 校准与 6 时钟延迟观测。
- **白板 DSL v2 与 $0 本地教学**：60fps 渐进矢量笔迹、`bbox` 反馈与增量 `erase(ids)`、`$0` 本地 GuideMode 与 LocalWatcher、实时中途纠偏队列、安全工作流模板与 LiveBar 智能避让。
- **MCP 2.0 与 Linux M4 正式版**：先观察后行动守卫、`<15ms` 抢占急停、本地回环 HTTP/SSE 桥接、Linux Wayland/wlroots 8 变换与 X11 正式支持、`--doctor --json`、`--bench --json` 与 6 架构 `CGO_ENABLED=0` CI 门禁。

</details>

---

## 四步人机协同闭环

<p align="center">
  <img src="./docs/assets/readme/zh/workflow.svg" width="100%" alt="Dive Makeup 四步人机协同闭环：隐私边界观察、透明画圈指引、隔离审批执行、随时物理接管" />
</p>

- **系统级自画面排除，零自污染**：在 macOS 使用 `SCContentFilter`、在 Windows 使用 `WDA_EXCLUDEFROMCAPTURE`、在 Linux 使用 Portal/X11 排除自身悬浮条与标注窗，配合区域遮蔽兜底与自污染自动检测，避免模型“看见自己画的圈”陷入死循环。
- **隐私安全硬下限**：前台切换至密码管理器、系统认证窗、安全输入（SecureInput）、锁屏或受保护终端时自动暂停或遮蔽采集；并支持单应用 **Private Mode** 将采集严格裁剪至唯一授权应用 PID。
- **内置离线沙盒与原生 GPU 回放**：无需 API Key 即可在 3 套内置离线练习工作区体验实时画圈指引，并可在 100% 原生 GPU 时间轴中逐帧回放任务过程。

---

## 下载与平台支持

前往 **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)** 下载对应系统的预编译安装包：

| 操作系统 | 支持架构 | 发布产物 | 支持状态 |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`、`.app.tar.gz` | **完整原生支持** — ScreenCaptureKit、CoreGraphics、AudioCapture、CGEventTap 与可选 AX 定位；正式发布启用 Apple Developer ID 签名与官方公证 |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`、`-portable.zip` | **完整原生支持** — DXGI 桌面采集、HDR LUT 映射、`WDA` 窗口排除、`SendInput`、Win32 UIA 定位与底层物理键鼠抢占钩子（当前为未签名包，详见[代码签名政策](docs/CODE_SIGNING_POLICY.md)） |
| **Linux（Wayland &amp; X11）** | `amd64`, `arm64` | `-preview.deb`、`-preview.rpm`、`-preview.pkg.tar.zst`、`-preview.tar.gz`、AUR `divemakeup-bin` / `divemakeup` | **M1 只读 + 原生 Wayland/X11 M1.5 预览（`CGO_ENABLED=0` `purego`）** — Wayland（Portal/PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal）与 X11（`libX11`/`libXrandr`/`XTEST`）、`evdev` 物理接管守卫、wlroots 8 变换坐标、`SO_PEERCRED` IPC 与 MCP 2.0。Arch Linux：`sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` 或 `yay -S divemakeup-bin`。 |

---

## 快速上手

### 1. 本地编译与启动

环境要求：**Go 1.27.5**（`GOTOOLCHAIN=local`）。请始终通过统一入口 `dive-launcher` 启动，它会按最小权限原则默认仅拉起只读教学界面：

```bash
# 编译全部 7 个兄弟进程二进制
go build -o bin/ ./cmd/...

# 启动 Dive Makeup（默认进入 M1 只读教学模式；默认跟随系统语言，支持 8 种界面语言）
./bin/dive-launcher --lang zh
```

### 2. 离线体检、性能基准、零网络评测与 MCP 配置

```bash
# 严格只读健康体检（零网络访问，绝不输出任何凭据；支持 --json）
./bin/dive-launcher --doctor --json

# 运行内置本地微基准（DSL 解析 p95、画布误差、停顿率）
./bin/dive-launcher --bench --json

# 运行零网络确定性评测套件（3 套沙盒 + DSL 解析 + L0 决策规则）
./bin/dive-launcher --eval

# 输出可直接粘贴的 MCP stdio 配置（支持：default、antigravity、agy、claude、cursor、codex、opencode、all）
./bin/dive-launcher --print-mcp-config --mcp-host antigravity
```

<details>
<summary><strong>开发者完整门禁校验、开源协议审计与本地打包命令</strong></summary>

```bash
# 运行全部 CI 安全与 6 目标架构跨平台门禁（Zero-MyGo、ADR-0002/0004/0005/0006 白名单、
# AST 门禁 2b–2e、7 二进制 × 6 架构 CGO_ENABLED=0 交叉编译、全量单测、CGO_ENABLED=1 -race、go vet）
./scripts/check_gates.sh

# 审计全部第三方 Go 依赖开源协议（强制仅允许 MIT/BSD/ISC/Apache-2.0）
./scripts/check_third_party_licenses.sh

# 本地构建可复现桌面安装包
VERSION=0.7.12 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## 多进程纵深隔离架构

Dive Makeup 将 MyGo 原生 GPU 界面层与 **零 MyGo 纯 Go 核心引擎** 彻底解耦（覆盖 `darwin/arm64`、`darwin/amd64`、`windows/amd64`、`windows/arm64`、`linux/amd64`、`linux/arm64` 全部 6 目标的 `CGO_ENABLED=0` 构建）。即便 UI 层未来替换或遭遇异常，写操作权限仍严格封锁在操作系统级身份校验 + HMAC 认证 IPC 与独立审批进程之后。

<p align="center">
  <img src="./docs/assets/readme/zh/architecture.svg" width="100%" alt="Dive Makeup 多进程纵深安全隔离架构图：涵盖 dive-launcher、只读 dive UI、M1.5 受控执行平面与 M2/M3 开放式 Harness" />
</p>

| 二进制进程 | 核心职责 | 硬性安全隔离门禁 |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | `.app` / MSIX / Linux 唯一用户入口、模式编排器、`--mcp-stdio`、`--print-mcp-config`、`--doctor`、`--bench`、`--eval` | 零 MyGo（Gate 1）、严禁链接 Broker/Executor/Store/SQLite（Gate 2e） |
| `cmd/dive` | 原生 GPU 只读教学界面、Onboarding、四层模型控制中心、悬浮条模式切换、白板叠加层、原生 Replay 回放 | ADR-0002/0004 白名单、AST 门禁 2b–2d + `uiclient-readonly`、零写入/存储/直连 IPC |
| `cmd/dive-broker` | 会话唯一 `SafetyBroker`、OS 身份 + HMAC-SHA256 双向认证 AF_UNIX IPC、OS 执行器、`ActionJournal` 撤销栈、SQLite 单写者 | 零 MyGo（Gate 1）、未就绪接管监听与目标校验前拒绝启动写入、继承 stdin 管道握手 |
| `cmd/dive-approval` | 极简常驻独立交互审批窗（读到底部 + 350ms 武装全新鼠标按压释放手势，屏蔽键盘回车误触） | 严禁链接 DSL/UI/`uiclient`/launcher/Broker/Executor/Store（Gate 3） |
| `cmd/dive-supervisor` | Broker 看门狗与崩溃兜底 `InputLedger` 按键释放器（独立于 Windows Job Object） | 零 MyGo（Gate 1） |
| `cmd/dive-runtime` | 双引擎提议器（实时教学 + OpenAI/Anthropic 兼容经典规划器、L0–L3 分层决策、AX/SoM 混合定位与后置校验） | 零 MyGo（Gate 1）、严禁链接 Broker/Executor/Store（Gate 2e） |
| `cmd/dive-mcp` | 官方 Go MCP SDK（`stdio` + 本地回环 HTTP/SSE）服务，支持先观察后行动守卫与 `<15ms` 抢占急停 | 零 MyGo（Gate 1）、严禁链接 Broker/Executor/Store（Gate 2e）、stdout 纯净 JSON-RPC |

---

## 质量保障、模糊测试与真机 E2E

Dive Makeup 结合了 Go 原生模糊测试、协议黄金契约样本（`tests/fixtures/protocol_fixtures.jsonl`）、**S01–S32** 对抗安全矩阵、防漏跑视觉清单门禁与真实桌面操作系统 E2E 自动化验证：

```bash
# 针对 6 大核心包执行 Go 原生模糊测试（dsl、ipc、domain、privacy、realtime/{qwen,gemini}、store）
make fuzz FUZZ_TIME=10s

# 运行核心路径微基准测试（DSL 解析、HMAC IPC 帧编码、多屏旋转坐标变换、1080p 自污染扫描）
make bench

# 运行离线视觉回归套件并强制校验防漏跑清单（78/78 用例全部计入且不可静默跳过）
make visual-offline
```

真机桌面级自动化验收详情（包含 Windows 11 `pywinauto` UIA + 透明穿透 + 强杀 Broker 恢复、macOS `CGWindow`/`AXUIElement` + 密码管理器隐私对抗、Ubuntu X11/Wayland 实测，以及独立 `@midscene/computer` 黑盒 AI 体验探索）请参见 **[`qa/README.md`](qa/README.md)**。

---

## 路线图

| 里程碑 | 状态 | 核心目标 |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | 已发布 | 多进程隔离（`ADR-0001`–`0006`）、M1 只读教学与 M1.5 `SafetyBroker`、四层模型中心、5 后端本地引擎、豆包/Responses、MCP 2.0、Linux M4 与 S01–S32 安全矩阵 |
| **`v0.6.0`** | 已发布 | **桌面技能生态**（`dive.makeup/zh/skills`，13 套签名 Apache-2.0 视觉技能、`SKILL.md` 兼容、录制技能）与 **双商店合规打包**（云端 AI 同意门禁、MAS 0-SPI 与 Microsoft Store WACK 24/24） |
| **`v0.7.0`** | 已发布 | **灵动岛悬浮条（`260×44` + `368px` IslandSheet）与 8 行快捷设置**、四步引导与 1+3 AI 配置、10 平台密钥注册表、只读 CLI 桥接（`!mas && !msstore`）、音频 RMS 吉祥物与叠加动效、8 语种加固 `dive-approval`，以及 **Issues #11 &amp; #12** 修复 |
| **`v0.7.1` – `v0.7.2`** | 已发布 | **Windows 11 真透明悬浮灵动岛与 `44×44` MiniOrb 合成**、**对称 2+2 模型设置**、**10 平台 OS 密钥库** + 持久化自定义回环端口、**13 套官方桌面技能（8 语种界面）**、Broker 同步 `460×280` 安全角审批（`MsgApprovalWindowBounds`）、探针前 `WDA_EXCLUDEFROMCAPTURE`、AB-BA 死锁消除、8 语种 UAC/Polkit 隐私底线、无正则 `RedactUserHomePath` 与标准 `Apache-2.0` `LICENSE` |
| **`v0.7.3`** | 已发布 | **Linux M1 原生只读采集（Issue #14，Wayland Portal/PipeWire + X11 `purego`，`CGO_ENABLED=0`；M1.5 为 Preview/规划中）**、**全平台空闲麦克风自动启动**、`ProxyFromEnvironment`（OpenAI/Custom/Doubao）、韩文填充隐形字符审批/工作流防护、推理模型 `max_tokens` 余量、UTF-8 BOM 配置容错、Gemini Live `mediaResolution`、GitHub 更新检查 403/429 回退与 `cloudflare/circl v1.6.3` |
| **`v0.7.4`** | 已发布 | **Logo 呼应 AI 操作光标与 270° 引导环**（M1 教学/技能幽灵光标 + M1.5 实时执行反馈）、零明文 `输入中` 徽章与安全快捷键芯片、4 档动效强度（`跟随系统`/`完整`/`克制`/`关闭`）、终态 TTL 清除与 8 语种微徽章 |
| **`v0.7.5`** | 已发布 | **LiveBar 受控执行端到端**（`dive-runtime -stdin-bootstrap` + 持久化 `MsgActionResult` 审批续跑 + 厂商 Chat/VL 回退）、**Qwen3.8-Omni-Flash-Realtime** 嵌套 `tools` schema + 真实 `ApplyResultCh` 叠加提交确认 + 反幻觉提示、`LocalLLMManager.CancelDownload` 秒级取消（`downloadGen` 与分块进度）、8 语种离线沙盒（零 25px 偏移）、macOS 纯透明 LiveBar/QuickInput 与控制中心可点击模式药丸 |
| **`v0.7.6`** | 已发布 | **Direct 构建默认 AI 自动操作**（`controlled_exec` + `ApprovalTierRelaxedSafe`；保留不可绕过 `SafetyBroker` 硬底线；MAS 严格只读）、**全界面一键模式切换器**（LiveBar/QuickInput 徽章、QuickSettings 三段切换、控制中心卡片）、**执行模式自动截图**（本地回环或 `<provider>:screen` 同意；尊重 `ax_only`）、**macOS 辅助功能/输入监控一键跳转授权**（白名单 IPC + 即时重试），以及 **`policyRevision` 原子交接 / 配置损坏 fail-closed / `--mcp-stdio` 档位 / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID` 安全加固** |
| **`v0.7.8`** | 已发布 | **10x 开箱即用 Skydive 执行引擎**（Broker 审计 `open_url`/`open_app` `<100ms`、`actions[1..4]` 微批次、Top-40 AX `element_id` 索引、多信号 `PostVerifier`、无变化熔断器、单 Key 默认视觉）、**FluidCursor 2D 彗尾动效**（`0ms` 270° 冰蓝扫描环、`240–1050 px/s` 拖影融合、5 种语义形态、克制接管提示、实验性 Windows 直绘系统级 FluidCursor）、**实时语音直达操作**（Qwen Omni/OpenAI Realtime `0ms` 执行、`<30ms` 8 语种语音急停、澄清反问续跑、一键本地 Whisper 回退、菜单栏计时器）、**跨平台深度加固**（macOS `excludingApplications`、`UCKeyTranslate` AZERTY/QWERTZ/Dvorak、Windows 双屏焦点等待、Linux 纯 Go Wayland/X11 `zwlr_virtual_pointer_v1`/`zwp_virtual_keyboard_v1`/`RemoteDesktop`/`XTEST` + `evdev` 守卫）与 **`MITNC-1.0`** *（合并 `v0.7.7`）* |
| **`v0.7.9`** | 已发布 | **4 档操作安全模式**（虚拟机专用 `全开放` + 物理指针确认门禁、零打扰 `AI 自动`、悬浮条设置首屏与 `dive-approval` 内联一键 4 档切换器、8 语种实时响应）、**60fps 鼠标跟随 AI 光标伴侣**（发光箭头 + 2D 彗尾飘带 + 状态胶囊、`28ms` 轮询、`0%` 空闲负载）、**Windows 11 MSIX 与多实例 `--mcp-stdio` 池加固（`#16`）**（无句柄 `FindFirstFile` 重解析标签校验、每会话隔离 SQLite/`InputLedger` 目录 + `--data-dir`/`DIVE_DATA_DIR`、1000Hz 钩子队列）、**OpenCode Go 预设与推理模型兼容（`#17`）**（`opencode.ai/inference/go/v1`、5 大预设 + 自定义模型、匿名 `x-opencode-session`、推理抑制与 `<think>` 剥离、2048 token / 45s、文本 + Top-40 AX 回退）与 **macOS 审批后焦点恢复、像素容差与触控板加固（`#18`）**（RPC 前关闭审批窗、`TargetRevision` 回弹容错、`240x108` RGB 校验与 90ms 沉降、弹窗内微拖拽排除） |
| **`v0.7.10`** | 已发布 | **全双工语音四件套守卫**（投机音频/转写门控、`0.15` 附和音压低、诚实失败提示与起音保护）、**9 线方向滚动校验与 120ms 沉降**（像素相关性捕获反向/无变化滚动）、**「仅限单个窗口」作用域锁定与 5 行「检查我的电脑」自诊断**（`ipc.MsgSetWindowLock`、脱敏 `locked_app_label`）、**分块输入物理按键让位与 `GetWindowBand` UAC 让位**（`DispatchedRunes`、语义防重放、高权限弹窗让位）、**MCP 先观察（`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`）、冷却回退、会话成本 HUD 与 OpenAI `Priority` 档位** 与 **`SenseVoice-Small int8`（~166 MB）离线语音识别**（`sherpa-onnx` `v2.0.4`，Direct 构建） |
| **`v0.7.11`** | 已发布 | **语音输入与实时重连重构**（轻点 `&lt;300ms`/长按 `&gt;=300ms` 双模语音、受控执行空闲态蓝色 `[🎤]` 常驻、三段式准备/聆听/识别反馈、空闲 WebSocket 静默回收与自动重连、重试自动同步未保存草稿、百炼/千问密钥兜底与 `IssueCaptureTransientBusy` 解耦）与 **浏览器/macOS 规划器稳定性（`#18`）**（HTTP+CLI Bridge 共享字段别名归一化与原子微批预校验/最多 2 次零截图重试、非持锁 `ErrObservationChanged` 退避 `60→110→160ms`、macOS 台前调度壳层过滤 + 最小权限 `"desktop"` 唤醒 + 双采样 `Bounds` 沉降、锁定模式 `AXFrontmost` 回退与只读 `LDMGlobalEnabled` 诊断、`220ms` 轻点击异步复采样与防重复熔断） |
| **`v0.7.12`** | **已发布（目前版本）** | **三层精准浏览器 `open_url` 路由**（显式 `Action.App`、`SafetyBroker` 持锁前台浏览器继承 `1 A` 与 `LastOpenedBrowser` 记忆、全串锚定复合 0-Token 微指令）、**单窗口锁 `open_url` 拦截与可信浏览器启动**（禁引号/反斜杠 URL、macOS `-b &lt;BundleID&gt;`、Windows `HKLM`/系统路径、Linux 异步可信前缀）、**macOS `proc_pidpath` 本地化免疫识别**、**HTTP `413` 自适应缩图重试** 与 **原生 `node24` 工作流 + Gate 0 门禁** |
| **`v0.8` – `v0.9`** | 规划中 | 任务级加密上下文记忆、**`Dive Runtime`** 无头 Go SDK（面向各类 AI Harness）与 **`Dive Benchmark`** 可复现公开评测基准 |
| **`v1.0`** | 规划中 | 全平台稳定性认证、第三方安全审计与全渠道商店/包管理器分发 |

---

## 架构决策与合规文档

Dive Makeup 为 **100% 洁净室（Clean-Room）** 实现，当前采用 **MIT + NO CLAUDE License（`MITNC-1.0` / `LicenseRef-MITNC-1.0`，源代码可用）**——向除 Anthropic, PBC 及其关联方、自动化爬虫与训练管线之外的所有人授予类似 MIT 的权限——不含任何 AGPL、GPL、未授权或闭源商业代码及素材。历史版本 **`v0.2.0`–`v0.7.6`** 仍适用其原 **Apache-2.0** 协议；第三方依赖保留其各自许可协议（见 [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)）。

- [桌面技能目录（`dive.makeup/zh/skills`）](https://dive.makeup/zh/skills)
- [隐私政策（`dive.makeup/privacy`）](https://dive.makeup/privacy)
- [支持中心（`dive.makeup/support`）](https://dive.makeup/support)
- [Glacier 陶瓷与液态玻璃界面设计规范](docs/DESIGN.md)
- [产品演进路线图 Roadmap（`v0.7.12` – `v1.0`）](docs/ROADMAP.md)
- [ADR-0001：架构基线](docs/adr/0001-architecture-baseline.md)
- [ADR-0002：M1 只读隔离边界](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003：M1.5 受控执行与 SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004：统一多进程启动器与只读 RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005：M1.5 可选辅助功能定位边界](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006：可选 CLI 订阅桥接信任边界](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Clean-Room 来源与合规声明](docs/CLEANROOM.md)
- [代码签名政策（Apple 公证与 Windows Authenticode）](docs/CODE_SIGNING_POLICY.md)
- [Microsoft Store 7.20 合规披露草案](docs/compliance/ms-store-7.20-draft.md)
- [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)

> **商标与独立性声明**：*Skydive* 与 *ChatGPT* 为 OpenAI 旗下产品/商标。**Dive Makeup** 是一款独立研发、100% 洁净室 `MITNC-1.0` 源代码可用的 Skydive 替代项目，与 OpenAI 无任何隶属、赞助或背书关系。
