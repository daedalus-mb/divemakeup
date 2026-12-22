<div align="center">

<p>
  <a href="./README.md">English</a> · <a href="./README.zh-CN.md">简体中文</a> · <a href="./README.zh-TW.md">繁體中文</a> · <a href="./README.ja.md">日本語</a> · <a href="./README.ko.md">한국어</a> · <strong>Deutsch</strong> · <a href="./README.es.md">Español</a> · <a href="./README.fr.md">Français</a>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — Source-Available plattformübergreifende Skydive-Alternative, Echtzeit-Desktop-Tutor & kontrollierbarer AI-Computer-Use-Begleiter in 100 % Go + MyGo Native GPU" />
</p>

<p>
  <strong>Source-Available &amp; plattformübergreifende Skydive-Alternative</strong> — ein 100 % reiner Go + MyGo Native GPU Echtzeit-Desktop-Tutor und sicher kontrollierbarer AI-Computer-Use-Begleiter für macOS 14+, Windows 10/11 und Linux (Wayland &amp; X11).
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/Website-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="Website dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="Aktuelle Version" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI-Status" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/Standardmodus-M1%20Read--Only-059669?style=flat&labelColor=ECFDF5" alt="M1 Read-Only Standard" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#auf-der-suche-nach-einer-source-available-skydive-alternative">Skydive-Vergleich</a> ·
  <a href="#produkt-screenshots">Screenshots</a> ·
  <a href="#neu-in-v0712">Neu in v0.7.12</a> ·
  <a href="https://dive.makeup/de/skills">Skills-Katalog</a> ·
  <a href="#downloads--plattformunterstützung">Downloads</a> ·
  <a href="#schnellstart">Schnellstart</a> ·
  <a href="#architektur--mehrprozess-isolation">Architektur</a> ·
  <a href="#qa-fuzzing--echte-os-e2e-tests">QA &amp; Verifikation</a> ·
  <a href="#roadmap">Roadmap</a> ·
  <a href="#architekturentscheidungen--compliance">Compliance</a>
</p>

</div>

---

