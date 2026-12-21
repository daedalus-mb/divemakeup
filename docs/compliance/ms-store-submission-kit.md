# Dive Makeup — Microsoft Store (MSIX) Submission Kit

## 1. Locked Microsoft Partner Center Identity

| Field | Exact Partner Center Value |
| :--- | :--- |
| **Store Product ID** | `9NDRJ6LKX5BK` |
| **Reserved Display Name** (`Package/Properties/DisplayName`) | `Dive Makeup` |
| **Package Identity Name** (`Package/Identity/@Name`) | `53660AlanM.DiveMakeup` |
| **Publisher ID** (`Package/Identity/@Publisher`) | `CN=84AC3716-04E0-4D67-8951-0D3E51674CA0` |
| **Publisher Display Name** | `AlanM.` |
| **Package Family Name (PFN)** | `53660AlanM.DiveMakeup_909n0052ampem` |
| **Store Deep Link** | `ms-windows-store://pdp/?productid=9NDRJ6LKX5BK` |
| **Minimum Windows Version** | `10.0.19041.0` (Windows 10 2004 / Windows 11) |
| **Package Version (Non-Zero Major, 4th Segment 0)** | `1.0.0.0` (maps 1:1 from app version `1.0.0`) |
| **Target Architectures** | `x64` (`amd64`) + `arm64` bundled as unsigned `.msixbundle` |
| **Store Signing State** | **Unsigned** (Microsoft signs after Store certification) |
| **Build Tags** | `-tags=msstore` (Policy 10.2.7 Strategy A: disables external `llama-server.exe` downloads & GitHub self-updater) |

---

## 2. Restricted Capability Justification (`runFullTrust`)

Paste the following factual explanation into Partner Center's **`runFullTrust` restricted capability justification** field:

> Dive Makeup is a packaged classic Win32 desktop application (`packagedClassicApp`, `mediumIL`) written in Go with the MyGo native GPU UI framework. It requires `runFullTrust` to provide real-time visual screen tutoring with click-through transparent overlays across multi-monitor Windows desktops and optional user-approved workflow guidance. The application uses native Win32, DXGI Desktop Duplication, DWM (`WDA_EXCLUDEFROMCAPTURE`), Windows UI Automation (UIA), WASAPI microphone capture, Job Objects, and Windows Credential Manager APIs for display observation, own-window capture exclusion, audio input, process lifecycle isolation, and secure API key storage.
>
> By default, the single Start Menu entry point (`dive-launcher.exe`) launches only the strictly read-only UI companion (`dive.exe`). Six same-package sibling executables live alongside `dive-launcher.exe` inside the signed MSIX package: `dive.exe` (read-only UI and overlays), `dive-broker.exe` (policy & safety broker), `dive-approval.exe` (independent high-risk gesture approval window), `dive-supervisor.exe` (crash/cleanup watchdog), `dive-runtime.exe` (optional planner runtime), and `dive-mcp.exe` (optional local MCP stdio adapter), plus a `windows.appExecutionAlias` (`dive-launcher.exe`) for CLI diagnostics. The optional controlled execution processes are NEVER started automatically; they launch only after explicit two-step in-app user consent, enforce human-takeover instant abort via low-level input observation (`WH_KEYBOARD_LL`/`WH_MOUSE_LL`), and use `SendInput` only for individually approved user actions.
>
> Dive Makeup does not request administrator elevation (runs strictly at `mediumIL`), does not install kernel drivers or Windows services, does not modify system-wide settings or registry keys, does not download or execute external binaries (`-tags=msstore` disables external runtime downloads and self-updates in compliance with Store Policy 10.2.7), and operates no developer cloud backend. All full-trust behavior runs strictly inside the signed application package under the interactive user's account.

---

## 3. Certification Notes (Additional Testing Information for Microsoft Reviewers)

Copy into Partner Center **Submission Options → Notes for certification**:

```text
Thank you for certifying Dive Makeup (Store ID: 9NDRJ6LKX5BK).

1. ZERO-ACCOUNT, ZERO-API-KEY TESTING (3 BUILT-IN OFFLINE SANDBOXES)
No account login, no payment, and no external API key are required to test the application:
- Launch "Dive Makeup" from Start Menu.
- Complete or skip Onboarding ("Skip / Try Offline").
- Open Control Center -> Practice & Replay (or LiveBar menu -> Practice Sandboxes) and run any of the 3 built-in offline sandboxes: "flyer_annotate", "guide_finder", or "mock_form".
- Enter any text prompt in Quick Input (e.g., "Highlight the submit button") to verify real-time transparent click-through overlay annotations, step badges, and one-click Stop controls with zero network access.

2. THIRD-PARTY AI CONSENT & REVOCATION (POLICY 10.5)
- Optional BYOK cloud AI providers (OpenAI, Google Gemini, Alibaba Cloud Qwen, ByteDance Doubao, DeepSeek, Anthropic Claude, OpenRouter, Groq, SiliconFlow, Cloudflare Workers AI, or custom HTTPS endpoints) require explicit per-provider user consent before any screen capture, audio, or text leaves the device.
- To verify: configure any cloud provider in Models -> click Start Live -> observe the consent prompt naming the provider, data types, and https://dive.makeup/privacy -> click Cancel (nothing is sent) or Agree & Continue -> revoke anytime in Control Center -> Privacy & Budget -> "Revoke Third-Party AI Consents".
- Local loopback inference (Ollama, LM Studio, AMD Lemonade Server on 127.0.0.1) runs 100% locally.

3. STORE POLICY 10.2.7 & WACK NOTES
- Online downloading of external llama-server executables and in-app GitHub self-update prompts are disabled at compile time (-tags=msstore). Updates are managed exclusively by Microsoft Store.
- All 7 packaged .exe files are spawned strictly from the signed package root via verified sibling path inspection (CreateProcessW) with OS peer verification; the app never invokes cmd.exe or powershell.exe (occurrences of those strings in binary metadata are read-only privacy/risk-classification blocklist entries).
- Privacy Policy: https://dive.makeup/privacy
- Support: https://dive.makeup/support
```

---

## 4. Bilingual Store Listing Copy (EN & ZH-CN)

### English (en-US)

- **Product Name**: `Dive Makeup`
- **Short Description**:
  > Real-time visual & voice AI screen tutor with transparent click-through overlays, offline practice sandboxes, and privacy-first BYOK or local model support.
- **Full Description**:
  > Dive Makeup is a source-available, privacy-first real-time visual and voice screen tutoring companion for Windows 10/11. Instead of wall-of-text answers, Dive Makeup guides you directly on screen with crisp, transparent, click-through spotlights, focus frames, arrows, and numbered step badges.
  >
  > **Key Features**
  > - **Read-Only by Default**: Starts strictly in non-intrusive visual tutoring mode. You stay in complete control with instant Interrupt and Stop controls.
  > - **3 Built-In Offline Practice Sandboxes**: Try the full visual guidance workflow immediately with zero API key and zero network traffic (`flyer_annotate`, `guide_finder`, `mock_form`).
  > - **Privacy-First Architecture**: Zero developer telemetry and no Dive Makeup cloud account. Automatic Safety Pause immediately halts capture whenever password managers, OS authentication/UAC prompts, lock screens, or protected terminals appear. API keys are stored strictly in Windows Credential Manager.
  > - **Explicit Third-Party AI Consent & Instant Revocation**: Connect your own API keys (BYOK) for compatible cloud AI providers or connect directly to local loopback inference servers (such as Ollama, LM Studio, or AMD Lemonade Server on `127.0.0.1`). Every remote cloud provider requires explicit per-provider consent before sending any screen frame or audio, with one-click revocation in Privacy & Budget.
  > - **Optional Two-Step Controlled Execution**: For advanced workflows, users may explicitly opt into guarded step-by-step assistance protected by an independent approval dialog and immediate human-takeover abort.
  > - **8 Built-In Languages**: English, Simplified Chinese, Traditional Chinese, Japanese, German, Korean, Spanish, and French.
  >
  > **Trademark & Affiliation Notice**
  > Dive Makeup is an independent source-available project (`MITNC-1.0` / `LicenseRef-MITNC-1.0`; historical releases `v0.2.0`–`v0.7.6` remain under Apache-2.0). Compatibility with third-party AI APIs and local inference servers (including OpenAI, Google Gemini, Alibaba Cloud Qwen, ByteDance Doubao, DeepSeek, Anthropic Claude, OpenRouter, Groq, SiliconFlow, Cloudflare Workers AI, Ollama, LM Studio, and AMD Lemonade) is provided via user-supplied credentials or local endpoints. All product names and trademarks are the property of their respective owners; Dive Makeup is not affiliated with or endorsed by any third-party AI provider.
- **Release Notes (1.0.0)**:
  > Initial Microsoft Store release (v1.0.0): real-time visual & voice screen tutoring, 3 offline practice sandboxes, explicit per-provider third-party AI data consent & revocation, local loopback server connectivity (Ollama, LM Studio, Lemonade), 8 UI languages, and full Windows 11 HiDPI & unplated icon assets.

### 简体中文 (zh-CN)

