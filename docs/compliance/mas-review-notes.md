# Dive Makeup — Mac App Store (MAS) App Review Notes & Physical-Mac Demo Storyboard

- **Bundle ID**: `com.webcasa.divemakeup`
- **App Category**: `public.app-category.productivity`
- **Target Version**: `1.0.0` (`CFBundleVersion` = monotonic positive integer `1`, `2`, ...)
- **Architecture**: Universal (`arm64` + `x86_64`), Single-Process Sandboxed M1 Read-Only Tutor (`CFBundleExecutable=dive`)
- **Build Tags**: `-tags=mygo_appstore,mas` (verified 0 private Apple SPI hits)
- **Entitlements (Minimal 3-Key Set)**: `com.apple.security.app-sandbox`, `com.apple.security.network.client`, `com.apple.security.device.audio-input`
- **Public URLs**: Website `https://dive.makeup` | Privacy Policy `https://dive.makeup/privacy` | Support `https://dive.makeup/support`

---

## 1. Ready-to-Paste English App Review Notes (Guideline 2.1 — Six-Point Summary)

Copy the block below directly into **App Store Connect → App Review Information → Notes**:

```text
Thank you for reviewing Dive Makeup (Mac App Store Edition).

1. CORE FUNCTIONALITY & NATIVE VALUE
Dive Makeup is a native macOS 14+ real-time visual & voice screen tutoring companion built with Metal GPU transparent click-through overlays and ScreenCaptureKit. The Mac App Store edition is strictly Read-Only: it draws non-interactive visual highlights, arrows, and step badges on your screen to guide users through software workflows and NEVER injects clicks, keystrokes, or cross-app automation.

2. ZERO-ACCOUNT, ZERO-API-KEY REVIEWER WALKTHROUGH (3 BUILT-IN OFFLINE SANDBOXES)
No sign-in account and no external API key are required to review the complete core workflow:
- Launch Dive Makeup from /Applications.
- On the Onboarding Permissions screen, you may click "Skip / Try Offline" (or grant/deny permissions — both paths work cleanly without blocking offline features).
- Open "Control Center -> Practice & Replay" (or click the LiveBar menu -> "Practice Sandboxes") and run any of the 3 built-in 100% offline practice sandboxes:
  (a) Flyer Annotation ("flyer_annotate")
  (b) Finder / Guide Walkthrough ("guide_finder")
  (c) Form Field Guidance ("mock_form")
- Submit any sample prompt in Quick Input (e.g., "Highlight the submit button") to observe real-time Metal click-through overlay annotations, step badges, and instant one-click Stop / Clear controls with zero network traffic.

3. PERMISSIONS JUSTIFICATION & GRACEFUL DEGRADATION (GUIDELINE 5.1.1(iv))
- Screen Recording (NSScreenCaptureUsageDescription): Optional. Only needed if the user enables live desktop tutoring on explicitly checked displays. Uses ScreenCaptureKit with exact own-window exclusion so Dive Makeup windows are never captured. Choosing "Don't Allow" never crashes or blocks the 3 offline sandboxes.
- Microphone (NSMicrophoneUsageDescription): Optional. Only used when the user holds Hold-to-Talk or explicitly opts into hands-free voice tutoring. Text input and offline sandboxes work fully without microphone access.
- No Accessibility, no Input Monitoring, and no Apple Events permissions are requested or used in this Mac App Store build.
- Because macOS requires reopening an app after toggling Screen Recording permission, the permission panel provides a clear "Save & Quit — Please reopen Dive Makeup" action rather than attempting unsupported sandboxed relaunch.

4. THIRD-PARTY AI DATA SHARING CONSENT & PRIVACY CONTROLS (GUIDELINE 5.1.2(i))
Dive Makeup has no Dive Makeup cloud backend and collects zero analytics or telemetry. If a user optionally configures a Bring-Your-Own-Key (BYOK) remote cloud AI provider (such as Alibaba Cloud Qwen, Google Gemini, OpenAI, ByteDance Doubao, DeepSeek, Anthropic Claude, OpenRouter, Groq, SiliconFlow, Cloudflare Workers AI, or a custom HTTPS endpoint), Dive Makeup blocks transmission until the user explicitly reviews and accepts a per-provider consent card naming the exact provider, listing transmitted data (privacy-filtered screen captures, optional audio, and text prompts), and linking https://dive.makeup/privacy. Users can revoke all third-party AI consents with one click at any time in Control Center -> Privacy & Budget. Local loopback servers (Ollama, LM Studio, oMLX, Lemonade on 127.0.0.1) remain 100% on-device.

5. MINIMAL APP SANDBOX & STORE COMPLIANCE
- Minimal entitlements only: com.apple.security.app-sandbox, com.apple.security.network.client, and com.apple.security.device.audio-input. Zero network.server, zero temporary-exception entitlements, zero unused file entitlements.
- Single sandboxed binary (Contents/MacOS/dive). No external executable downloads, no runtime code execution, and no in-app external updater (updates are delivered exclusively through the Mac App Store).
- Includes PrivacyInfo.xcprivacy aligned with App Store Connect privacy declarations and localized InfoPlist.strings for all 8 supported languages (en, zh-Hans, zh-Hant, ja, de, ko, es, fr).

6. HARDWARE / OS REQUIREMENTS & SUPPORT
- Requires macOS 14.0 (Sonoma) or later (Universal binary supporting Apple Silicon arm64 and Intel x86_64).
- Privacy Policy: https://dive.makeup/privacy
- Support: https://dive.makeup/support
```