> [!WARNING]
> **Hinweis zu offiziellen Domains & Phishing-Schutz**
>
> **[https://dive.makeup](https://dive.makeup)** ist die **EINZIGE** offizielle Website von Dive Makeup, und **[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** ist das **EINZIGE** offizielle Repository und Release-Portal.
>
> Ähnliche Domains wie `divemakeup.cn`, `divemakeup.com` oder andere Nachahmer-Domains gehören **NICHT** zu diesem Projekt und können Schadcode, manipulierte Installer oder Betrug enthalten. Laden Sie Releases ausschließlich über [GitHub Releases](https://github.com/web-casa/divemakeup/releases) oder [https://dive.makeup](https://dive.makeup) herunter und prüfen Sie `SHA256SUMS.txt`.

## Auf der Suche nach einer Source-Available Skydive-Alternative?

Wenn Sie den Live-Bildschirm-Annotations- und Sprach-Workflow von **OpenAI Skydive** schätzen, aber **Windows 10/11- &amp; Linux-Unterstützung**, **macOS 14+-Kompatibilität**, **Quellcode-Prüfbarkeit** oder **BYOK (eigene API-Keys) &amp; lokale 0-€-Modelle** benötigen, wurde **Dive Makeup** sauber von Grund auf genau dafür entwickelt:

| Kriterium | OpenAI Skydive (Proprietär) | Dive Makeup v0.7.12 (Source-Available-Alternative) |
| :--- | :--- | :--- |
| **Betriebssysteme** | Zum Start nur macOS 26+ | **macOS 14+ (`arm64`/`amd64`)**, **Windows 10/11 (`amd64`/`arm64`)**, **Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **Lizenz &amp; Laufzeit** | Geschlossener Client in ChatGPT | **100 % Clean-Room MITNC-1.0** (`LicenseRef-MITNC-1.0`, Source-Available), reines Go + MyGo `v1.0.0-beta.14` Native GPU (~30 MB RAM, kein Electron/WebView) |
| **Modelle &amp; Kosten** | Gebunden an ChatGPT Pro / Business Premium | **Master-Detail-Modellstudio + 5-Backend lokale Engine** — Echtzeit (Qwen Omni, Gemini Live, OpenAI `gpt-realtime-2.1`, Doubao, Custom), L1-Entscheidung, L2-Grounding (AX/UIA + SoM + VLM), L3-Planer, Integriert / Ollama / LM Studio / Lemonade / oMLX |
| **Desktop-Skills** | Proprietäre Workflows | **13 offizielle signierte visuelle Skills** ([`dive.makeup/de/skills`](https://dive.makeup/de/skills)) — MITNC-1.0 (ehemals Apache-2.0 in `v0.6.0`–`v0.7.6`), schreibgeschützt (`guide_only` / `L0`), skriptfrei, Offline-Ed25519-Signatur, `agentskills.io` `SKILL.md`-kompatibel &amp; **Record a Skill** |
| **Standardrechte** | Hochprivilegierte Desktop-Steuerung | **Standardmäßig M1 Read-Only** (keine OS-Schreibpakete gelinkt; M1.5-Zustimmung; Cloud-KI-Datenfreigabe-Gate; **S01–S32** Sicherheitsmatrix) |
| **Agenten-Ökosystem** | Geschlossene Laufzeit | **MCP 2.0 (`stdio` + Loopback HTTP/SSE)** mit Observe-First-Schutz, `<15ms` Sofort-Stopp, LIFO `ActionJournal`-Undo &amp; SQLite WAL VFS |

---

## Produkt-Screenshots

Alle folgenden Screenshots stammen direkt von Dive Makeup `v0.7.12` nativ auf macOS (2× Retina CoreText) und Windows 11 24H2 (Direct3D 11).

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/macos-real-desktop.png" width="100%" alt="Dive Makeup LiveBar auf echtem macOS Desktop" />
      <br /><sub><strong>Echtes macOS (2× Retina)</strong> — Native Menüleiste + klicksichere LiveBar &amp; Kontrollzentrum</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/windows-real-desktop.png" width="100%" alt="Dive Makeup LiveBar und Onboarding auf echtem Windows 11 24H2 Desktop" />
      <br /><sub><strong>Echtes Windows 11 24H2 (D3D11)</strong> — Echt transparente Floating Island + Minimal-Berechtigungs-Onboarding</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/onboarding-models.png" width="100%" alt="Dive Makeup symmetrisches 2+2 Modell-Setup" />
      <br /><sub><strong>Symmetrisches 2+2 Modell-Setup (NEU)</strong> — Multi-Modell-KI-Plattformen, schreibgeschützte CLI-Brücken, 5-Backend lokale LLMs &amp; API-Keys</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/skills-practice.png" width="100%" alt="Dive Makeup Desktop-Skills und Praxis in 8 Sprachen" />
      <br /><sub><strong>Desktop-Skills &amp; Praxis (NEU)</strong> — 13 offizielle signierte visuelle Skills in 8 UI-Sprachen + Record a Skill</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-cli-bridge.png" width="100%" alt="Dive Makeup CLI-Abo-BrückenPanel" />
      <br /><sub><strong>CLI-Abo-Brücken (NEU)</strong> — Geprüfte schreibgeschützte Codex-, OpenCode-, Claude-Code-, Pi- &amp; Tier-2-CLIs (Direct-Builds)</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-models.png" width="100%" alt="Dive Makeup Kontrollzentrum Hauptmodell und Profile" />
      <br /><sub><strong>Master-Detail-Modellstudio (Pflicht-Hauptmodell)</strong> — Qwen3.8 Omni, Gemini 4 Live, OpenAI Realtime, Doubao-Seed-Realtime-1.0 &amp; Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-decision.png" width="100%" alt="Rollen-Routing für L1, L2 und L3" />
      <br /><sub><strong>Rollen-Routing (L1 / L2 / L3)</strong> — Unabhängige Zuordnung für Entscheidung, visuelles Grounding, Planer &amp; Sprache</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-local-engine.png" width="100%" alt="Dive Makeup 5-Backend lokale Engine (Integriert, Ollama, LM Studio, Lemonade, oMLX)" />
      <br /><sub><strong>5-Backend lokale Engine</strong> — Verwalteter <code>llama-server</code> (Thin &amp; Bundled) + Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-grounding.png" width="100%" alt="10-Plattform API-Schlüsseltresor im OS-Schlüsselbund" />
      <br /><sub><strong>10-Plattform OS-Keychain-Tresor</strong> — Einheitliche OS-Schlüsselbund-Speicherung mit Verbindungstests pro Anbieter</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-permissions.png" width="100%" alt="Bildschirm- und Berechtigungskarten" />
      <br /><sub><strong>Bildschirm &amp; Berechtigungen</strong> — Explizite Freigabe pro Display über visuelle Karten</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/isolated-approval.png" width="100%" alt="M1.5 460×280 Isoliertes Freigabefenster" />
      <br /><sub><strong>460×280 Freigabefenster (Safe Corner)</strong> — Per <code>MsgApprovalWindowBounds</code> synchronisiert + 350ms scharfgeschalteter Klick</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/replay-timeline.png" width="100%" alt="Native GPU Replay-Zeitleiste" />
      <br /><sub><strong>Native GPU Replay-Zeitleiste</strong> — Bereinigte Schritt-für-Schritt-Wiedergabe mit Overlay-Projektion</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>Weitere 2× Retina-Ansichten (Onboarding, Offline-Sandboxes, Datenschutz &amp; Allgemein)</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/onboarding-welcome.png" width="100%" alt="Dive Makeup Onboarding-Assistent" />
      <br /><sub><strong>Reibungsloses Onboarding</strong> — M1 Read-Only-Einführung &amp; sofortiger Offline-Übungssandbox-Start</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/onboarding-practice.png" width="100%" alt="Dive Makeup Offline-Sandboxes" />
      <br /><sub><strong>3 integrierte Offline-Sandboxes</strong> — Sofort ohne API-Schlüssel live üben und verifizieren</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-privacy.png" width="100%" alt="Datenschutz- und Budget-Leitplanken" />
      <br /><sub><strong>Datenschutz &amp; Budget</strong> — Auto-Pause bei Passwort-Managern, Private Mode &amp; Tageslimits</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/de/control-center-general.png" width="100%" alt="Dive Makeup Allgemeine Einstellungen (8 Sprachen, Design, LiveBar-Position &amp; Kürzel)" />
      <br /><sub><strong>Allgemein</strong> — 8 UI-Sprachen, Hell/Dunkel/System-Design, LiveBar-Position &amp; globale Kürzel</sub>
    </td>
  </tr>
</table>

</details>

---

## Neu in v0.7.12

`v0.7.12` liefert **3-stufiges browsergezieltes `open_url`-Routing**, **strenge `One window only`-URL-Sperre**, **lokalisierungsunabhängige macOS-Fenstererkennung per `proc_pidpath`**, **adaptiven HTTP-`413`-Screenshot-Retry** und **native `node24` CI/Release-Pipelines**, aufbauend auf `v0.7.11`:

| Säule | Funktionen in v0.7.12 |
| :--- | :--- |
| **3-stufiges browsergezieltes `open_url`-Routing** | Explizites `domain.Action.App` (nur für `ActionOpenURL`) in Planner (HTTP + CLI Bridge), MCP `divemakeup_propose_action` und 0-Token-Mikrobefehlen; gesperrt geprüfte Vordergrundbrowser-Vererbung (`1 A`) mit `LastOpenedBrowser`-Speicher (`CheckpointState`) und vollständig verankerten `^...$`-Verbundbefehlen ohne Abschneiden mehrstufiger Aufgaben. |
| **`One window only`-Sperre &amp; vertrauenswürdiger Start** | Blockiert `ActionOpenURL` unter `windowLock` (`ErrWindowLockActionOutsideScope`); `ValidateOpenURLTarget` weist rohe `"` und `\` ab (`%22` bleibt erhalten); macOS nutzt `/usr/bin/open -b &lt;BundleID&gt;`, Windows nur `HKLM`/Systempfade (ohne `HKCU`/`LookPath`/Reparse-Points), Linux startet asynchron aus vertrauenswürdigen Systempräfixen (`EvalSymlinks`). |
| **Lokalisierungsunabhängige Fenstererkennung** | macOS löst `CFBundleIdentifier` schreibgeschützt via `proc_pidpath` + `Info.plist` (Cache pro `(pid, startNano)`, ohne `NSRunLoop` und ohne private SPIs) auf — stabil auf deutschen, chinesischen und japanischen Systemen. Linux X11 cacht `/proc/&lt;pid&gt;/exe`-Basisnamen gegen `WM_CLASS`-Spoofing. |
| **Adaptiver HTTP-`413`-Screenshot-Retry** | Einmaliger begrenzter reiner Go-JPEG-Kompressions-/Skalierungs-Retry in `OpenAICompatPlanner`, `AnthropicCompatPlanner` und `OpenAIResponsesPlanner` mit automatischer Koordinaten-Rückprojektion bei Skalierung. |
| **Native `node24`-Workflows &amp; Gate 0** | Alle 4 GitHub-Actions-Workflows auf native `node24`-Hauptversionen aktualisiert (`checkout@v7`, `setup-go@v7`, `upload-artifact@v7`, `download-artifact@v8`); `release.yml` liest `docs/releases/${TAG}.md` unverändert (`..`-Ablehnung, keine Shell-Interpolation); Gate 0 in `scripts/check_gates.sh` erzwingt dies mit Selbsttest. |

<details>
<summary><strong>Rückblick v0.7.11 (Spracheingabe &amp; Echtzeit-Wiederverbindung + Issue #18 Browser-/macOS-Zuverlässigkeit)</strong></summary>

`v0.7.11` überarbeitet die **Spracheingabe &amp; transparente Echtzeit-Wiederverbindung** und stärkt die **Browser- &amp; macOS-Zuverlässigkeit (Issue `#18`)**, aufbauend auf `v0.7.10`:

| Säule | Funktionen in v0.7.11 |
| :--- | :--- |
| **Hybrides Tap-to-Talk &amp; Hold-to-Talk** | Kurzer Klick (`&lt;300ms`) verriegelt durchgehendes Zuhören auf der `LiveBar` (übersteht Fokuswechsel für Point-and-Speak; 45s `MaxTogglePTTDurationSec`-Watchdog + Stille-VAD); Gedrückthalten (`&gt;=300ms`) behält Release-to-Send bei. Blaues `[🎤]` bleibt im Leerlauf der gesteuerten Ausführung dauerhaft verfügbar. |
| **3-Stufen-Sprachfeedback &amp; stille Wiederverbindung** | **Sprache vorbereiten → Live-Wellenform → Transkription** beseitigt abgeschnittene Wortanfänge und Wartezeiten. Stille Freigabe inaktiver WebSockets mit automatischer Wiederverbindung bei Bedarf (Qwen Omni, OpenAI Realtime, Gemini Live, Doubao), automatischer Entwurfssync beim Wiederholen, Bailian/Qwen-Schlüssel-Fallback und strikte Trennung von `IssueCaptureTransientBusy` und `IssueNetworkDisconnected`. |
| **Planner-Alias-Normalisierung &amp; atomare Mikro-Batches (`#18`)** | Gemeinsamer HTTP- + CLI-Bridge-Alias-Fallback (`url`/`href`/`app`/`app_name`/`target`/`value` → `text` mit strenger `ValidateOpenURLTarget`/`ValidateOpenAppTarget`-Prüfung), atomare Vorabprüfung vor `SafetyBroker` und bis zu 2 Zero-Screenshot-Reparaturversuche. |
| **Nicht-blockierendes `ErrObservationChanged`-Retry (`#18`)** | `Observer` gibt `capMu` frei und wiederholt transiente Änderungen mit `60ms → 110ms → 160ms` Backoff; Datenschutzsperren (`ErrCaptureBlockedSensitive`) brechen sofort fail-closed ab; `coldRetryUsed`-Reihenfolge korrigiert. |
| **macOS Stage Manager &amp; Lockdown Mode (`#18`)** | Filtert `WindowManager`/`Dock`-Ebenen mit minimal-privilegiertem `"desktop"`-Startrouting (nur nicht-Zeiger-Aktionen `ActionOpenApp`/`ActionOpenURL`/Start-Hotkeys) und 2-Sample-`Bounds`-Stabilitätsprüfung; ergänzt `AXFrontmost`-Fallback und schreibgeschützte `LDMGlobalEnabled`-Diagnose in der 5-Zeilen-Selbstdiagnose. |
| **`220ms` Klick-Nachprüfung &amp; Schutzschalter (`#18`)** | Normale Klicks (nicht L3) prüfen nach `220ms` erneut, setzen einmalig sanft fort (`OutcomeSubmittedUnverifiedContinued`) mit Anti-Repeat-Hinweis und pausieren bei erneutem Stillstand (`RunPausedUnchangedScreen`). |

</details>

<details>
<summary><strong>Rückblick v0.7.10 (Vollduplex-Sprachschutz, 9-Linien-Scroll, Fenstersperre, MCP Observe-First &amp; SenseVoice-Small)</strong></summary>

## Neu in v0.7.10

`v0.7.10` liefert den **4-teiligen Vollduplex-Sprachschutz**, **9-Linien-Scroll-Richtungsverifikation &amp; 120ms-Settle**, **`One window only`-Fokussperre &amp; 5-Zeilen-Selbstdiagnose `Check my computer`**, **Chunked-Typing-Nachgiebigkeit bei physischen Tasten &amp; Windows-`GetWindowBand`-UAC-Nachgiebigkeit**, **MCP Observe-First (`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`) mit Cooldown-Fallback, Sitzungskosten-HUD &amp; OpenAI `Priority`-Stufe** sowie **`SenseVoice-Small int8` (~166 MB) Offline-Spracherkennung**, aufbauend auf `v0.7.9`:

| Säule | Funktionen in v0.7.10 |
| :--- | :--- |
| **4-teiliger Vollduplex-Sprachschutz** | Gating spekulativer Audio-/Transkript-Daten während laufender Aktionen (`MaxSpeculativeAudioFrames=125` / `MaxSpeculativeTranscriptChunks=512`), Backchannel-Ducking (`AudioDuckGain=0.15`), ehrliche Fehlerhinweise und Onset-Guard für zuverlässiges freihändiges Unterbrechen. |
| **9-Linien-Scroll-Verifikation &amp; 120ms-Settle** | Parallele Pixelkorrelation über 9 Scanlines (`verified` / `reversed` / `no_directional_shift` / `inconclusive_low_contrast`) samt 120ms-Nachruhephase erkennt wirkungslose oder invertierte Scrolls sofort. |
| **`One window only`-Sperre &amp; 5-Zeilen-Selbstdiagnose** | `RoleLauncher`-exklusives `ipc.MsgSetWindowLock` bindet die Ausführung strikt an das Zielfenster (blockiert `open_app`, Fensterwechsel &amp; `Alt+Tab`/`Cmd+Tab` sogar in `full_auto`; liefert nur bereinigtes `locked_app_label`) plus 5-Zeilen-Selbstdiagnose `Check my computer`. |
| **Chunked-Typing- &amp; `GetWindowBand`-UAC-Nachgiebigkeit** | Stückweise Texteingabe mit Live-Verfolgung physischer Unterbrechungen (`DispatchedRunes`, `ProgressUnconfirmed`, semantischer Anti-Replay-Schutz) sowie Windows-`GetWindowBand`-Erkennung und sichere Übergabe bei UAC-/Admin-Fenstern. |
| **MCP Observe-First, Cooldown, Kosten-HUD &amp; OpenAI `Priority`** | Neues 9. MCP-Werkzeug `divemakeup_observe` mit einmaligem 30s-`obs-...`-Token (auch in `full_auto` datenschutzbereinigt) + Inline-`observe: true`, `--print-mcp-config --mcp-host antigravity|agy|claude|cursor|codex|opencode|all`, Cooldown-Fallback bei temporären Fehlern (HTTP 429/502/503/504/529 &amp; Timeouts), Nanodollar-Kosten-HUD und OpenAI `Priority`. |
| **`SenseVoice-Small int8` (~166 MB) Offline-Sprache** | SHA-256-verifiziertes `sherpa-onnx` (`v2.0.4`, `Apache-2.0`) für lokale mehrsprachige STT ohne Netzwerkport (nur Direct-Builds; in MAS/MSStore deaktiviert). |

</details>

<details>
<summary><strong>Rückblick v0.7.9 (4-Modi-Sicherheit, 60fps-KI-Cursor, OpenCode Go &amp; #16/#17/#18)</strong></summary>

`v0.7.9` bringt **4-Modi-Betriebssicherheit (`Full Auto` für VMs + reibungsloses `AI Auto` + Inline-Umschalter in Floating Bar &amp; Freigabedialog)**, den **Opensky / Freefall 60fps Mausverfolgungs-KI-Cursor**, **Windows 11 MSIX- &amp; Multi-Instanz-`--mcp-stdio`-Pool-Härtung (`#16`)**, ein **erstklassiges OpenCode Go Multi-Modell-Preset samt Reasoning-Modell-Kompatibilität (`#17`)** sowie **macOS-Härtung für Fokus-Wiederherstellung nach Freigabe, Patch-Toleranz &amp; Trackpad-Klicks (`#18`)**, aufbauend auf der 10x Skydive-Engine, der einheitlichen Ein-Leisten-UX, FluidCursor, Echtzeit-Sprachsteuerung und **`MIT + NO CLAUDE License (MITNC-1.0)`** aus `v0.7.8`:

| Säule | Funktionen in v0.7.9 |
| :--- | :--- |
| **4-Modi-Betriebssicherheit &amp; Inline-Umschalter** | Neue Stufe **`Full Auto` (`full_auto`)** für VMs &amp; Sandboxes: 100 % ohne Freigabe-Popups bei Terminal, Installationen, Löschen, App-Wechseln &amp; unmaskierten VM-Passwort-/Admin-Abfragen (geschützt durch Anti-Tastatur-Bestätigung per physischem Zeiger; `&lt;15ms` `Esc` / `[■ Stopp]` / Sprach-`"Stopp"` &amp; OS-Sperrbildschirm Fail-Closed bleiben aktiv). Reibungsloses **`AI Auto` (`relaxed_safe`)**: alltägliche App-Starts (`open_app "Safari"`, `Notes`, `VS Code`), Fensterwechsel (`Cmd+Tab` / `FocusWindow`), Tab-Schließen (`Cmd+W`) &amp; Multi-App-Klicks laufen auch in Web-markierten Sitzungen popupfrei (Abfrage nur bei echten Shells/Terminals, Zahlungen, destruktivem Löschen, Passwortmanagern oder vollständigem Beenden von Apps). Sofortiger 1-Klick-4-Modi-Schalter (`Full Auto | AI Auto | Ask First | Read-Only`) direkt auf dem **ersten Bildschirm der Floating-Bar-Einstellungen** UND im **isolierten `dive-approval`-Dialog** (reaktiv in 8 Sprachen). |
| **60fps Mausverfolgungs-KI-Cursor** | Out-of-the-box 60fps Mausverfolgungs-KI-Cursor auf macOS, Windows &amp; Linux während Denken/Ausführung: leuchtender Pfeil + 2D-FluidCursor-Kometenspur + Live-Phasen-Pille (`Thinking...` / `Click` / `Typing` / `✓`) folgt dem Cursor und gleitet sanft zu Zielsteuerungen (auch bei Zero-Cursor-`AXPress`-Klicks auf macOS) mit `28ms`-Schnell-Polling und `0%` Leerlauf-Last im ausgeblendeten Zustand. |
| **Windows 11 MSIX &amp; `--mcp-stdio`-Pool-Härtung (`#16`)** | Handle-freie Win32-`FindFirstFile`-Reparse-Tag-Prüfung für `AF_UNIX`-Sockets im MSIX-`Wcifs`-virtualisierten `%LOCALAPPDATA%\Temp`, automatische sitzungsweise isolierte SQLite/`InputLedger`-Verzeichnisse (plus `--data-dir` / `DIVE_DATA_DIR`) für konfliktfreie parallele MCP-Pools neben der Dive Makeup GUI sowie 1000Hz-Warteschlangen-Resilienz für Windows-Maus-Hooks. |
| **OpenCode Go Preset &amp; Reasoning-Modell-Kompatibilität (`#17`)** | Natives **OpenCode Go** (`opencode.ai/inference/go/v1`) Multi-Modell-Preset (`deepseek-v4.1-flash`, `glm-5.4`, `kimi-k3.1-pro`, `minimax-m4`, `qwen3.8-flash` sowie eigene Modell-IDs); automatische anonyme `x-opencode-session`-Routing-Header pro Sitzung über Classic Planner, Realtime/Custom Tutor, L1 Decision, L2 Visual Grounding, TurnJudge und Verbindungsprobes; modellbewusste Reasoning-Unterdrückung (`thinking: {"type": "disabled"}` mit automatischem Fallback auf `reasoning_effort: "low"`, Entfernen von `&lt;think&gt;`-Blöcken, 2048-Token-Budget &amp; 45s-Timeout); sowie automatischer Text + Top-40-AX-Fallback für reine Textmodelle. |
| **macOS Fokus-Wiederherstellung, Patch-Toleranz &amp; Trackpad-Härtung (`#18`)** | Sofortiges Schließen von `dive-approval` vor der Fokus-Wiederherstellungs-RPC, robuste `TargetRevision`-Behandlung bei Fokus-Bounce nach Freigabe unter Wahrung strikter Fensterinstanz- &amp; Bounds-Prüfungen, `240x108`-RGB-Pixel-Patch-Verifikation ohne 1-LSB-SHA-256-Titelleisten-Fehlalarm (inkl. 90ms-Repaint-Settle) sowie Trackpad-Mikro-Drag-Ausschluss ausschließlich im Freigabedialog. |

</details>

<details>
<summary><strong>Rückblick v0.7.8 (10x Skydive-Ausführungsengine, FluidCursor 2D-Komet &amp; Echtzeit-Sprachsteuerung)</strong></summary>

`v0.7.8` *(führt `v0.7.7` direkt in `v0.7.8` zusammen)* liefert eine **10x schnellere Out-of-the-Box-Skydive-Ausführungsengine**, **FluidCursor 2D-Kometenbewegung mit 0ms visuellem Feedback**, **Echtzeit-Sprachsteuerung mit `<30ms` Sprach-Stopp &amp; Rückfrage-Fortsetzung** sowie **tiefgreifende macOS-/Windows-/Linux-Härtung** unter **`MIT + NO CLAUDE License (MITNC-1.0)`**:

| Säule | Funktionen in v0.7.8 |
| :--- | :--- |
| **10x Skydive-Ausführungsengine** | Broker-geprüftes `open_url` / `open_app` (`<100ms` Direkt-Navigation), Ein-Turn-Mikro-Batches (`actions[1..4]`), Live-Top-40-AX-Index mit exakter `element_id`-Adressierung, Multi-Signal-`PostVerifier`, No-Change-Schleifenschutz, Post-Scroll-Settle und Single-Key-Vision-Defaults (`Planner.SendImage = true` für Bailian, Gemini, OpenAI, OpenRouter, SiliconFlow, GLM) inkl. OpenRouter-Upstream-Hinweis. |
| **FluidCursor 2D-Komet &amp; 0ms-Feedback** | Sofortiger rotierender 270°-Eisblau-Denkring (`0ms`) nach Sprache/Enter, geschwindigkeitsabhängige 2D-Kometenspur (`240–1050 px/s`), 5 semantische Cursorformen (`Thinking`, `Arrow`, `PressPulse`, `IBeam`, `ScrollChevron`), ruhiger Übernahme-Toast oben mittig (kein Idle-Spam) und experimenteller Windows Direct System FluidCursor. |
| **Echtzeit-Sprachsteuerung &amp; Sprach-Stopp** | `0ms`-Sprachausführung für Qwen Omni &amp; OpenAI Realtime (`input_audio_transcription` + `item_id`-Isolation), `<30ms` lokaler 8-Sprachen-Sprach-Stopp (`"停" / "stop"`), Ein-Turn-Rückfrage &amp; Fortsetzung, Ein-Klick-Whisper-Fallback und Live-Timer in der Menüleiste. |
| **Ein-Leisten-UX, Maus-Koexistenz &amp; `&lt;250ms` Mikro-Befehle** | Einheitliche Floating-Leiste (`Aufruf = Hören + Tippen`, Tippen stoppt Mikro automatisch) mit adaptivem lokalem Speak-and-Go-VAD (`~340ms` Kurzbefehle / `~920ms` Sätze), sofortiger Fokusrückgabe mit festem `Stopp`-Slot und automatischem Wiederöffnen samt Prompt bei Fehlern; Standardmodus `coexist` (ignoriert versehentliches Maus-Anstoßen, während `Esc`, Tastatur, Klicks, Drag, Scrollrad &amp; Sprach-`"Stopp"` in `&lt;15ms` übernehmen; `strict` im Kontrollzentrum); macOS Zero-Cursor-`AXPress`-Direktklick &amp; schonendes Zwischenablage-Schnelleinfügen (`NSPasteboard` / Win32 erhält Rich-Formate &amp; stellt Klartext wieder her); `&lt;250ms` 0-Token-Mikrobefehle (Scrollen, 15s-Kontext `"etwas weiter / zurück"`, URL/App direkt öffnen, sichere Browser-Hotkeys), `"Nummern zeigen"` (`1..24` asynchrone Badges über Desktop &amp; Safari `AXWebArea` für `"klick 2"`) und flüssiger `AI Auto`-Browserbetrieb (harte L3-Freigaben für Zahlungen, Löschen, Passwörter &amp; App-/Terminal-Eskalation bleiben aktiv). |
| **Plattform-Härtung &amp; MITNC-1.0** | macOS ScreenCaptureKit-App-Selbstausschluss (`excludingApplications`), macOS Nicht-US-Tastaturlayouts (`UCKeyTranslate`: AZERTY/QWERTZ/Dvorak) &amp; granulare Berechtigungsursachen, Windows Dual-Monitor-Fokuswartezeit, Linux reines Go Wayland (`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop`-Portal + X11 `XTEST`) &amp; `evdev`-Übernahmeschutz sowie Migration auf **`MITNC-1.0`**. |

</details>

<details>
<summary><strong>Rückblick v0.7.6 (Standard-KI-Automatik, Ein-Klick-Umschalter &amp; Härtung)</strong></summary>

`v0.7.6` setzt den **KI-Automatikmodus als Standard in Direkt-Builds**, bietet **überall Ein-Klick-Modusumschalter**, aktiviert **automatische Screenshots im Ausführungsmodus**, ergänzt **Ein-Klick-Hinweise für macOS Bedienhilfen &amp; Eingabeüberwachung** und **härtet Ausführung &amp; Richtlinien**:

| Säule | Funktionen in v0.7.6 |
| :--- | :--- |
| **Standard-KI-Automatik (Direkt-Builds)** | Startet direkt in `controlled_exec` + `ApprovalTierRelaxedSafe` bei nicht umgehbaren `SafetyBroker`-Untergrenzen (Passwörter, Zahlungen, Löschen/Senden, Fenster schließen, Terminal-Enter, Mausübernahme, `Esc`-Notstopp); Mac-App-Store-Builds bleiben strikt schreibgeschützt. |
| **Ein-Klick-Modusumschalter überall** | Kompaktes Modus-Badge in LiveBar &amp; QuickInput, 3-Segment-Schalter in QuickSettings (`KI Auto` / `Freigabe` / `Nur lesen`) und Karte `Execution Mode &amp; Safety` im Kontrollzentrum (persistent ohne stilles Absenken von `strict`/`standard`). |
| **Automatische Screenshots bei Ausführung** | `vendor_fallback` und `config.provider.custom` senden Screenshots automatisch bei lokalem Loopback oder erteilter `&lt;provider&gt;:screen`-Einwilligung (kein redundanter `Planner.SendImage`-Schalter; `ax_only` wird strikt beachtet). |
| **Ein-Klick-macOS-Berechtigungen** | Aktionsbanner in LiveBar, QuickInput, QuickSettings und Kontrollzentrum öffnen die macOS-Systemeinstellungen (`Privacy_Accessibility` / `Privacy_ListenEvent`) über Allowlist-IPC (`dive-launcher`) mit sofortigem Neuversuch. |
| **Sicherheit &amp; Härtung** | Atomare `policyRevision`-Übergabe vor `executor.Execute`, Fail-Closed-Wiederherstellung bei beschädigter Konfiguration, `--mcp-stdio` respektiert gespeichertes `approval_tier`, `reconcileBrokerTier` bei Hot-Switch-Fehlern und gemeinsames `ClassifyRemoteAIProviderID` als Single Source of Truth. |

</details>

<details>
<summary><strong>Rückblick v0.7.4 (Logo-abgestimmter KI-Aktionszeiger &amp; 270°-Führungsring)</strong></summary>

`v0.7.4` bringt den **Logo-abgestimmten KI-Aktionszeiger &amp; 270°-Führungsring** für M1-Tutor-/Skills-Geisterzeiger sowie Echtzeit-Feedback der gesteuerten M1.5-Ausführung – ohne Klartext-Eingaben und mit 4-stufiger Bewegungssteuerung in 8 Sprachen:

| Säule | Funktionen in v0.7.4 |
| :--- | :--- |
| **Logo-KI-Zeiger &amp; 270°-Ring** | Einheitlicher Vektorzeiger und 270°-Führungsring aus der Dive-Makeup-Markengeometrie für M1-Geisterzeiger und M1.5-Ausführungsfeedback. |
| **Null-Klartext-Eingabe &amp; 8 Sprachen** | Texteingaben zeigen ausschließlich `Eingabe` (niemals Klartext/Geheimnisse). Status-Badges (`Ausstehend`, `Abgelehnt`, `Übernommen`) und sichere Hotkey-Chips in allen 8 Sprachen. |
| **4-stufige Bewegungsintensität** | `System` / `Voll` / `Dezent` / `Aus` im Kontrollzentrum &amp; Quick Settings, inklusive Epoch-Prüfung, TTL-Ausblendung und `0ms`-Sofortlöschung bei Stopp. |

</details>

<details>
<summary><strong>Rückblick v0.7.3 (Native Linux-M1-Aufnahme &amp; Reasoning-Fixes)</strong></summary>

`v0.7.3` liefert **native schreibgeschützte Linux-M1-Bildschirmaufnahme (Issue #14, `purego`, `CGO_ENABLED=0`)**, **plattformübergreifenden Auto-Start per Mikrofon im Leerlauf** sowie **Proxy-, Sicherheits- &amp; Reasoning-Modell-Fixes** (Linux M1.5 gesteuerte Ausführung ist Preview / geplant; macOS &amp; Windows bieten volles M1.5):

| Säule | Funktionen in v0.7.3 |
| :--- | :--- |
| **Linux M1 Native Aufnahme (Issue #14)** | Wayland (`org.freedesktop.portal.ScreenCast` + PipeWire + `restore_token` + D-Bus-Sperrprüfung) &amp; X11 (`libX11` + `libXrandr` + Maskierung eigener/sensibler Fenster), 100 % `CGO_ENABLED=0`. Pakete behalten `-preview`. |
| **Mikrofon-Autostart &amp; Proxy/Update** | Mikrofon im Leerlauf startet sauber ohne falsches `"Sensitive Settings Changed"`; `http.ProxyFromEnvironment` für OpenAI/Custom/Doubao; GitHub-403/429-Fallback per unauthentifiziertem HTML-Redirect. |
| **Sicherheit &amp; Reasoning-Modelle** | Hangul-Filler-Escaping/-Ablehnung (`U+115F`/`U+1160`/`U+3164`/`U+FFA0`); höhere `max_tokens` für `TurnJudge` (`512`/`128`) &amp; VLM (`512`); UTF-8-BOM-Toleranz; Gemini Live `mediaResolution`; `cloudflare/circl v1.6.3`. |

---

## Neu in v0.7.2

`v0.7.2` liefert **echt transparentes Floating-Island- &amp; MiniOrb-Compositing unter Windows 11 (kein DWM-Acrylic-Block / Ghosting)**, **Pre-Probe-Aktivierung von `WDA_EXCLUDEFROMCAPTURE`** sowie **AB-BA-Deadlock-Beseitigung**, aufbauend auf `v0.7.1` mit **symmetrischem 2+2 Modell-Setup**, **10-Plattform OS-Keychain-Tresor**, **8-Sprachen-Desktop-Skills** und **Broker-synchronisiertem `460×280` Safe-Corner-Freigabefenster**:

| Säule | Funktionen in v0.7.1 – v0.7.2 |
| :--- | :--- |
| **260×44 Floating Island + 44×44 MiniOrb** | Flüssiges freies Ziehen und **echt transparentes Compositing unter Windows 11** (ohne DWM-Acrylic-Platte oder Ghosting) sowie **macOS 26 Tahoe**, ergänzt um das einklappbare `44×44` MiniOrb und `368px` Schnelleinstellungen (`IslandSheet`). |
| **Symmetrisches 2+2 Modell-Setup** | Erweitertes 4-stufiges Onboarding für **Multi-Modell-KI-Plattformen / schreibgeschützte CLI-Abo-Brücken (Direct-Builds) / 5-Backend lokale LLMs / Standard-API-Keys** inkl. rollenspezifischer Modell-Chips und benutzerdefinierter Modell-IDs. |
| **10-Plattform OS-Keychain-Tresor** | Einheitlicher OS-Schlüsselbund für 10 Plattformen (inkl. **BigModel**, **ModelScope**, **Vercel AI Gateway**, **AMD Lemonade**, **Apple oMLX**) sowie persistente benutzerdefinierte **Ollama-/LM-Studio-Loopback-Ports**. |
| **13 offizielle Desktop-Skills (8 UI-Sprachen)** | Alle 13 offiziellen signierten visuellen Skills erscheinen in **8 UI-Sprachen** bei unveränderten **kanonischen englischen `SKILL.md`-Definitionen** und strikter **Herkunftsisolation**. |
| **Sicherheit &amp; Stabilität** | Broker-synchronisiertes **`460×280` Safe-Corner-Freigabefenster** (`MsgApprovalWindowBounds`), **Pre-Probe-Aktivierung von Windows `WDA_EXCLUDEFROMCAPTURE`**, **AB-BA-Deadlock-Beseitigung**, **8-Sprachen-UAC &amp; systemverankertes Polkit-Datenschutzminimum**, Regex-freies Vollstring-**`RedactUserHomePath`** und Standard-**`Apache-2.0` `LICENSE`**. |

</details>

<details>
<summary><strong>v0.7.0 Grundlagen-Highlights (Floating Island, 10-Plattform-Registry &amp; Issues #11 / #12)</strong></summary>

`v0.7.0` gestaltet den täglichen Desktop-Begleiter grundlegend neu mit der **Floating Island (`260×44` LiveBar + `368px` IslandSheet + 8-zeilige Schnelleinstellungen)**, dem **4-stufigen Onboarding mit 1+3 KI-Setup**, einer **10-Plattform-Schlüsselregistry &amp; schreibgeschützten CLI-Abo-Brücken**, einem **Echtzeit-Audio-RMS-Maskottchen &amp; moderner Overlay-Motion** sowie **voller 8-Sprachen-Lokalisierung und macOS-Display-Zuverlässigkeit (Issues #11 &amp; #12)**:

| Säule | Funktionen in v0.7.0 |
| :--- | :--- |
| **Floating Island &amp; 8-zeilige Schnelleinstellungen** | Immer erreichbare **`260×44` nicht-fokussierende LiveBar** (klappt zu einem `44×44` Mini-Orb zusammen, rastet sanft an Bildschirmrändern ein und blendet sich bei erweitertem `IslandSheet` ohne Doppelbalken aus) plus fokussierbares **`368px` Milchglas-`IslandSheet`** mit dynamischer Antworthöhe, **8 sofort wirksamen Einstellungszeilen** (`Your AI`, `Desktop Skills`, `Voice & Sound`, `Safety`, `Access`, `Shortcut`, `Show in / Open at login`, `More` mit Live-`Custom Instructions` &amp; `What you can say`), **13 latenzfreien (`0ms`) M1-sicheren Lokalbefehlen** (EN/ZH) und dedupliziertem nativen Tray-/Menüleistenmenü. |
| **4-stufiges Onboarding &amp; 1+3 KI-Setup** | Lineares **`720×596` Deep-Dive-Gauge**-Onboarding: `Willkommen` (simulierte Vorschau &amp; 3s Offline-Sandbox) → `Berechtigungen` (Finder-Anzeige &amp; Text-Only-Modus) → `KI wählen` 1+3 Auswahl (sprachabhängige Hero-Karte: Alibaba Cloud Bailian für ZH / Google Gemini 4 Live für EN+, lokaler Hintergrund-Download, **10-Plattform-API-Key-Registry** &amp; **Key-freie CLI-Abo-Brücken**) → `Üben` Coach-Karte &amp; einheitliches `CmdOrCtrl+Shift+Space`-Kürzel. |
| **10-Plattform-Key-Registry &amp; CLI-Brücken (`!mas && !msstore`)** | Einheitliche transaktionale **10-Plattform-Schlüsselregistry** (`Bailian/DashScope`, `Google Gemini`, `OpenAI`, `Volcengine Doubao` mit ehrlicher Dual-Key-Trennung, `DeepSeek`, `Zhipu BigModel`, `ModelScope`, `OpenRouter`, `Vercel AI Gateway`, `Custom/LAN` mit Opt-in `AllowLANPlaintextHTTP` exkl. IPv6 IMDS). Prozessgetrennte schreibgeschützte **CLI-Abo-Brücken** in `cmd/dive-runtime` (`Codex App-Server`, `OpenCode ACP`, `Claude Code`, `Pi RPC`, Tier-2 ACP) bleiben hinter `MsgCLIBridge` (nur `RoleUI`) isoliert und werden aus Mac App Store (`-tags=mygo_appstore,mas`) &amp; Microsoft Store (`-tags=msstore`) Builds entfernt (Gate 7: null `os/exec` in Store-Binaries). |
| **Echtzeit-Audio-RMS, Echo-sichere Earcons &amp; Overlay-Motion** | Lock-freier atomarer Audio-RMS-Side-Tap steuert ein **9-Zustands-Maskottchen &amp; Live-Wellenform**; echo-sichere Hinweistöne (`PlayCueFloat32`) hinter `EchoGate`; **WCAG AA (`>= 4.5:1`)** geprüfte Theme-Tokens mit OS-nativen Radien/Transparenz; klickdurchlässiges inverses **Spotlight-Scrim**, zweistufige progressive Striche, WCAG-adaptive Nummernbadges (`1/2/3`), **Ghost-Cursor + Klick-Wellen** und zweistufige `Esc`-Steuerung. |
| **Sicherheit, 8 Sprachen &amp; macOS-Display-Fix (Issues #11 &amp; #12)** | Gehärtetes `cmd/dive-approval` mit begrenztem Single-Point-Escaping für Unicode-Steuer-/Bidi-/`U+2028`/`U+2029`-Zeichen, Fail-Closed-Kürzung, `OnShow`-gebundenem Arming und **voller 8-Sprachen-Lokalisierung**. **Issue #11**: Standardantworten des AI-Tutors folgen nun automatisch der System-/UI-Sprache (`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`), inkl. Onboarding, Schnelleinstellungen, Tray &amp; `dive-approval`. **Issue #12**: entfernt veraltete `CGDirectDisplayID`-Geistereinträge beim Umschalten/Speichern (mit klarer Warnung), korrigiert `ShareFollowActive`-Fallback, ersetzt stumme ScreenCaptureKit-Leerdrops durch hilfreiche Diagnosen und zeigt in `--doctor` exakte autorisierte/fehlende Display-IDs an. |

</details>

<details>
<summary><strong>v0.6.0 Highlights (Desktop-Skills-Ökosystem, Ed25519-Signierung &amp; Dual-Store-Readiness)</strong></summary>

`v0.6.0` startet das **Desktop-Skills-Ökosystem** unter **[`dive.makeup/de/skills`](https://dive.makeup/de/skills)** — **13 offizielle Apache-2.0-Pakete, schreibgeschützt (`guide_only` / `L0`) und skriptfrei** mit kryptografischer **Offline-Ed25519-Signatur**, **`agentskills.io` `SKILL.md`-Kompatibilität** und interaktivem **Record a Skill** — begleitet von **Dual-Store-Compliance &amp; kanalgetrenntem Packaging** für Mac App Store und Microsoft Store:

| Säule | Funktionen in v0.6.0 |
| :--- | :--- |
| **Desktop-Skills-Ökosystem ([`dive.makeup/de/skills`](https://dive.makeup/de/skills))** | **13 offizielle, schreibgeschützte (`guide_only` / `L0`), skriptfreie Apache-2.0-Guides** (6 integrierte Starter-Skills + 7 Community-Katalog-Skills) für **Adobe Photoshop, Figma, Blender, DaVinci Resolve, OBS Studio, VS Code, Docker Desktop, GitHub Desktop, Proxmox VE, Cloudflare Dashboard, WordPress, Microsoft Excel und Finder / Datei-Explorer** samt **interaktivem 8-Sprachen-Webkatalog** und Detailseiten. |
| **Offline-Ed25519-Signatur &amp; Integrität** | Jede Katalog-Veröffentlichung wird offline per **Ed25519-Signatur** (`release.json.sig`), monotonem Anti-Rollback **`release_seq`**, Widerrufsliste und **In-Memory-SHA-256-Prüfung** vor der Installation verifiziert. |
| **`SKILL.md`, Record a Skill &amp; Schrittnavigation** | Standard-**`agentskills.io` `SKILL.md`-Kompatibilitäts-Fallback**, interaktives **Record a Skill** mit Hash-gebundener Freigabe sowie **bidirektionale Schrittnavigation (`Zurück` / `Weiter` / `Überspringen`) &amp; Dry-Run-Vorschau** in Kontrollzentrum und LiveBar. |
| **Dual-Store-Compliance &amp; Einwilligungs-Gate** | Explizites **Einwilligungs-Gate für Drittanbieter-Cloud-KI-Datenfreigaben** mit Ein-Klick-Widerruf (lokale &amp; Sandbox-Sitzungen ausgenommen), dazu **[Datenschutzerklärung](https://dive.makeup/privacy)** (ohne Telemetrie) und **[Support-Center](https://dive.makeup/support)**. |
| **Kanalgetrenntes Store-Packaging** | Strikt getrennte Build-Tags: **`-tags=mygo_appstore,mas`** (Mac App Store mit **0-SPI-Gate**) und **`-tags=msstore`** (Microsoft Store mit **PerMonitorV2-DPI-Manifest** &amp; **WACK 24/24**-geprüfter Pipeline). |

</details>

<details>
<summary><strong>v0.5.0 – v0.5.3 Highlights (5-Backend lokale Engine, 2×-Zoom-Grounding &amp; OS-Härtung)</strong></summary>

`v0.5.3` erweitert die einheitliche lokale Engine auf **5 Backends (`Integriert | Ollama | LM Studio | AMD Lemonade | Apple oMLX`)** über Primärmodell, L1-Entscheidung, L2-Grounding, L3-Planer und Sprache (STT/TTS), ergänzt **2×-Zoom-Grounding &amp; schreibgeschütztes Classic `inspect_roi` / `inspect_region`**, härtet **OS-Sicherheit, Bildschirmsperren-Erkennung, Windows-Unicode-Pfade &amp; Home-Pfad-Schwärzung** und liefert **Qwen-Einzeltransaktions-Tool-Abgleich, Kurzaussagen-Bestätigung &amp; offizielle KV-Cache-Keys**:

| Säule | Funktionen in v0.5.0 – v0.5.3 |
| :--- | :--- |
| **5-Backend lokale Engine: AMD Lemonade &amp; Apple oMLX (`v0.5.3`)** | Einheitliches **`Integriert | Ollama | LM Studio | Lemonade (:13305, automatischer /v1 -> /api/v1-Fallback) | oMLX (:8000)`** in allen Rollen inkl. Lemonade Whisper/Kokoro- und OpenAI-TTS-Presets, isolierte portgebundene lokale Keychain-Slots und geplante Download-Prüfung (`catalog-verify.yml`). |
| **OS-Sicherheit, 2×-Zoom-Grounding &amp; Sprach-Härtung (`v0.5.3`)** | macOS `primary+tab -> ctrl+tab`, `cmd/alt+tab` L3 + `NeedsHand`-Freigabepflicht, autoritative Auflösung koordinatenloser Scrolls vor Freigabe, strikte Post-Approval-Frische, Fail-Closed-3-Zustands-Sperr-/Bildschirmschoner-Erkennung (AST-gesichert), Caret-Flimmerfilter, Windows-Unicode-Kurzpfad &amp; Home-Pfad-Schwärzung; 2×-Zoom-Grounding (DecodeConfig-Bombenschutz + Sensitive-Rect-Schutz), Classic `inspect_roi` / `inspect_region` mit deterministischer Rückprojektion; null synthetische Prompts bei leerer STT, opt-in Kurzaussagen-Bestätigung (8-Sprachen-Stoppwort-Ausnahme), Qwen-Tool-Abgleich &amp; Multi-Monitor-LiveBar-Ausweichen. |
| **Einheitliche lokale Engine, CDN-Härtung &amp; UI-Feinschliff (`v0.5.2`)** | Lokale Engine als erstklassige Option für Primärmodell &amp; L1/L2/L3 mit strikter Loopback-Schlüsselisolation; gehärtete HTTPS/443-CDN-Allowlist, SHA-256-Prüfung beim Start und geschlossene `local_llm_err:*`-Fehlercodes ohne URL-Lecks; verifizierter Einzelquellen-Modellkatalog, einheitliche 2-Stufen-Chip-Höhen und 16:10-Displaykarten. |
| **Doubao Realtime & Responses API** | Natives **`Doubao-Seed-Realtime-1.0`** JSON-V3-WebSocket-Backend (strikt von Volcengine Ark isolierte Keys + Mute-Hints) und durchgängiges **OpenAI `/v1/responses`** (`store: false`). |
| **Pure-Go Voice-UX-Engine** | Einheitlicher `MicArbiter` + Hands-Free-Streaming, zweistufiger Idle-Schutz (60s Soft-Sleep + 400ms Pre-Roll / 10m Hard-Disconnect), experimenteller `CorrelatedEchoFilter`, 4-Zustands-`TurnJudge`, freitextfreies `SessionLedger` + `PoliteScheduler` und Offline-`--replay-turns`. |
| **Master-Detail-Modellstudio** | Klare Kennzeichnung von Pflicht-Hauptmodell und optionalen Rollen (L1 / L2 / L3 / Sprache / Lokal / Schlüsseltresor), eigene Modellnamen in allen Rollen und direkter Einstieg zum Gratis-Modell-Guide. |
| **Integrierte lokale LLM-Engine** | Verwalteter lokaler `llama-server` mit `0600` Port-Token und macOS Pipe-EOF Parent-Death-Reaper; erhältlich als **Thin**-Paket oder **Bundled**-Paket mit vorkonfiguriertem lokalem Modell. |
| **Zuverlässige Schlüssel &amp; OS-Feinschliff** | Dauerhafte API-Key-Persistenz über Neustarts, OpenAI-kompatibler L2-VLM-Grounder, standardmäßig screenshotfähige macOS-Fenster (optionaler Stealth-Schutz) und native Multi-Size-Icons in allen Windows-GUI-Binaries. |
| **Defense-in-Depth (S01–S32)** | Nicht umgehbare **`window_close`-Schutzgrenze**, vertrauenswürdige Hotkey-Kanonisierung, `<=150ms` Stabilitätsprüfung `VerifyTargetPatchStable` und optionale `<=24px` Maus-Mikrozitter-Totzone. |
| **8 Sprachen nativ** | Volle Lokalisierung in 8 Sprachen inkl. Deutsch mit automatischer Systemsprachenerkennung sowie nativem `ui.ShortcutRecorder`. |
| **Code-Signaturpolitik** | Formale **[Code-Signing-Richtlinie](docs/CODE_SIGNING_POLICY.md)**; macOS-Releases sind mit Apple Developer ID signiert und beglaubigt. Da `MITNC-1.0` Source-Available statt OSI-zertifiziertem Open Source ist, erfolgt künftiges Windows-Signing über ein kommerzielles/organisatorisches Authenticode-Zertifikat oder den Microsoft Store. |

</details>

---

## Funktionsweise

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="Vierstufiger sicherer Workflow: Privat beobachten, Visuell anleiten, Schreibvorgänge freigeben, Jederzeit übernehmen" />
</p>

- **Keine Selbstverschmutzung**: Schließt LiveBar und Overlay-Fenster nativ per `SCContentFilter` (macOS), `WDA_EXCLUDEFROMCAPTURE` (Windows) bzw. Portal/X11 (Linux) aus, ergänzt durch automatische Selbstverschmutzungserkennung.
- **Harte Datenschutzgrenzen**: Pausiert oder maskiert automatisch bei Passwort-Managern, System-Passwortabfragen, SecureInput, Sperrbildschirm oder geschützten Terminals; **Private Mode** begrenzt die Erfassung auf genau eine freigegebene App-PID.
- **Offline-Sandboxes &amp; GPU-Replay**: 3 integrierte Übungsumgebungen ganz ohne API-Key sowie native GPU-Zeitleisten-Wiedergabe.

---

## Downloads &amp; Plattformunterstützung

Fertige Pakete (Thin &amp; Bundled) gibt es unter **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)**:

| Plattform | Architekturen | Pakete | Status |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **Voll nativ** — ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap, optionales AX-Grounding; Apple Developer ID signiert &amp; notariell beglaubigt |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **Voll nativ** — DXGI Desktop Duplication, HDR-LUT-Tonemapping, `WDA`-Ausschluss, `SendInput`, Win32 UIA &amp; Low-Level-Hooks |
| **Linux (Wayland &amp; X11)** | `amd64`, `arm64` | `-preview.deb`, `-preview.rpm`, `-preview.pkg.tar.zst`, `-preview.tar.gz`, AUR `divemakeup-bin` / `divemakeup` | **M1 Read-Only + natives Wayland/X11-M1.5-Preview (`CGO_ENABLED=0` `purego`)** — Wayland (Portal/PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop`-Portal) &amp; X11 (`libX11`/`libXrandr`/`XTEST`), `evdev`-Übernahmeschutz, wlroots 8-Transform-Geometrie, `SO_PEERCRED` IPC, MCP 2.0. Arch Linux: `sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` oder `yay -S divemakeup-bin`. |

---

## Schnellstart

### 1. Lokal bauen &amp; starten

Erfordert **Go 1.27.5** (`GOTOOLCHAIN=local`). Starten Sie stets über `dive-launcher` (standardmäßig M1 Read-Only):

```bash
go build -o bin/ ./cmd/...
./bin/dive-launcher --lang de
```

### 2. Diagnose, Benchmarks, Offline-Eval &amp; MCP

```bash
./bin/dive-launcher --doctor --json
./bin/dive-launcher --bench --json
./bin/dive-launcher --eval
./bin/dive-launcher --print-mcp-config --mcp-host antigravity
```

<details>
<summary><strong>Entwickler-Gates, Lizenzprüfung &amp; lokales Packaging</strong></summary>

```bash
./scripts/check_gates.sh
./scripts/check_third_party_licenses.sh
VERSION=0.7.12 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## Architektur &amp; Mehrprozess-Isolation

Dive Makeup trennt die MyGo-GPU-Oberfläche strikt vom **Zero-MyGo Pure-Go-Kern** (`CGO_ENABLED=0` für alle 6 Ziele: `darwin/windows/linux` × `amd64/arm64`).

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Dive Makeup Mehrprozess-Sicherheitsarchitektur" />
</p>

| Binary | Aufgabe | Harte Isolations-Gates |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | Einheitlicher Einstiegspunkt, Modus-Orchestrator, lokale LLM-Verwaltung, Diagnose-CLI | Zero-MyGo (Gate 1), kein Broker/Executor/Store/SQLite (Gate 2e) |
| `cmd/dive` | Native GPU Read-Only Tutor-UI, Onboarding, Modellstudio, LiveBar, Whiteboard, Replay | ADR-0002/0004 Allowlist, AST Gates 2b–2d, keine Schreib-/Direkt-IPC-Pfade |
| `cmd/dive-broker` | Einziger `SafetyBroker`, OS-Peer + HMAC-SHA256 IPC, OS-Executor, `ActionJournal`, SQLite WAL | Zero-MyGo (Gate 1), Fail-Closed Takeover-Monitor &amp; Zielprüfung |
| `cmd/dive-approval` | Minimaler isolierter Freigabeprozess (Bis-unten-Lesen + 350ms scharfgeschalteter Mausklick) | Kein DSL/UI/`uiclient`/Broker/Executor/Store (Gate 3) |
| `cmd/dive-supervisor` | Broker-Watchdog &amp; Crash-Recovery `InputLedger`-Tastenfreigabe | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | Dual-Engine-Proposer (Realtime + Classic-Planer, L0–L3 Entscheidung, AX/SoM/VLM) | Zero-MyGo (Gate 1), kein Broker/Executor/Store (Gate 2e) |
| `cmd/dive-mcp` | Offizieller Go MCP SDK (`stdio` + Loopback HTTP/SSE) Server mit Observe-First &amp; `<15ms` Stopp | Zero-MyGo (Gate 1), reines JSON-RPC auf stdout |

---

## QA, Fuzzing &amp; Echte OS-E2E-Tests

```bash
make fuzz FUZZ_TIME=10s
make bench
make visual-offline
```

Details zur echten Desktop-Verifikation finden Sie in **[`qa/README.md`](qa/README.md)**.

---

## Roadmap

| Meilenstein | Status | Schwerpunkt |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | Veröffentlicht | Mehrprozess-Isolation (`ADR-0001`–`0006`), M1 Read-Only &amp; M1.5 `SafetyBroker`, 4-Stufen-Modellstudio, 5-Backend lokale Engine, Doubao/Responses, MCP 2.0, Linux M4 &amp; S01–S32 |
| **`v0.6.0`** | Veröffentlicht | **Desktop-Skills-Ökosystem** (`dive.makeup/de/skills`, 13 signierte visuelle Apache-2.0-Pakete, `SKILL.md`-Kompatibilität, Record a Skill) &amp; **Dual-Store-Compliance / Packaging** (Einwilligungs-Gate, MAS 0-SPI &amp; MS Store WACK 24/24) |
| **`v0.7.0`** | Veröffentlicht | **Floating Island (`260×44` + `368px` IslandSheet) &amp; 8-zeilige Schnelleinstellungen**, 4-stufiges Onboarding &amp; 1+3 KI-Setup, 10-Plattform-Key-Registry, schreibgeschützte CLI-Brücken (`!mas && !msstore`), Audio-RMS-Maskottchen &amp; Overlay-Motion, 8-Sprachen-`dive-approval` &amp; **Issues #11 / #12** |
| **`v0.7.1` – `v0.7.2`** | Veröffentlicht | **Windows 11 echt transparente Floating Island &amp; `44×44` MiniOrb**, **symmetrisches 2+2 Modell-Setup**, **10-Plattform OS-Keychain** + persistente Loopback-Ports, **13 Desktop-Skills (8 UI-Sprachen)**, Broker-synchronisierte `460×280` Freigabe (`MsgApprovalWindowBounds`), Pre-Probe `WDA_EXCLUDEFROMCAPTURE`, AB-BA-Deadlock-Beseitigung, 8-Sprachen-UAC/Polkit-Minimum, Regex-freies `RedactUserHomePath` &amp; Standard-`Apache-2.0` `LICENSE` |
| **`v0.7.3`** | Veröffentlicht | **Native Linux-M1-Aufnahme (Issue #14, Wayland Portal/PipeWire + X11 `purego`, `CGO_ENABLED=0`; M1.5 Preview/geplant)**, Mikrofon-Autostart im Leerlauf, `ProxyFromEnvironment`, Hangul-Filler-Härtung, Reasoning-`max_tokens`, UTF-8-BOM-Toleranz, Gemini Live `mediaResolution`, GitHub-403/429-Fallback &amp; `cloudflare/circl v1.6.3` |
| **`v0.7.4`** | Veröffentlicht | **Logo-abgestimmter KI-Aktionszeiger &amp; 270°-Führungsring** (M1-Geisterzeiger + M1.5-Echtzeitfeedback), Null-Klartext-`Eingabe`-Badge, 4-stufige Bewegungsintensität &amp; 8-Sprachen-Badges |
| **`v0.7.5`** | Veröffentlicht | **Gesteuerte LiveBar-Ausführung E2E** (`dive-runtime -stdin-bootstrap` + dauerhafte `MsgActionResult`-Fortsetzung + Chat/VL-Fallback), **Qwen3.8-Omni-Flash-Realtime** verschachtelte `tools` + echte `ApplyResultCh`-Bestätigung + Anti-Halluzination, `LocalLLMManager.CancelDownload`, 8-Sprachen-Offline-Sandboxes (ohne 25px-Versatz), rein transparente macOS-LiveBar/QuickInput &amp; klickbare Modus-Pille im Kontrollzentrum |
| **`v0.7.6`** | Veröffentlicht | **KI-Automatik als Standard in Direkt-Builds** (`controlled_exec` + `ApprovalTierRelaxedSafe`; `SafetyBroker`-Untergrenzen; MAS strikt Nur-Lesen), **Ein-Klick-Modusumschalter** (LiveBar/QuickInput-Badge, QuickSettings-3-Segment-Schalter, Kontrollzentrum-Karte), **automatische Ausführungs-Screenshots** (Loopback oder `&lt;provider&gt;:screen`; `ax_only` beachtet), **Ein-Klick-macOS-Berechtigungen** (Allowlist-IPC + sofortiger Retry) &amp; **atomare `policyRevision` / Fail-Closed-Config / `--mcp-stdio`-Tier / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID`** |
| **`v0.7.8`** | Veröffentlicht | **10x Skydive-Ausführungsengine** (`open_url`/`open_app` `<100ms`, `actions[1..4]`-Batches, Top-40-AX `element_id`, Multi-Signal-`PostVerifier`, Schleifenschutz, Single-Key-Vision-Defaults), **FluidCursor 2D-Komet** (`0ms` 270°-Ring, `240–1050 px/s`-Spur, 5 Formen, ruhiger Toast, experimenteller Windows Direct System FluidCursor), **Echtzeit-Sprachsteuerung** (Qwen Omni/OpenAI Realtime `0ms`, `<30ms` 8-Sprachen-Stopp, Rückfrage-Fortsetzung, Whisper-Fallback, Live-Timer), **Plattform-Härtung** (macOS `excludingApplications`, `UCKeyTranslate` AZERTY/QWERTZ/Dvorak, Windows Dual-Monitor-Fokus, Linux reines Go Wayland/X11 + `evdev`) &amp; **`MITNC-1.0`** *(integriert `v0.7.7`)* |
| **`v0.7.9`** | Veröffentlicht | **4-Modi-Betriebssicherheit** (`Full Auto` für VMs mit Zeiger-Bestätigung, reibungsloses `AI Auto`, Inline-4-Modi-Schalter in Floating-Bar-Einstellungen &amp; `dive-approval`, 8 Sprachen), **60fps Mausverfolgungs-KI-Cursor** (Pfeil + 2D-Komet + Phasen-Pille, `28ms`-Polling, `0%` Leerlauf), **Windows 11 MSIX &amp; `--mcp-stdio`-Pool-Härtung (`#16`)** (`FindFirstFile`-Reparse-Prüfung, isolierte SQLite/`InputLedger`-Verzeichnisse + `--data-dir`/`DIVE_DATA_DIR`, 1000Hz-Hook-Queue), **OpenCode Go Preset &amp; Reasoning-Modell-Kompatibilität (`#17`)** (`opencode.ai/inference/go/v1`, 5 Presets + eigenes Modell, anonyme `x-opencode-session`-Header, Reasoning-Unterdrückung &amp; `&lt;think&gt;`-Stripping, 2048-Token / 45s, Text + Top-40-AX-Fallback) &amp; **macOS Fokus-Wiederherstellung, Patch-Toleranz &amp; Trackpad-Härtung (`#18`)** (Pre-RPC-Schließen, `TargetRevision`-Bounce-Resilienz, `240x108`-RGB-Patch-Prüfung mit 90ms-Settle, Mikro-Drag-Ausschluss im Dialog) |
| **`v0.7.10`** | Veröffentlicht | **4-teiliger Vollduplex-Sprachschutz** (Gating, `0.15` Ducking, ehrliche Fehlerhinweise &amp; Onset-Guard), **9-Linien-Scroll-Verifikation &amp; 120ms-Settle** (erkennt umgekehrte/wirkungslose Scrolls), **`One window only`-Sperre &amp; 5-Zeilen-Selbstdiagnose** (`ipc.MsgSetWindowLock`, bereinigtes `locked_app_label`), **Chunked-Typing- &amp; `GetWindowBand`-UAC-Nachgiebigkeit** (`DispatchedRunes`, Anti-Replay), **MCP Observe-First (`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`), Cooldown, Kosten-HUD &amp; OpenAI `Priority`** &amp; **`SenseVoice-Small int8` (~166 MB) Offline-Sprache** (`sherpa-onnx` `v2.0.4`, Direct-Builds) |
| **`v0.7.11`** | Veröffentlicht | **Spracheingabe &amp; Echtzeit-Wiederverbindung** (hybrides Tap `&lt;300ms`/Hold `&gt;=300ms`, blaues `[🎤]` im Leerlauf, 3-Stufen-Feedback, stille WebSocket-Freigabe &amp; Auto-Reconnect, Entwurfssync, Bailian/Qwen-Fallback &amp; `IssueCaptureTransientBusy`) &amp; **Browser-/macOS-Zuverlässigkeit (`#18`)** (HTTP+CLI-Bridge-Alias-Normalisierung &amp; atomare Mikro-Batches, nicht-blockierendes `ErrObservationChanged`-Retry, Stage Manager-Filter + `"desktop"`-Start + `Bounds`-Settle, Lockdown Mode `AXFrontmost` &amp; `LDMGlobalEnabled`, `220ms` Klick-Nachprüfung) |
| **`v0.7.12`** | **Veröffentlicht (Aktuell)** | **3-stufiges browsergezieltes `open_url`-Routing** (explizites `Action.App`, Vordergrundbrowser-Vererbung `1 A` + `LastOpenedBrowser`, verankerte 0-Token-Verbundbefehle), **`windowLock`-URL-Sperre &amp; vertrauenswürdiger Browserstart** (keine rohen Anführungszeichen, macOS `-b &lt;BundleID&gt;`, Windows `HKLM`/Systempfade, Linux asynchron), **lokalisierungsunabhängiges macOS-`proc_pidpath`**, **adaptiver HTTP-`413`-Retry** &amp; **native `node24`-Workflows + Gate 0** |
| **`v0.8` – `v0.9`** | Geplant | Aufgabenbezogener verschlüsselter Kontextspeicher, **`Dive Runtime`** Headless-Go-SDK für KI-Harnesses &amp; **`Dive Benchmark`** reproduzierbare öffentliche Evaluation |
| **`v1.0`** | Geplant | Plattformübergreifende Zertifizierung, externes Sicherheitsaudit &amp; vollständige Store-/Paketmanager-Verteilung |

---

## Architekturentscheidungen &amp; Compliance

Dive Makeup ist eine **100 % Clean-Room**-Implementierung unter der **MIT + NO CLAUDE License (`MITNC-1.0` / `LicenseRef-MITNC-1.0`, Source-Available)** — MIT-ähnliche Rechte für alle außer Anthropic, PBC sowie verbundene Unternehmen, Crawler und Trainingspipelines — ohne AGPL-, GPL-, unlizenzierte oder proprietäre Inhalte. Frühere Releases **`v0.2.0`–`v0.7.6`** verbleiben unter ihrer ursprünglichen **Apache-2.0**-Lizenz; Drittanbieter-Abhängigkeiten behalten ihre eigenen Lizenzen gemäß [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).

- [Desktop-Skills-Katalog (`dive.makeup/de/skills`)](https://dive.makeup/de/skills)
- [Datenschutzerklärung (`dive.makeup/privacy`)](https://dive.makeup/privacy)
- [Support-Center (`dive.makeup/support`)](https://dive.makeup/support)
- [Glacier Ceramic &amp; Liquid Glass Design-Spezifikation](docs/DESIGN.md)
- [Produkt-Roadmap (`v0.7.12` – `v1.0`)](docs/ROADMAP.md)
- [ADR-0001: Architektur-Baseline](docs/adr/0001-architecture-baseline.md)
- [ADR-0002: M1 Read-Only-Grenzen](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: M1.5 Kontrollierte Ausführung &amp; SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: Einheitlicher Launcher &amp; RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005: M1.5 Optionale Accessibility-Grenzen](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006: Opt-In CLI Subscription Bridge Vertrauensgrenze](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Clean-Room-Herkunft &amp; Compliance](docs/CLEANROOM.md)
- [Code-Signing-Richtlinie](docs/CODE_SIGNING_POLICY.md)
- [Microsoft Store 7.20 Offenlegungsentwurf](docs/compliance/ms-store-7.20-draft.md)
- [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)

> **Marken- &amp; Unabhängigkeitshinweis**: *Skydive* und *ChatGPT* sind Produkte/Marken von OpenAI. **Dive Makeup** ist eine unabhängige Clean-Room `MITNC-1.0` Source-Available-Alternative zu Skydive und steht in keiner Verbindung zu OpenAI.