- **产品名称**：`Dive Makeup`
- **简短说明**：
  > 源代码可用、隐私优先的实时视觉与语音屏幕导师：透明点击穿透屏幕标注、离线练习沙盒，支持自带密钥（BYOK）及本机本地模型连接。
- **完整说明**：
  > Dive Makeup 是一款源代码可用（MITNC-1.0）、隐私优先的 Windows 10/11 实时视觉与语音屏幕引导助手。告别冗长文字教程，直接通过透明点击穿透聚光灯、高亮框、引导箭头与步骤编号，在你的屏幕上直观指出每一步操作位置。
  >
  > **核心特性**
  > - **默认只读引导，安全无打扰**：默认仅提供只读屏幕视觉与语音引导，不接管鼠标键盘，随时一键打断或停止。
  > - **内置 3 个 100% 离线练习沙盒**：无需账号、无需 API Key、零网络请求，安装后即可直接体验完整视觉标注流程。
  > - **隐私硬底线与零遥测**：无 Dive Makeup 自有云端账号，不收集任何开发者遥测数据；遇到密码管理器、系统锁屏/UAC 认证界面或受保护终端时自动触发安全暂停；所有 API Key 仅存放在 Windows 凭据管理器中。
  > - **逐服务商知情同意与一键撤回**：支持自带密钥（BYOK）连接兼容的第三方云端 AI 服务，或直连本机回环推理服务（Ollama、LM Studio、AMD Lemonade 等）。向任何云端第三方 AI 发送画面或语音前均需明确同意，并可随时在「隐私与预算」中一键撤回。
  > - **可选双步确认受控执行**：高级用户可按需手动开启受控辅助，配备独立审批确认窗与人工接管即时急停保障。
  > - **原生支持 8 种界面语言**：简体中文、繁体中文、English、日本語、Deutsch、한국어、Español、Français。
  >
  > **商标与无隶属声明**
  > Dive Makeup 为独立源代码可用项目（`MITNC-1.0` / `LicenseRef-MITNC-1.0`；历史版本 `v0.2.0`–`v0.7.6` 仍适用原 Apache-2.0 协议）。对第三方 AI 接口及本地推理工具（包括 OpenAI、Google Gemini、阿里云通义千问、字节豆包、DeepSeek、Anthropic Claude、OpenRouter、Groq、SiliconFlow、Cloudflare Workers AI、Ollama、LM Studio、AMD Lemonade 等）的兼容仅通过用户自带凭据或本地服务实现。上述商标均归各自所有者所有，本应用与各服务商无隶属或背书关系。

---

## 5. IARC Age Rating & Windows 11 Verification Checklist

### IARC Questionnaire Guidance
- **App Category**: All Other App Types (Utilities & Tools / Productivity)
- **User-Generated / Online Content**: Select **Yes** only if disclosing that users may connect external third-party AI APIs that return dynamic text/audio responses; clarify there is no seller-curated mature content, no social chat/user-to-user messaging, no in-app purchases, and no precise location sharing.
- **Expected Rating**: All Ages (ESRB Everyone / PEGI 3 / Microsoft 3+).

### Mandatory Pre-Upload Windows 11 Verification Steps (Do NOT Upload Before All Pass)
1. Build unsigned candidate on Windows 11:
   ```powershell
   .\scripts\package_windows_store.ps1 -Version 1.0.0 -Architectures @("amd64", "arm64") -OutDir dist-msstore
   ```
2. Inspect each `.msix` using `microsoft-store-publisher/scripts/inspect-msix.ps1`:
   ```powershell
   .\inspect-msix.ps1 `
     -PackagePath ".\dist-msstore\DiveMakeup-Store-1.0.0-x64-unsigned.msix" `
     -ExpectedIdentityName "53660AlanM.DiveMakeup" `
     -ExpectedPublisher "CN=84AC3716-04E0-4D67-8951-0D3E51674CA0" `
     -ExpectedDisplayName "Dive Makeup" `
     -ExpectedArchitecture "x64" `
     -RequireUnsigned
   ```
3. Run elevated Windows App Certification Kit (`invoke-wack.ps1`) and **read the XML report** to verify `OVERALL_RESULT="PASS"` (not `WARNING`, not `FAIL`).
4. Capture authentic Windows 11 screenshots (100%/150% DPI, light & dark modes) covering: LiveBar + transparent overlay annotation in offline sandbox, Control Center Models / Local Engine, Third-Party AI Consent prompt, Privacy & Budget revocation card, and About screen.
5. Obtain explicit manual user authorization before uploading `.msixbundle` to Partner Center or pressing **Submit for certification**.