---

## 2. Physical-Mac Pre-Submission Test Checklist (TestFlight Clean Account)

Run these steps on a **physical Mac** (preferably Apple Silicon) under a clean standard user account before clicking Submit for Review:

1. Reset TCC state cleanly:
   ```bash
   tccutil reset ScreenCapture com.webcasa.divemakeup
   tccutil reset Microphone com.webcasa.divemakeup
   ```
2. Install the signed MAS build via **TestFlight** (or verified `.pkg` in `/Applications`).
3. Verify cold launch from `/Applications` creates `config.json` & `onboarding.json` strictly inside `~/Library/Containers/com.webcasa.divemakeup/Data/...` with zero `EPERM` errors (validating `MAS-01` `SyncDarwinSandboxEnv()`).
4. **TCC Don't Allow path**: Deny Screen Recording and Microphone → confirm zero crashes, zero repeated nag dialogs, and all 3 offline sandboxes (`flyer_annotate`, `guide_finder`, `mock_form`) run smoothly.
5. **TCC Allow path**: Grant Screen Recording in System Settings → click **"Save & Quit — Please reopen Dive Makeup"** → reopen from `/Applications` → verify permission shows Granted and `ScreenCaptureKit` captures authorized display cleanly without self-pollution.
6. **Third-Party AI Consent path**: Configure a cloud provider (e.g. OpenAI / Gemini / Qwen) → click Start Live → verify consent card appears naming the provider & data types → click **Cancel** (verify zero outbound packets) → click **Agree & Continue** → open **Control Center → Privacy & Budget** → click **Revoke Third-Party AI Consents** → verify immediate stop and revoked state.
7. **Local Loopback Client path**: With local Ollama (`127.0.0.1:11434`) or oMLX (`127.0.0.1:8000`) running outside the sandbox, verify Dive Makeup connects using only `com.apple.security.network.client` (no `network.server` needed) and shows zero external `llama-server` download buttons.
8. **About & Store UI hygiene**: Verify About shows `https://dive.makeup/privacy` and `https://dive.makeup/support` (both open in default browser returning HTTP 200), shows *"Store-Managed Updates"* (zero GitHub release download links), and LiveBar `•••` menu contains zero Controlled Execution entries.

---

## 3. 2–3 Minute 1080p Physical-Mac Demo Video Storyboard

Record a continuous, unedited 1080p screen recording on a physical Mac (150–180 seconds) ready to attach if requested by App Review (Guideline 2.1):

| Timestamp | Scene | On-Screen Action | Key Compliance Point Demonstrated |
| :--- | :--- | :--- | :--- |
| `0:00 – 0:20` | Cold Launch & Dock/Menu Visibility | Launch `Dive Makeup` from `/Applications` via Finder; show Dock icon, top Menu Bar, and Onboarding welcome screen. | Clean launch in App Sandbox (`LSUIElement=false`), no missing windows. |
| `0:20 – 0:50` | Offline Sandboxes (Zero Key) | Click **Skip / Try Offline** → open **Practice & Replay** → launch `flyer_annotate` and submit a prompt in Quick Input → show animated Metal click-through annotations + step badge → click **Stop**. | Strong native macOS value (Guideline 4.2) usable with zero API key and zero permissions. |
| `0:50 – 1:25` | Permission Flows (Deny → Grant) | Open **Screen & Permissions** → demonstrate **Don't Allow** graceful degradation → grant Screen Recording in macOS System Settings → click **Save & Quit — Please reopen Dive Makeup** → reopen app and verify Granted status. | Guideline `5.1.1(iv)` non-coercive flow + clean sandboxed manual reopen UX. |
| `1:25 – 2:05` | Third-Party AI Consent & Revocation | Select a cloud provider in **Models** → trigger Start Live → show explicit Third-Party AI Consent card naming provider & data types + click **Privacy Policy** (`https://dive.makeup/privacy`) → click **Cancel** (no send) → click **Agree & Continue** → open **Privacy & Budget** and click **Revoke Third-Party AI Consents**. | Guideline `5.1.2(i)` explicit per-provider disclosure, consent, and instant revocation. |
| `2:05 – 2:35` | Local Loopback Engine & About Tab | Open **Models → Local Engine** showing Ollama / LM Studio / oMLX / Lemonade loopback client (no external binary download) → open **About** showing Store-Managed Updates, Privacy Policy, and Support links. | Guidelines `2.4.5(iv)`, `2.4.5(vii)`, `5.1.1(i)` compliance. |
