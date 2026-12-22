<div align="center">

<p>
  <a href="./README.md">English</a> · <a href="./README.zh-CN.md">简体中文</a> · <a href="./README.zh-TW.md">繁體中文</a> · <a href="./README.ja.md">日本語</a> · <a href="./README.ko.md">한국어</a> · <a href="./README.de.md">Deutsch</a> · <strong>Español</strong> · <a href="./README.fr.md">Français</a>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — Alternativa source-available y multiplataforma a Skydive, tutor visual de escritorio en tiempo real y compañero controlable de AI Computer Use en 100% Go y MyGo Native GPU" />
</p>

<p>
  <strong>Alternativa source-available y multiplataforma a Skydive</strong> — un tutor visual de escritorio en tiempo real y compañero controlable de AI Computer Use construido 100 % en Go puro + MyGo Native GPU para macOS 14+, Windows 10/11 y Linux (Wayland &amp; X11).
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/Website-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="Sitio web dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="Última versión" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="Estado de CI" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/Modo%20predeterminado-M1%20Solo%20lectura-059669?style=flat&labelColor=ECFDF5" alt="M1 Solo lectura" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#buscas-una-alternativa-source-available-a-skydive">Alternativa a Skydive</a> ·
  <a href="#capturas-del-producto">Capturas</a> ·
  <a href="#novedades-en-v0712">Novedades v0.7.12</a> ·
  <a href="https://dive.makeup/es/skills">Catálogo de Skills</a> ·
  <a href="#descargas-y-plataformas-compatibles">Descargas</a> ·
  <a href="#inicio-rápido">Inicio rápido</a> ·
  <a href="#arquitectura-y-aislamiento">Arquitectura</a> ·
  <a href="#qa-fuzzing-y-e2e-en-so-real">QA y Verificación</a> ·
  <a href="#hoja-de-ruta">Hoja de ruta</a> ·
  <a href="#registros-de-diseño-y-cumplimiento">Cumplimiento</a>
</p>

</div>

---

> [!WARNING]
> **Aviso de dominio oficial y seguridad**
>
> **[https://dive.makeup](https://dive.makeup)** es el **ÚNICO** sitio web oficial de Dive Makeup, y **[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** es el **ÚNICO** repositorio y canal oficial de lanzamientos.
>
> Dominios similares como `divemakeup.cn`, `divemakeup.com` u otros dominios parecidos **NO** pertenecen a este proyecto y pueden distribuir malware, instaladores manipulados o estafas. Descarga los binarios únicamente desde [GitHub Releases](https://github.com/web-casa/divemakeup/releases) o [https://dive.makeup](https://dive.makeup) y verifica `SHA256SUMS.txt`.

## ¿Buscas una alternativa source-available a Skydive?

Si te gusta el flujo de anotación de pantalla en vivo y guía por voz impulsado por **OpenAI Skydive**, pero necesitas **soporte para Windows 10/11 y Linux**, **compatibilidad con macOS 14+**, **auditabilidad de código fuente** o **traer tus propios modelos (BYOK) y tutoría local de $0**, **Dive Makeup** está construido desde cero exactamente para ese propósito:

| Dimensión | OpenAI Skydive (Propietario) | Dive Makeup v0.7.12 (Alternativa Source-Available) |
| :--- | :--- | :--- |
| **Sistemas soportados** | Solo macOS 26+ en el lanzamiento | **macOS 14+ (`arm64`/`amd64`)**, **Windows 10/11 (`amd64`/`arm64`)**, **Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **Licencia y runtime** | Cliente cerrado dentro de ChatGPT | **100 % Clean-Room MITNC-1.0** (`LicenseRef-MITNC-1.0`, source-available) Go puro + MyGo `v1.0.0-beta.14` Native GPU (~30 MB RSS, sin Electron/WebView) |
| **Modelos y coste** | Ligado a ChatGPT Pro / Business Premium | **Estudio de modelos Master-Detail + motor local de 5 backends** — Tiempo real (Qwen Omni, Gemini Live, OpenAI `gpt-realtime-2.1`, Doubao, Custom), Decisión L1, Grounding L2 (AX/UIA + SoM + VLM), Planificador L3, Integrado / Ollama / LM Studio / Lemonade / oMLX |
| **Desktop Skills** | Flujos propietarios | **13 Skills visuales oficiales firmadas** ([`dive.makeup/es/skills`](https://dive.makeup/es/skills)) — MITNC-1.0 (anteriormente Apache-2.0 en `v0.6.0`–`v0.7.6`), solo lectura (`guide_only` / `L0`), sin scripts, firma offline Ed25519, compatibilidad `agentskills.io` `SKILL.md` y **Record a Skill** |
| **Permisos por defecto** | Automatización de altos privilegios | **M1 Solo lectura por defecto** (sin paquetes de escritura OS enlazados; M1.5 opt-in; puerta de consentimiento de IA en la nube; matriz **S01–S32**) |
| **Ecosistema de agentes** | Runtime cerrado | **MCP 2.0 (`stdio` + HTTP/SSE local)** con guardia Observe-First, parada preventiva `<15ms`, deshacer LIFO `ActionJournal` y SQLite WAL VFS |

---

## Capturas del producto

Todas las capturas siguientes fueron tomadas directamente de Dive Makeup `v0.7.12` ejecutándose de forma nativa en macOS (2× Retina CoreText) y Windows 11 24H2 (Direct3D 11).

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/macos-real-desktop.png" width="100%" alt="LiveBar flotante de Dive Makeup en escritorio real de macOS" />
      <br /><sub><strong>macOS real (2× Retina)</strong> — Barra de menús nativa + LiveBar flotante y Centro de control</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/windows-real-desktop.png" width="100%" alt="Dive Makeup LiveBar y Onboarding en escritorio real de Windows 11 24H2" />
      <br /><sub><strong>Windows 11 24H2 real (D3D11)</strong> — Isla Flotante verdaderamente transparente + Onboarding mínimo</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/onboarding-models.png" width="100%" alt="Configuración simétrica de modelos 2+2 en Dive Makeup" />
      <br /><sub><strong>Configuración simétrica 2+2 (NUEVO)</strong> — Plataformas multimodelo, puentes CLI de solo lectura, LLM locales de 5 backends y claves API</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/skills-practice.png" width="100%" alt="Desktop Skills y práctica en 8 idiomas" />
      <br /><sub><strong>Desktop Skills y práctica (NUEVO)</strong> — 13 Skills visuales oficiales firmadas en 8 idiomas UI + Record a Skill</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-cli-bridge.png" width="100%" alt="Panel de puente de suscripción CLI de solo lectura" />
      <br /><sub><strong>Puente de suscripción CLI (NUEVO)</strong> — Codex, OpenCode, Claude Code, Pi y Tier-2 verificados en solo lectura (builds Direct)</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-models.png" width="100%" alt="Centro de control de modelos y perfiles" />
      <br /><sub><strong>Estudio de Modelos Master-Detail (Modelo principal)</strong> — Qwen3.8 Omni, Gemini 4 Live, OpenAI Realtime, Doubao-Seed-Realtime-1.0 y Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-decision.png" width="100%" alt="Enrutamiento de roles L1, L2 y L3" />
      <br /><sub><strong>Enrutamiento por roles (L1 / L2 / L3)</strong> — Configuración independiente para Decisión, Grounding visual, Planificador y Voz</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-local-engine.png" width="100%" alt="Motor local de 5 backends en Dive Makeup (Integrado, Ollama, LM Studio, Lemonade, oMLX)" />
      <br /><sub><strong>Motor local de 5 backends</strong> — <code>llama-server</code> gestionado (Thin y Bundled) + Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-grounding.png" width="100%" alt="Bóveda de claves API de 10 plataformas en el llavero del sistema" />
      <br /><sub><strong>Bóveda OS Keychain de 10 plataformas</strong> — Almacenamiento unificado en el llavero del SO con pruebas de conexión</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-permissions.png" width="100%" alt="Tarjetas de permisos por pantalla" />
      <br /><sub><strong>Pantalla y permisos</strong> — Autorización explícita por monitor mediante tarjetas visuales</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/isolated-approval.png" width="100%" alt="Ventana de aprobación aislada M1.5 en esquina segura 460×280" />
      <br /><sub><strong>Aprobación aislada 460×280</strong> — Sincronizada con Broker vía <code>MsgApprovalWindowBounds</code> + clic armado 350ms</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/replay-timeline.png" width="100%" alt="Línea de tiempo de reproducción GPU nativa" />
      <br /><sub><strong>Reproducción GPU nativa</strong> — Auditoría paso a paso saneada con proyección de anotaciones</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>Más pantallas 2× Retina (Bienvenida, sandboxes offline, privacidad y ajustes generales)</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/onboarding-welcome.png" width="100%" alt="Asistente de bienvenida de Dive Makeup" />
      <br /><sub><strong>Onboarding sin fricción</strong> — Introducción M1 de solo lectura y sandboxes offline sin clave API</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/onboarding-practice.png" width="100%" alt="Sandboxes offline integrados en Dive Makeup" />
      <br /><sub><strong>3 sandboxes offline integrados</strong> — Prueba las anotaciones en pantalla al instante sin clave API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-privacy.png" width="100%" alt="Controles de privacidad y presupuesto" />
      <br /><sub><strong>Privacidad y presupuesto</strong> — Pausa automática en gestores de contraseñas, Private Mode y topes diarios</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/es/control-center-general.png" width="100%" alt="Ajustes generales (8 idiomas, tema, posición de LiveBar y atajos)" />
      <br /><sub><strong>General</strong> — 8 idiomas UI, tema claro/oscuro/sistema, posición de LiveBar y atajos globales</sub>
    </td>
  </tr>
</table>

</details>

---

## Novedades en v0.7.12

`v0.7.12` introduce **enrutamiento `open_url` en 3 capas dirigido al navegador**, **bloqueo de ámbito URL en `One window only`**, **detección de ventanas en macOS inmune al idioma (`proc_pidpath`)**, **reintento adaptativo ante HTTP `413`** y **pipelines CI/Release nativos en `node24`**, sobre la base de `v0.7.11`:

| Pilar | Mejoras en v0.7.12 |
| :--- | :--- |
| **Enrutamiento `open_url` en 3 capas** | Nuevo `domain.Action.App` (solo en `ActionOpenURL`) en Planner (HTTP + CLI Bridge), MCP `divemakeup_propose_action` y micro-comandos 0-Token; herencia verificada bajo bloqueo del navegador en primer plano (`1 A`) + memoria `LastOpenedBrowser` (`CheckpointState`) y micro-comandos compuestos anclados `^...$` que rechazan cláusulas multipaso. |
| **Bloqueo `One window only` y arranque confiable** | Bloquea `ActionOpenURL` bajo `windowLock` (`ErrWindowLockActionOutsideScope`); `ValidateOpenURLTarget` rechaza `"` y `\` sin codificar (preserva `%22`); macOS usa `/usr/bin/open -b &lt;BundleID&gt;`, Windows solo rutas `HKLM`/del sistema (sin `HKCU`/`LookPath`/reparse points) y Linux inicia asíncronamente desde prefijos confiables (`EvalSymlinks`). |
| **Detección inmune al idioma** | macOS resuelve `CFBundleIdentifier` mediante `proc_pidpath` + `Info.plist` en solo lectura (caché por `(pid, startNano)`, sin `NSRunLoop` ni SPIs privadas) de forma estable en todos los idiomas. Linux X11 cachea `/proc/&lt;pid&gt;/exe` frente a falsificación de `WM_CLASS`. |
| **Reintento adaptativo HTTP `413`** | Hasta 1 reintento acotado de compresión/reescalado JPEG en Go puro en `OpenAICompatPlanner`, `AnthropicCompatPlanner` y `OpenAIResponsesPlanner`, con reproyección automática de coordenadas al reducir resolución. |
| **Workflows nativos `node24` y Gate 0** | Los 4 workflows actualizados a versiones mayores nativas `node24` (`checkout@v7`, `setup-go@v7`, `upload-artifact@v7`, `download-artifact@v8`); `release.yml` copia `docs/releases/${TAG}.md` literalmente (rechaza `..`, sin interpolación shell); Gate 0 en `scripts/check_gates.sh` lo valida con autoprueba. |

<details>
<summary><strong>Resumen v0.7.11 (Renovación de voz y reconexión en tiempo real + Fiabilidad navegador/macOS #18)</strong></summary>

`v0.7.11` renueva la **entrada de voz y reconexión en tiempo real** y refuerza la **fiabilidad en navegador y macOS (Issue `#18`)**, sobre la base de `v0.7.10`:

| Pilar | Mejoras en v0.7.11 |
| :--- | :--- |
| **Voz híbrida Tap-to-Talk y Hold-to-Talk** | Un clic breve (`&lt;300ms`) activa escucha continua en `LiveBar` que sobrevive cambios de foco (watchdog de 45s `MaxTogglePTTDurationSec` + VAD de silencio); mantener pulsado (`&gt;=300ms`) conserva el envío al soltar. El botón azul `[🎤]` permanece siempre disponible en reposo de ejecución controlada. |
| **Feedback vocal de 3 etapas y reconexión limpia** | **Preparando voz → Escucha con onda en vivo → Transcribiendo** elimina recortes iniciales y silencios. Cierre silencioso de WebSockets inactivos y reconexión bajo demanda (Qwen Omni, OpenAI Realtime, Gemini Live, Doubao), sincronización automática de borradores al reintentar, fallback de claves Bailian/Qwen y separación estricta de `IssueCaptureTransientBusy` y `IssueNetworkDisconnected`. |
| **Normalización de alias y micro-lotes atómicos (`#18`)** | Fallback compartido HTTP + CLI Bridge (`url`/`href`/`app`/`app_name`/`target`/`value` → `text` con validación estricta `ValidateOpenURLTarget`/`ValidateOpenAppTarget`), prevalidación atómica antes de `SafetyBroker` y hasta 2 reintentos de reparación sin captura extra. |
| **Reintento no bloqueante `ErrObservationChanged` (`#18`)** | `Observer` libera `capMu` y reintenta con backoff `60ms → 110ms → 160ms`, cortocircuitando al instante en bloqueos de privacidad (`ErrCaptureBlockedSensitive`) y corrigiendo el orden de `coldRetryUsed`. |
| **macOS Organizador Visual y Modo de Aislamiento (`#18`)** | Filtra capas `WindowManager`/`Dock` con enrutamiento mínimo `"desktop"` (solo acciones no puntero `ActionOpenApp`/`ActionOpenURL`/atajos de apertura) y estabilización de 2 muestras `WindowID` + `Bounds`; añade fallback `AXFrontmost` y diagnóstico de solo lectura `LDMGlobalEnabled` en la autocomprobación de 5 filas. |
| **Re-muestreo de clic a `220ms` y disyuntor (`#18`)** | Los clics normales no-L3 re-muestrean tras `220ms`, continúan suavemente una vez (`OutcomeSubmittedUnverifiedContinued`) con aviso anti-repetición y pausan con `RunPausedUnchangedScreen` si el siguiente paso tampoco cambia. |

</details>

<details>
<summary><strong>Resumen v0.7.10 (Guardia de voz full-duplex, scroll de 9 líneas, bloqueo de ventana, MCP Observe-First y SenseVoice-Small)</strong></summary>

## Novedades en v0.7.10

`v0.7.10` incorpora la **guardia de voz full-duplex de 4 piezas**, **verificación direccional de scroll de 9 líneas y estabilización de 120ms**, **bloqueo de ámbito `One window only` y autodiagnóstico de 5 filas `Check my computer`**, **cesión por tecla física en escritura por bloques y cesión UAC con `GetWindowBand`**, **MCP Observe-First (`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`) con fallback por cooldown, HUD de coste de sesión y nivel OpenAI `Priority`**, y **voz offline `SenseVoice-Small int8` (~166 MB)**, sobre la base de `v0.7.9`:

| Pilar | Mejoras en v0.7.10 |
| :--- | :--- |
| **Guardia de Voz Full-Duplex de 4 Piezas** | Filtrado de audio/transcripciones especulativas mientras hay acciones en curso (`MaxSpeculativeAudioFrames=125` / `MaxSpeculativeTranscriptChunks=512`), atenuación por murmullos (`AudioDuckGain=0.15`), avisos honestos de fallo y protección de inicio de voz (onset guard). |
| **Verificación de Scroll de 9 Líneas y 120ms** | Correlación paralela de píxeles en 9 líneas (`verified` / `reversed` / `no_directional_shift` / `inconclusive_low_contrast`) junto a una espera de estabilización de 120ms para detectar al instante scrolls sin efecto o invertidos. |
| **Bloqueo `One window only` y Autodiagnóstico de 5 Filas** | `ipc.MsgSetWindowLock` exclusivo de `RoleLauncher` fija la ejecución a la ventana objetivo (bloquea `open_app`, foco entre ventanas y `Alt+Tab`/`Cmd+Tab` incluso en `full_auto`, exponiendo solo `locked_app_label` saneado), más autodiagnóstico de 5 filas `Check my computer`. |
| **Escritura por Bloques y Cesión UAC `GetWindowBand`** | Envío de texto por bloques con seguimiento en vivo de interrupciones por tecla física (`DispatchedRunes`, `ProgressUnconfirmed`, anti-reproducción semántica) y detección segura de avisos elevados/UAC en Windows mediante `GetWindowBand`. |
| **MCP Observe-First, Cooldown, HUD de Coste y OpenAI `Priority`** | Nueva 9.ª herramienta MCP `divemakeup_observe` que emite tokens `obs-...` de un solo uso (30s, redactados incluso en `full_auto`) + `observe: true` en línea, `--print-mcp-config --mcp-host antigravity|agy|claude|cursor|codex|opencode|all`, fallback por cooldown ante errores transitorios (HTTP 429/502/503/504/529 y timeouts), HUD de coste en nanodólares y nivel OpenAI `Priority`. |
| **Voz Offline `SenseVoice-Small int8` (~166 MB)** | `sherpa-onnx` (`v2.0.4`, `Apache-2.0`) con SHA-256 fijado y STT multilingüe local sin puertos (solo builds Direct; deshabilitado en MAS/MSStore). |

</details>

<details>
<summary><strong>Resumen v0.7.9 (Seguridad de 4 modos, Cursor IA 60fps, OpenCode Go y #16/#17/#18)</strong></summary>

`v0.7.9` incorpora **seguridad operativa de 4 modos (`Full Auto` para VMs + `AI Auto` sin fricción + selectores integrados)**, el **compañero de cursor IA de 60fps que sigue el ratón (Opensky / Freefall)**, **endurecimiento de MSIX en Windows 11 y pool `--mcp-stdio` multi-instancia (`#16`)**, un **preset nativo OpenCode Go multimodelo con compatibilidad para modelos de razonamiento (`#17`)** y **endurecimiento en macOS para recuperación de foco tras aprobación, tolerancia de parche RGB y clics en trackpad (`#18`)**, sobre la base del motor Skydive 10x, barra unificada, FluidCursor, voz a acción y **`MIT + NO CLAUDE License (MITNC-1.0)`** de `v0.7.8`:

| Pilar | Mejoras en v0.7.9 |
| :--- | :--- |
| **Seguridad Operativa de 4 Modos y Selectores Integrados** | Nuevo nivel **`Full Auto` (`full_auto`)** para VMs y sandboxes: 100 % cero ventanas de aprobación en terminal, instalaciones, borrados, acciones entre apps y avisos de contraseña/admin en VM sin enmascarar (protegido con confirmación de puntero físico anti-teclado; mantiene parada `&lt;15ms` `Esc` / `[■ Detener]` / voz `"stop"` y fail-closed en bloqueo del SO). **`AI Auto` (`relaxed_safe`)** sin fricción: abrir apps cotidianas y navegadores (`open_app "Safari"`, `Notes`, `VS Code`), cambiar ventanas (`Cmd+Tab` / `FocusWindow`), cerrar pestañas (`Cmd+W`) y clics multi-app fluyen sin popups incluso en sesiones con tráfico web (solo pregunta en terminales reales, pagos, borrados destructivos, gestores de contraseñas o cierre total de apps). Selector instantáneo de 4 modos (`Full Auto | AI Auto | Ask First | Read-Only`) en la **primera pantalla de Ajustes de la Barra Flotante** Y dentro del **diálogo aislado `dive-approval`** (8 idiomas reactivos). |
| **Compañero de Cursor IA de 60fps** | Cursor IA de 60fps que sigue el ratón en macOS, Windows y Linux mientras la IA piensa o ejecuta: flecha brillante + cinta cometa 2D FluidCursor + cápsula de fase en vivo (`Thinking...` / `Click` / `Typing` / `✓`), deslizamientos suaves hacia controles objetivo (incluidos clics directos macOS `AXPress` sin cursor), sondeo visual rápido de `28ms` y carga `0%` al ocultarse en reposo. |
| **Windows 11 MSIX y Pool `--mcp-stdio` (`#16`)** | Verificación Win32 `FindFirstFile` sin handle para etiquetas reparse de sockets `AF_UNIX` dentro de `%LOCALAPPDATA%\Temp` virtualizado por `Wcifs` en MSIX, directorios aislados por sesión de SQLite/`InputLedger` (más `--data-dir` / `DIVE_DATA_DIR`) para pools MCP concurrentes sin bloqueos junto a la GUI de Dive Makeup, y resiliencia de cola para ganchos de ratón de 1000Hz en Windows. |
| **Preset OpenCode Go y Modelos de Razonamiento (`#17`)** | Preset nativo **OpenCode Go** (`opencode.ai/inference/go/v1`) con 5 modelos (`deepseek-v4.1-flash`, `glm-5.4`, `kimi-k3.1-pro`, `minimax-m4`, `qwen3.8-flash` y modelo personalizado); cabeceras anónimas `x-opencode-session` por sesión en Classic Planner, Realtime/Custom Tutor, L1 Decision, L2 Visual Grounding, TurnJudge y pruebas de conexión; supresión de razonamiento según modelo (`thinking: {"type": "disabled"}` con respaldo automático `reasoning_effort: "low"`, limpieza de bloques `&lt;think&gt;`, presupuesto de 2048 tokens y timeout de 45s); y respaldo automático texto + controles AX Top-40 para modelos solo de texto. |
| **Recuperación de Foco, Tolerancia RGB y Trackpad en macOS (`#18`)** | Cierre inmediato de `dive-approval` antes de la RPC de recuperación de foco, resiliencia ante rebote de foco `TargetRevision` manteniendo validación estricta de instancia y límites de ventana, verificación de parche RGB `240x108` sin falsos positivos SHA-256 de 1-LSB en barra de título (con pausa de repintado de 90ms) y exclusión de micro-arrastre de trackpad solo dentro del diálogo de aprobación. |

</details>

<details>
<summary><strong>Resumen v0.7.8 (Motor Skydive 10x, FluidCursor 2D y Voz a Acción)</strong></summary>

`v0.7.8` *(integra `v0.7.7` directamente)* presenta un **motor de ejecución Skydive 10x listo para usar**, **FluidCursor con movimiento de cometa 2D y feedback visual en 0ms**, **voz a acción en tiempo real con parada por voz `<30ms` y aclaración** y **endurecimiento profundo en macOS / Windows / Linux** bajo **`MIT + NO CLAUDE License (MITNC-1.0)`**:

| Pilar | Mejoras en v0.7.8 |
| :--- | :--- |
| **Motor de Ejecución Skydive 10x** | `open_url` / `open_app` auditados por Broker (`<100ms`), micro-lotes de un turno (`actions[1..4]`), índice AX Top-40 en vivo con `element_id` exacto, `PostVerifier` multi-señal, disyuntor de bucle sin cambios, estabilización tras scroll y visión por defecto con una sola clave (`Planner.SendImage = true` en Bailian, Gemini, OpenAI, OpenRouter, SiliconFlow y GLM) con aviso genérico de consentimiento OpenRouter. |
| **FluidCursor 2D y Feedback 0ms** | Anillo de pensamiento azul hielo de 270° en `0ms` tras hablar/Enter, fusión de estela de cometa 2D por velocidad (`240–1050 px/s`), 5 cursores semánticos (`Thinking`, `Arrow`, `PressPulse`, `IBeam`, `ScrollChevron`), aviso discreto de toma de control arriba al centro (cero spam en reposo) y Windows Direct System FluidCursor experimental. |
| **Voz a Acción y Parada por Voz** | Ejecución por voz en `0ms` para Qwen Omni y OpenAI Realtime (`input_audio_transcription` + aislamiento `item_id`), parada local por voz en `<30ms` en 8 idiomas (`"停" / "stop"`), pregunta de aclaración en un turno y reanudación, respaldo Whisper local en 1 clic y cronómetro en barra de menú. |
| **Barra Unificada, Coexistencia y Microcomandos `&lt;250ms`** | Barra flotante unificada (`Invocar = Escuchar + Escribir`, teclear detiene el micrófono) con VAD local adaptativo Speak-and-Go (`~340ms` comandos cortos / `~920ms` frases), cesión instantánea de foco con botón fijo `Detener` y reapertura conservando tu prompt si falla; modo `coexist` por defecto (ignora roces accidentales del ratón mientras `Esc`, teclado, clics, arrastre, rueda y voz `"stop"` interrumpen en `&lt;15ms`; `strict` opcional en Centro de Control); clic directo `AXPress` sin cursor en macOS y pegado rápido seguro (`NSPasteboard` / Win32 conserva formatos enriquecidos y restaura texto plano); microcomandos de 0 tokens en `&lt;250ms` (scroll, `"un poco más / volver"` en 15s, abrir URL/app, atajos seguros de navegador), `"mostrar números"` (insignias `1..24` asíncronas en escritorio y Safari `AXWebArea` para `"clic 2"`) y `AI Auto` fluido en navegador (manteniendo aprobaciones físicas L3 para pagos, borrados, contraseñas y escalado entre apps/terminal). |
| **Endurecimiento Multiplataforma y MITNC-1.0** | Exclusión por app en macOS ScreenCaptureKit (`excludingApplications`), teclados no estadounidenses en macOS (`UCKeyTranslate`: AZERTY/QWERTZ/Dvorak) y causas de permisos granulares, espera de foco en doble monitor Windows, Linux puro Go Wayland (`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + Portal `RemoteDesktop` + X11 `XTEST`) y guardia física `evdev`, y migración a **`MITNC-1.0`**. |

</details>

<details>
<summary><strong>Resumen v0.7.6 (Auto-Operación IA por Defecto, Selectores y Endurecimiento)</strong></summary>

`v0.7.6` activa el **Modo Auto-Operación IA por defecto en compilaciones directas**, añade **selectores de modo en un clic en toda la interfaz**, habilita **capturas de pantalla automáticas en modo ejecución**, incorpora **accesos directos a permisos de Accesibilidad y Monitoreo de entrada en macOS** y **refuerza la seguridad de políticas**:

| Pilar | Mejoras en v0.7.6 |
| :--- | :--- |
| **Auto-Operación IA por Defecto (Directas)** | Inicia directamente en `controlled_exec` + `ApprovalTierRelaxedSafe` manteniendo los límites infranqueables de `SafetyBroker` (contraseñas, pagos, borrar/enviar, cerrar ventana, Enter en terminal, toma del ratón, parada de emergencia `Esc`); las compilaciones Mac App Store permanecen en solo lectura. |
| **Selectores de Modo en un Clic** | Insignia compacta en LiveBar y QuickInput, selector de 3 segmentos en QuickSettings (`IA Auto` / `Aprobación` / `Solo lectura`) y tarjeta `Execution Mode &amp; Safety` en el Centro de Control (persistente entre reinicios sin relajar `strict`/`standard`). |
| **Capturas Automáticas en Ejecución** | `vendor_fallback` y `config.provider.custom` envían capturas automáticamente en inferencia local loopback o con consentimiento `&lt;provider&gt;:screen` (sin interruptor redundante `Planner.SendImage`; respeta estrictamente `ax_only`). |
| **Permisos de macOS en un Clic** | Banners accionables en LiveBar, QuickInput, QuickSettings y Centro de Control abren directamente Ajustes del Sistema (`Privacy_Accessibility` / `Privacy_ListenEvent`) vía IPC con lista blanca (`dive-launcher`) y reintento instantáneo. |
| **Seguridad y Endurecimiento** | Transferencia atómica de `policyRevision` antes de `executor.Execute`, recuperación fail-closed ante configuración corrupta, `--mcp-stdio` respeta el `approval_tier` guardado, `reconcileBrokerTier` ante errores de cambio en caliente y fuente única de verdad `ClassifyRemoteAIProviderID`. |

</details>

<details>
<summary><strong>Resumen v0.7.4 (Cursor de Acción IA y Anillo Guía de 270°)</strong></summary>

`v0.7.4` presenta el **Cursor de Acción IA y Anillo Guía de 270° inspirado en el logotipo**, unificando el cursor fantasma de M1 Tutor/Skills y la retroalimentación visual en tiempo real de M1.5 con insignia de escritura sin texto plano y control de movimiento de 4 niveles en 8 idiomas:

| Pilar | Mejoras en v0.7.4 |
| :--- | :--- |
| **Cursor IA del Logo y Anillo 270°** | Cursor vectorial y anillo guía de 270° unificados para M1 Tutor/Skills y retroalimentación de ejecución en vivo M1.5. |
| **Sin Texto Plano e Insignias en 8 Idiomas** | Las acciones de escritura muestran únicamente `Escribiendo` (nunca texto plano ni secretos). Estados (`Pendiente`, `No aprobado`, `Control tuyo`) y chips de atajos en 8 idiomas. |
| **Movimiento en 4 Niveles** | Selector `Sistema` / `Completo` / `Sutil` / `Desactivado` en Centro de Control y Ajustes Rápidos, con filtrado de epoch antiguo, limpieza TTL y borrado `0ms` al detener. |

</details>

<details>
<summary><strong>Resumen v0.7.3 (Captura nativa Linux M1 y mejoras de razonamiento)</strong></summary>

`v0.7.3` añade **captura nativa de solo lectura Linux M1 (Issue #14, `purego`, `CGO_ENABLED=0`)**, **auto-inicio de micrófono en reposo en todas las plataformas** y **mejoras clave de proxy, seguridad y modelos de razonamiento** (la ejecución controlada Linux M1.5 sigue en Preview / Planificado; macOS y Windows ofrecen M1.5 completo):

| Pilar | Mejoras en v0.7.3 |
| :--- | :--- |
| **Captura nativa Linux M1 (Issue #14)** | Wayland (`org.freedesktop.portal.ScreenCast` + PipeWire + `restore_token` + bloqueo D-Bus) y X11 (`libX11`/`libXrandr` + enmascarado de ventanas propias/sensibles), 100 % `CGO_ENABLED=0`. Los paquetes conservan el sufijo `-preview`. |
| **Micrófono en reposo y proxy/actualizaciones** | Pulsar Mic en reposo inicia la sesión sin el aviso engañoso `"Sensitive Settings Changed"`; `http.ProxyFromEnvironment` en OpenAI/Custom/Doubao; detección de límite GitHub 403/429 con fallback HTML sin autenticación. |
| **Seguridad y modelos de razonamiento** | Escape/rechazo de rellenos Hangul (`U+115F`/`U+1160`/`U+3164`/`U+FFA0`); mayor `max_tokens` en `TurnJudge` (`512`/`128`) y VLM (`512`); tolerancia UTF-8 BOM; Gemini Live `mediaResolution`; `cloudflare/circl v1.6.3`. |

---

## Novedades en v0.7.2

`v0.7.2` ofrece **composición verdaderamente transparente de Isla Flotante y MiniOrb en Windows 11 (cero placa Acrylic DWM ni ghosting)**, **activación previa de `WDA_EXCLUDEFROMCAPTURE`** y **eliminación de interbloqueos AB-BA**, integrando además de `v0.7.1` la **configuración simétrica 2+2**, la **bóveda OS Keychain de 10 plataformas**, las **13 Desktop Skills en 8 idiomas** y la **aprobación aislada `460×280` sincronizada con Broker**:

| Pilar | Capacidades en v0.7.1 – v0.7.2 |
| :--- | :--- |
| **Isla Flotante 260×44 + MiniOrb 44×44** | Arrastre libre fluido y **composición verdaderamente transparente en Windows 11** (sin placa Acrylic DWM ni ghosting) y **macOS 26 Tahoe**, junto al `MiniOrb` plegable y el `IslandSheet` de `368px`. |
| **Onboarding simétrico 2+2** | Asistente de 4 pasos que presenta simétricamente **Plataformas multimodelo / Puentes CLI de solo lectura (Direct) / LLM locales de 5 backends / Claves API estándar**, con chips recomendados por rol e IDs personalizados. |
| **Bóveda OS Keychain de 10 plataformas** | Almacenamiento nativo unificado en 10 plataformas (incl. **BigModel**, **ModelScope**, **Vercel AI Gateway**, **AMD Lemonade** y **Apple oMLX**) más **puertos loopback personalizados persistentes para Ollama / LM Studio**. |
| **13 Desktop Skills oficiales (8 idiomas UI)** | Las 13 guías visuales oficiales se muestran en **8 idiomas de interfaz** conservando definiciones **`SKILL.md` canónicas en inglés** y **aislamiento estricto de procedencia oficial**. |
| **Seguridad y estabilidad** | Aprobación aislada **`460×280` en esquina segura** sincronizada con Broker (`MsgApprovalWindowBounds`), **activación pre-probe de `WDA_EXCLUDEFROMCAPTURE` en Windows**, **eliminación de interbloqueo AB-BA**, **piso de privacidad UAC en 8 idiomas y Polkit**, **`RedactUserHomePath` sin regex** y licencia estándar **`Apache-2.0` `LICENSE`**. |

</details>

<details>
<summary><strong>Base v0.7.0 (Isla Flotante, registro de 10 plataformas e Issues #11 y #12)</strong></summary>

`v0.7.0` rediseña la experiencia diaria de escritorio con la **Isla Flotante (`260×44` LiveBar + `368px` IslandSheet + 8 filas de ajustes rápidos)**, **Onboarding cinematográfico de 4 pasos con configuración 1+3 de IA**, **registro unificado de claves de 10 plataformas y puentes de suscripción CLI de solo lectura**, **mascota con RMS de audio en tiempo real y animaciones de overlay**, y **localización en 8 idiomas + fiabilidad de pantallas en macOS (Issues #11 y #12)**:

| Pilar | Capacidades en v0.7.0 |
| :--- | :--- |
| **Isla Flotante y 8 filas de ajustes rápidos** | **`260×44` LiveBar flotante sin robo de foco** (se colapsa a un mini-orbe `44×44`, se ajusta suavemente a los bordes y se oculta al expandir `IslandSheet` sin solapamiento doble) junto a un **`IslandSheet` translúcido de `368px`** enfocable y de altura dinámica, **panel de ajustes rápidos de 8 filas** de aplicación instantánea (`Your AI`, `Desktop Skills`, `Voice & Sound`, `Safety`, `Access`, `Shortcut`, `Show in / Open at login`, `More` con `Custom Instructions` y `What you can say`), **13 comandos locales M1 seguros de `0ms`** (EN/ZH) y menú nativo de bandeja deduplicado. |
| **Onboarding de 4 pasos y selector 1+3 de IA** | Asistente lineal **`720×596` Deep-Dive Gauge**: `Bienvenida` (vista previa simulada y sandbox offline en 3s) → `Permisos` (mostrar en Finder y modo solo texto) → `Elige tu IA` 1+3 (tarjeta destacada por idioma: Alibaba Cloud Bailian para ZH / Google Gemini 4 Live para EN+, descarga local en segundo plano, **registro de API Keys de 10 plataformas** y **puentes CLI sin clave**) → `Práctica` y atajo unificado `CmdOrCtrl+Shift+Space`. |
| **Registro de 10 plataformas y puentes CLI (`!mas && !msstore`)** | Registro transaccional unificado de **10 plataformas** (`Bailian/DashScope`, `Google Gemini`, `OpenAI`, `Volcengine Doubao` con separación clara de doble clave, `DeepSeek`, `Zhipu BigModel`, `ModelScope`, `OpenRouter`, `Vercel AI Gateway` y `Custom/LAN` con `AllowLANPlaintextHTTP` opt-in excluyendo IPv6 IMDS). Puentes **CLI de solo lectura** fuera de proceso en `cmd/dive-runtime` (`Codex App-Server`, `OpenCode ACP`, `Claude Code`, `Pi RPC` y puentes ACP Tier-2), aislados tras `MsgCLIBridge` (solo `RoleUI`) y excluidos de Mac App Store (`-tags=mygo_appstore,mas`) y Microsoft Store (`-tags=msstore`) (Gate 7: cero `os/exec`). |
| **RMS de audio en tiempo real, earcons y movimiento** | Derivación atómica lock-free del RMS de audio para una **mascota expresiva de 9 estados y onda en vivo**; earcons anti-eco (`PlayCueFloat32`) tras `EchoGate`; tokens verificados **WCAG AA (`>= 4.5:1`)** con radios/vibrancia nativos; **máscara Spotlight inversa** clic-a-través, anotaciones progresivas de doble trazo, insignias adaptativas (`1/2/3`), **cursor fantasma + ondas de clic** y control `Esc` en dos etapas. |
| **Seguridad, 8 idiomas y corrección macOS (Issues #11 y #12)** | `cmd/dive-approval` endurecido con escape acotado en un único punto para caracteres de control/bidi/`U+2028`/`U+2029`, truncado fail-closed, armado exclusivo en `OnShow` y **localización completa en 8 idiomas**. **Issue #11**: las respuestas predeterminadas del tutor siguen ahora el idioma del sistema/UI (`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`) en Onboarding, Ajustes rápidos, bandeja y `dive-approval`. **Issue #12**: elimina entradas fantasma `CGDirectDisplayID` desconectadas al alternar/guardar (con aviso transparente), corrige `ShareFollowActive`, reemplaza descartes silenciosos de ScreenCaptureKit por diagnósticos accionables y mejora `--doctor` para informar IDs exactos de pantallas autorizadas/faltantes. |

</details>

<details>
<summary><strong>Aspectos destacados de v0.6.0 (Ecosistema Desktop Skills, firma Ed25519 y dual-store)</strong></summary>

`v0.6.0` lanzó el **ecosistema de Desktop Skills** en **[`dive.makeup/es/skills`](https://dive.makeup/es/skills)** — **13 paquetes oficiales Apache-2.0 de solo lectura (`guide_only` / `L0`) y cero scripts** con **firma criptográfica offline Ed25519**, compatibilidad **`agentskills.io` `SKILL.md`** y **Record a Skill** interactivo — junto con el **cumplimiento y empaquetado listo para Mac App Store y Microsoft Store**:

| Pilar | Capacidades en v0.6.0 |
| :--- | :--- |
| **Ecosistema Desktop Skills ([`dive.makeup/es/skills`](https://dive.makeup/es/skills))** | **13 guías visuales oficiales Apache-2.0, solo lectura (`guide_only` / `L0`) y sin scripts** (6 Starter integradas + 7 del catálogo comunitario) para **Adobe Photoshop, Figma, Blender, DaVinci Resolve, OBS Studio, VS Code, Docker Desktop, GitHub Desktop, Proxmox VE, Cloudflare Dashboard, WordPress, Microsoft Excel y Finder / Explorador**, con **catálogo web interactivo en 8 idiomas** y páginas de detalle. |
| **Firma offline Ed25519 e integridad** | Cada publicación se verifica sin conexión mediante **firma Ed25519** (`release.json.sig`), anti-rollback monotónico **`release_seq`**, lista de revocación y **verificación SHA-256 en memoria** antes de instalar. |
| **`SKILL.md`, Record a Skill y navegación bidireccional** | Fallback compatible con **`agentskills.io` `SKILL.md`**, captura interactiva **Record a Skill** con aprobación ligada a hash, y **navegación bidireccional (`Anterior` / `Siguiente` / `Omitir`) + vista previa Dry-Run** en el Centro de Control y LiveBar. |
| **Cumplimiento dual-store y consentimiento IA** | Puerta explícita de **consentimiento para compartir datos con IA en la nube de terceros** con revocación en un clic (sesiones locales y sandboxes exentos), respaldada por la **[Política de privacidad](https://dive.makeup/privacy)** sin telemetría y el **[Centro de soporte](https://dive.makeup/support)**. |
| **Empaquetado de tienda por canal aislado** | Etiquetas de compilación separadas: **`-tags=mygo_appstore,mas`** (Mac App Store con **compuerta 0-SPI**) y **`-tags=msstore`** (Microsoft Store con manifiesto **PerMonitorV2 DPI** y pipeline verificado **WACK 24/24**). |

</details>

<details>
<summary><strong>Aspectos destacados de v0.5.0 – v0.5.3 (Motor local de 5 backends, Zoom 2× y endurecimiento SO)</strong></summary>

`v0.5.3` amplía el motor local unificado a **5 backends (`Integrado | Ollama | LM Studio | AMD Lemonade | Apple oMLX`)** en modelo principal, Decisión L1, Grounding L2, Planificador L3 y Voz STT/TTS, añade **grounding con zoom 2× e inspección de solo lectura `inspect_roi` / `inspect_region`**, refuerza la **seguridad del SO, detección de pantalla bloqueada, rutas Unicode en Windows y anonimización de rutas personales**, e incorpora **reconciliación transaccional de herramientas en Qwen, confirmación opcional de frases cortas y claves KV-cache en hosts oficiales**:

| Pilar | Capacidades en v0.5.0 – v0.5.3 |
| :--- | :--- |
| **Motor local de 5 backends: AMD Lemonade y Apple oMLX (`v0.5.3`)** | **`Integrado | Ollama | LM Studio | Lemonade (:13305, fallback automático /v1 -> /api/v1) | oMLX (:8000)`** unificado en todos los roles + presets Lemonade Whisper/Kokoro y OpenAI TTS, con ranuras aisladas por puerto en el llavero del SO y monitoreo periódico `catalog-verify.yml`. |
| **Seguridad SO, Zoom 2× y endurecimiento de voz (`v0.5.3`)** | macOS `primary+tab -> ctrl+tab`, `cmd/alt+tab` con piso L3 + `NeedsHand`, resolución autoritativa de scroll sin coordenadas previa a aprobación, frescura estricta post-aprobación, detección fail-closed de bloqueo/salvapantallas en 3 estados (protegida por AST), filtro de parpadeo de cursor, rutas cortas Unicode en Windows y anonimización de rutas personales; zoom bilineal 2× (protección contra bombas de descompresión y áreas sensibles), `inspect_roi` / `inspect_region` con reproyección determinista; cero prompts sintéticos en STT vacío, confirmación opcional de frases cortas (exención de palabras de parada en 8 idiomas), reconciliación Qwen y evasión visual multimonitor de LiveBar. |
| **Motor local unificado, descargas CDN endurecidas y UI limpia (`v0.5.2`)** | Motor local unificado en modelo principal y L1/L2/L3 con aislamiento estricto de credenciales loopback; lista blanca CDN HTTPS/443 endurecida, verificación SHA-256 al iniciar y códigos cerrados `local_llm_err:*` sin fuga de URLs firmadas; catálogo verificado único, chips de altura uniforme y tarjetas de pantalla 16:10. |
| **Doubao Realtime y Responses API** | Proveedor nativo **`Doubao-Seed-Realtime-1.0`** JSON V3 (claves aisladas de Volcengine Ark + avisos de silencio) y soporte completo de **OpenAI `/v1/responses`** con `store: false`. |
| **Motor Voice UX Full-Duplex** | `MicArbiter` unificado + captura Hands-Free, ahorro en 2 niveles (suspensión suave 60s + Pre-roll 400ms / desconexión 10m), `CorrelatedEchoFilter` opt-in, `TurnJudge` de 4 estados, `SessionLedger` sin texto libre + `PoliteScheduler` y `--replay-turns` offline. |
| **Estudio Master-Detail** | Distinción clara entre el modelo principal obligatorio y roles opcionales (L1 / L2 / L3 / Voz / Motor local / Claves), modelos personalizados en cada rol y guía de tiers gratuitos. |
| **Motor LLM local integrado** | Gestión de ciclo de vida de `llama-server` con token `0600` ligado al puerto y reaper pipe-EOF en macOS; disponible en paquete **Thin** (ligero) o **Bundled** (modelo local preincluido). |
| **Claves estables y pulido OS** | Persistencia fiable de API Keys entre reinicios, grounder L2 VLM compatible con OpenAI, ventanas capturables por defecto en macOS (con modo sigilo opcional) e iconos nativos multi-resolución en Windows. |
| **Seguridad en profundidad (S01–S32)** | Límite duro ineludible **`window_close`**, normalización de atajos en frontera confiable, verificación de estabilidad `VerifyTargetPatchStable` (`<=150ms`) y zona muerta opcional de micro-temblor (`<=24px`). |
| **8 idiomas nativos** | Interfaz completa en 8 idiomas incluido español con detección automática del idioma del sistema y `ui.ShortcutRecorder` nativo. |
| **Política de firma de código** | **[Política de firma de código](docs/CODE_SIGNING_POLICY.md)** publicada; las versiones de macOS se firman con Apple Developer ID y se notarizan oficialmente. Dado que `MITNC-1.0` es source-available (no aprobada por OSI), la futura firma en Windows usará un certificado Authenticode comercial/organizacional o la firma de Microsoft Store. |

</details>

---

## Cómo funciona

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="Flujo seguro en cuatro pasos: Observar en privado, Guiar visualmente, Aprobar escrituras, Retomar el control al instante" />
</p>

- **Cero autocontaminación**: Excluye su propia LiveBar y ventanas de anotación mediante `SCContentFilter` (macOS), `WDA_EXCLUDEFROMCAPTURE` (Windows) y Portal/X11 (Linux), con detección automática de autocontaminación.
- **Límites estrictos de privacidad**: Pausa o enmascara automáticamente ante gestores de contraseñas, diálogos de autenticación, SecureInput, pantalla de bloqueo o terminales protegidos; **Private Mode** restringe la captura a un único PID autorizado.
- **Sandboxes offline y Replay GPU**: 3 espacios de práctica sin clave API ni red, junto con reproducción paso a paso en GPU nativa.

---

## Descargas y plataformas compatibles

Descarga los instaladores precompilados (Thin y Bundled) en **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)**:

| Plataforma | Arquitecturas | Paquetes | Estado |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **Totalmente nativo** — ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap, AX opcional; firma Developer ID y notarización Apple |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **Totalmente nativo** — DXGI Desktop Duplication, mapeo HDR LUT, exclusión `WDA`, `SendInput`, Win32 UIA y hooks de bajo nivel |
| **Linux (Wayland &amp; X11)** | `amd64`, `arm64` | `-preview.deb`, `-preview.rpm`, `-preview.pkg.tar.zst`, `-preview.tar.gz`, AUR `divemakeup-bin` / `divemakeup` | **M1 solo lectura + Preview M1.5 nativo Wayland/X11 (`CGO_ENABLED=0` `purego`)** — Wayland (Portal/PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + Portal `RemoteDesktop`) y X11 (`libX11`/`libXrandr`/`XTEST`), guardia física `evdev`, geometría wlroots 8 transformaciones, IPC `SO_PEERCRED`, MCP 2.0. Arch Linux: `sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` o `yay -S divemakeup-bin`. |

---

## Inicio rápido

### 1. Compilar y ejecutar localmente

Requiere **Go 1.27.5** (`GOTOOLCHAIN=local`). Inicia siempre mediante `dive-launcher` (modo M1 de solo lectura por defecto):

```bash
go build -o bin/ ./cmd/...
./bin/dive-launcher --lang es
```

### 2. Diagnóstico, benchmarks, evaluación offline y MCP

```bash
./bin/dive-launcher --doctor --json
./bin/dive-launcher --bench --json
./bin/dive-launcher --eval
./bin/dive-launcher --print-mcp-config --mcp-host antigravity
```

<details>
<summary><strong>Puertas de desarrollo, auditoría de licencias y empaquetado local</strong></summary>

```bash
./scripts/check_gates.sh
./scripts/check_third_party_licenses.sh
VERSION=0.7.12 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## Arquitectura y aislamiento

Dive Makeup separa estrictamente su interfaz GPU MyGo de un **núcleo Go puro Zero-MyGo** (`CGO_ENABLED=0` en los 6 objetivos: `darwin/windows/linux` × `amd64/arm64`).

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Arquitectura multiproceso de defensa en profundidad de Dive Makeup" />
</p>

| Binario | Responsabilidad | Puerta de aislamiento |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | Punto de entrada unificado, orquestador de modos, motor LLM local y diagnósticos | Zero-MyGo (Gate 1), sin Broker/Executor/Store/SQLite (Gate 2e) |
| `cmd/dive` | UI GPU nativa de solo lectura, Onboarding, Estudio de modelos, LiveBar, Pizarra, Replay | Lista permitida ADR-0002/0004, AST Gates 2b–2d, cero escritura/IPC directo |
| `cmd/dive-broker` | Único `SafetyBroker`, IPC AF_UNIX autenticado por OS + HMAC-SHA256, ejecutor OS, SQLite WAL | Zero-MyGo (Gate 1), monitor de toma de control fail-closed |
| `cmd/dive-approval` | Ventana de aprobación aislada mínima (lectura hasta el final + clic armado 350ms) | Sin DSL/UI/`uiclient`/Broker/Executor/Store (Gate 3) |
| `cmd/dive-supervisor` | Vigilante del Broker y liberador de teclas/botones `InputLedger` ante fallos | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | Proponente dual (Tiempo real + Planificador clásico, L0–L3, AX/SoM/VLM) | Zero-MyGo (Gate 1), sin Broker/Executor/Store (Gate 2e) |
| `cmd/dive-mcp` | Servidor oficial Go MCP SDK (`stdio` + HTTP/SSE local) con Observe-First y parada `<15ms` | Zero-MyGo (Gate 1), stdout JSON-RPC puro |

---

## QA, Fuzzing y E2E en SO real

```bash
make fuzz FUZZ_TIME=10s
make bench
make visual-offline
```

Para la verificación automatizada en escritorios reales, consulta **[`qa/README.md`](qa/README.md)**.

---

## Hoja de ruta

| Hito | Estado | Enfoque |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | Publicado | Aislamiento multiproceso (`ADR-0001`–`0006`), M1 solo lectura y M1.5 `SafetyBroker`, estudio de 4 niveles, motor local de 5 backends, Doubao/Responses, MCP 2.0, Linux M4 y S01–S32 |
| **`v0.6.0`** | Publicado | **Ecosistema Desktop Skills** (`dive.makeup/es/skills`, 13 paquetes visuales Apache-2.0 firmados, `SKILL.md`, Record a Skill) y **cumplimiento / empaquetado dual-store** (consentimiento IA, MAS 0-SPI y MS Store WACK 24/24) |
| **`v0.7.0`** | Publicado | **Isla Flotante (`260×44` + `368px` IslandSheet) y 8 filas de ajustes rápidos**, Onboarding de 4 pasos y 1+3 IA, registro de 10 plataformas, puentes CLI de solo lectura (`!mas && !msstore`), mascota RMS y movimiento overlay, `dive-approval` en 8 idiomas y **Issues #11 y #12** |
| **`v0.7.1` – `v0.7.2`** | Publicado | **Isla Flotante y `44×44` MiniOrb verdaderamente transparentes en Windows 11**, **configuración simétrica 2+2**, **bóveda OS Keychain de 10 plataformas** + puertos loopback persistentes, **13 Desktop Skills (8 idiomas UI)**, aprobación `460×280` sincronizada (`MsgApprovalWindowBounds`), `WDA_EXCLUDEFROMCAPTURE` pre-probe, eliminación de deadlock AB-BA, piso UAC/Polkit 8 idiomas, `RedactUserHomePath` sin regex y `LICENSE` `Apache-2.0` estándar |
| **`v0.7.3`** | Publicado | **Captura nativa Linux M1 de solo lectura (Issue #14, Wayland Portal/PipeWire + X11 `purego`, `CGO_ENABLED=0`; M1.5 Preview/Planificado)**, auto-inicio Mic en reposo, `ProxyFromEnvironment`, endurecimiento Hangul filler, `max_tokens` para razonamiento, tolerancia UTF-8 BOM, Gemini Live `mediaResolution`, fallback GitHub 403/429 y `cloudflare/circl v1.6.3` |
| **`v0.7.4`** | Publicado | **Cursor de Acción IA y Anillo Guía de 270°** (cursor fantasma M1 + feedback en vivo M1.5), insignia `Escribiendo` sin texto plano, movimiento en 4 niveles e insignias en 8 idiomas |
| **`v0.7.5`** | Publicado | **Ejecución Controlada LiveBar E2E** (`dive-runtime -stdin-bootstrap` + continuación `MsgActionResult` + fallback Chat/VL), **Qwen3.8-Omni-Flash-Realtime** (`tools` anidado + `ApplyResultCh` + anti-alucinación), `LocalLLMManager.CancelDownload`, sandboxes offline en 8 idiomas (sin offset 25px), LiveBar/QuickInput transparentes en macOS y píldora de modo clicable |
| **`v0.7.6`** | Publicado | **Auto-Operación IA por defecto en compilaciones directas** (`controlled_exec` + `ApprovalTierRelaxedSafe`; límites `SafetyBroker`; MAS solo lectura), **selectores de modo en un clic** (LiveBar/QuickInput, QuickSettings 3 segmentos, Centro de Control), **capturas automáticas en ejecución** (loopback o `&lt;provider&gt;:screen`; respeta `ax_only`), **permisos de macOS en un clic** (IPC con lista blanca + reintento inmediato) y **endurecimiento `policyRevision` atómico / config fail-closed / `--mcp-stdio` tier / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID`** |
| **`v0.7.8`** | Publicado | **Motor Skydive 10x** (`open_url`/`open_app` `<100ms`, lotes `actions[1..4]`, AX Top-40 `element_id`, `PostVerifier`, disyuntor de bucle, visión por defecto), **FluidCursor cometa 2D** (anillo 270° `0ms`, estela `240–1050 px/s`, 5 formas, aviso discreto, Windows Direct System FluidCursor experimental), **Voz a Acción** (Qwen Omni/OpenAI Realtime `0ms`, parada por voz `<30ms` en 8 idiomas, aclaración/reanudación, Whisper local, cronómetro), **Endurecimiento multiplataforma** (macOS `excludingApplications`, `UCKeyTranslate` AZERTY/QWERTZ/Dvorak, doble monitor Windows, Linux puro Go Wayland/X11 + `evdev`) y **`MITNC-1.0`** *(integra `v0.7.7`)* |
| **`v0.7.9`** | Publicado | **Seguridad Operativa de 4 Modos** (`Full Auto` para VMs con guardia física de puntero, `AI Auto` sin fricción, selectores integrados en Barra Flotante y `dive-approval`, 8 idiomas), **Cursor IA de 60fps** (flecha + cometa 2D + cápsula de fase, sondeo `28ms`, `0%` en reposo), **Windows 11 MSIX y Pool `--mcp-stdio` (`#16`)** (`FindFirstFile` reparse-tag, directorios SQLite/`InputLedger` por sesión + `--data-dir`/`DIVE_DATA_DIR`, cola de hook 1000Hz), **Preset OpenCode Go y Modelos de Razonamiento (`#17`)** (`opencode.ai/inference/go/v1`, 5 presets + modelo personalizado, `x-opencode-session` anónimo, supresión de razonamiento y limpieza `&lt;think&gt;`, 2048 tokens / 45s, respaldo texto + AX Top-40) y **Recuperación de Foco, Tolerancia RGB y Trackpad en macOS (`#18`)** (cierre previo a RPC, resiliencia `TargetRevision`, parche RGB `240x108` con pausa 90ms, exclusión micro-arrastre en diálogo) |
| **`v0.7.10`** | Publicado | **Guardia de Voz Full-Duplex de 4 Piezas** (filtrado, atenuación `0.15`, avisos honestos y onset guard), **Verificación de Scroll de 9 Líneas y 120ms** (detección de scrolls invertidos/sin efecto), **Bloqueo `One window only` y Autodiagnóstico de 5 Filas** (`ipc.MsgSetWindowLock`, `locked_app_label` saneado), **Escritura por Bloques y Cesión UAC `GetWindowBand`** (`DispatchedRunes`, anti-reproducción), **MCP Observe-First (`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`), Cooldown, HUD de Coste y OpenAI `Priority`** y **Voz Offline `SenseVoice-Small int8` (~166 MB)** (`sherpa-onnx` `v2.0.4`, builds Direct) |
| **`v0.7.11`** | Publicado | **Renovación de voz y reconexión** (híbrido Tap `&lt;300ms`/Hold `&gt;=300ms`, `[🎤]` azul persistente, feedback de 3 etapas, cierre silencioso de WebSockets y auto-reconexión, sincronización de borrador, fallback Bailian/Qwen y `IssueCaptureTransientBusy`) y **fiabilidad navegador/macOS (`#18`)** (alias HTTP+CLI Bridge y micro-lotes atómicos, reintento `ErrObservationChanged`, filtro Organizador Visual + `"desktop"` + `Bounds`, `AXFrontmost` y `LDMGlobalEnabled`, re-muestreo de clic a `220ms`) |
| **`v0.7.12`** | **Publicado (Actual)** | **Enrutamiento `open_url` en 3 capas** (`Action.App` explícito, herencia verificada `1 A` + `LastOpenedBrowser`, micro-comandos compuestos anclados), **bloqueo URL en `windowLock` y arranque confiable** (URL sin comillas, macOS `-b &lt;BundleID&gt;`, Windows `HKLM`/sistema, Linux asíncrono), **macOS `proc_pidpath` inmune al idioma**, **reintento adaptativo HTTP `413`** y **workflows nativos `node24` + Gate 0** |
| **`v0.8` – `v0.9`** | Planificado | Memoria cifrada de contexto por tarea, **`Dive Runtime`** SDK headless en Go para agentes y **`Dive Benchmark`** suite pública reproducible |
| **`v1.0`** | Planificado | Certificación multiplataforma estable, auditoría externa de seguridad y distribución completa en tiendas y gestores de paquetes |

---

## Registros de diseño y cumplimiento

Dive Makeup es una implementación **100 % Clean-Room** bajo la licencia **MIT + NO CLAUDE (`MITNC-1.0` / `LicenseRef-MITNC-1.0`, source-available)** — permisos de estilo MIT para todos excepto Anthropic, PBC y sus afiliados, rastreadores automatizados y pipelines de entrenamiento — sin código ni recursos AGPL, GPL, sin licencia o propietarios. Las versiones históricas **`v0.2.0`–`v0.7.6`** permanecen bajo su licencia original **Apache-2.0**; las dependencias de terceros conservan sus propias licencias en [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).

- [Catálogo Desktop Skills (`dive.makeup/es/skills`)](https://dive.makeup/es/skills)
- [Política de privacidad (`dive.makeup/privacy`)](https://dive.makeup/privacy)
- [Centro de soporte (`dive.makeup/support`)](https://dive.makeup/support)
- [Especificación de diseño Glacier Ceramic &amp; Liquid Glass](docs/DESIGN.md)
- [Hoja de ruta del producto (`v0.7.12` – `v1.0`)](docs/ROADMAP.md)
- [ADR-0001: Línea base de arquitectura](docs/adr/0001-architecture-baseline.md)
- [ADR-0002: Límites de solo lectura M1](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: Ejecución controlada M1.5 y SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: Lanzador unificado e IPC RoleUI](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005: Límites opcionales de accesibilidad M1.5](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006: Frontera de confianza del puente CLI opt-in](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Procedencia Clean-Room y cumplimiento](docs/CLEANROOM.md)
- [Política de firma de código](docs/CODE_SIGNING_POLICY.md)
- [Borrador de divulgación Microsoft Store 7.20](docs/compliance/ms-store-7.20-draft.md)
- [Licencia MIT + NO CLAUDE (MITNC-1.0)](LICENSE)

> **Aviso de marcas e independencia**: *Skydive* y *ChatGPT* son productos/marcas comerciales de OpenAI. **Dive Makeup** es una alternativa source-available independiente `MITNC-1.0` clean-room a Skydive y no está afiliada, patrocinada ni respaldada por OpenAI.
