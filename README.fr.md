<div align="center">

<p>
  <a href="./README.md">English</a> · <a href="./README.zh-CN.md">简体中文</a> · <a href="./README.zh-TW.md">繁體中文</a> · <a href="./README.ja.md">日本語</a> · <a href="./README.ko.md">한국어</a> · <a href="./README.de.md">Deutsch</a> · <a href="./README.es.md">Español</a> · <strong>Français</strong>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — Alternative source-available multiplateforme à Skydive, tuteur visuel de bureau en temps réel et compagnon AI Computer Use contrôlable en 100 % Go et MyGo Native GPU" />
</p>

<p>
  <strong>Alternative source-available et multiplateforme à Skydive</strong> — un tuteur visuel de bureau en temps réel et compagnon AI Computer Use maîtrisable, conçu 100 % en Go pur + MyGo Native GPU pour macOS 14+, Windows 10/11 et Linux (Wayland &amp; X11).
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/Website-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="Site web dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="Dernière version" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="Statut CI" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/Mode%20par%20d%C3%A9faut-M1%20Lecture%20seule-059669?style=flat&labelColor=ECFDF5" alt="M1 Lecture seule" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#vous-cherchez-une-alternative-source-available-à-skydive">Alternative à Skydive</a> ·
  <a href="#captures-décran">Captures</a> ·
  <a href="#nouveautés-de-la-v0712">Nouveautés v0.7.12</a> ·
  <a href="https://dive.makeup/fr/skills">Catalogue de Skills</a> ·
  <a href="#téléchargements-et-plateformes-prises-en-charge">Téléchargements</a> ·
  <a href="#démarrage-rapide">Démarrage rapide</a> ·
  <a href="#architecture-et-isolation">Architecture</a> ·
  <a href="#qa-fuzzing-et-e2e-sur-os-réel">QA &amp; Vérification</a> ·
  <a href="#feuille-de-route">Feuille de route</a> ·
  <a href="#dossiers-de-conception-et-conformité">Conformité</a>
</p>

</div>

---

> [!WARNING]
> **Avis de domaine officiel et sécurité**
>
> **[https://dive.makeup](https://dive.makeup)** est le **SEUL** site officiel de Dive Makeup, et **[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** est le **SEUL** dépôt officiel et canal de publication.
>
> Les domaines similaires tels que `divemakeup.cn`, `divemakeup.com` ou tout autre domaine imitant le nom du projet ne sont **PAS** affiliés à Dive Makeup et peuvent contenir des logiciels malveillants, des installateurs modifiés ou des escroqueries. Téléchargez les binaires uniquement depuis [GitHub Releases](https://github.com/web-casa/divemakeup/releases) ou [https://dive.makeup](https://dive.makeup) et vérifiez `SHA256SUMS.txt`.

## Vous cherchez une alternative source-available à Skydive ?

Si vous appréciez l'annotation d'écran en direct et le guidage vocal initiés par **OpenAI Skydive**, mais que vous avez besoin de **Windows 10/11 et Linux**, de la **compatibilité macOS 14+**, d'une **auditabilité du code source** ou de **vos propres clés API (BYOK) et d'un tutorat local à 0 €**, **Dive Makeup** a été conçu from scratch en clean-room exactement pour cela :

| Dimension | OpenAI Skydive (Propriétaire) | Dive Makeup v0.7.12 (Alternative Source-Available) |
| :--- | :--- | :--- |
| **Systèmes supportés** | macOS 26+ uniquement au lancement | **macOS 14+ (`arm64`/`amd64`)**, **Windows 10/11 (`amd64`/`arm64`)**, **Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **Licence &amp; Runtime** | Compagnon fermé intégré à ChatGPT | **100 % Clean-Room MITNC-1.0** (`LicenseRef-MITNC-1.0`, source-available) Go pur + MyGo `v1.0.0-beta.14` Native GPU (~30 Mo RSS, zéro Electron/WebView) |
| **Modèles &amp; Coûts** | Verrouillé sur ChatGPT Pro / Business Premium | **Studio de modèles Master-Detail + moteur local 5 backends** — Temps réel (Qwen Omni, Gemini Live, OpenAI `gpt-realtime-2.1`, Doubao, Custom), Décision L1, Grounding L2 (AX/UIA + SoM + VLM), Planificateur L3, Intégré / Ollama / LM Studio / Lemonade / oMLX |
| **Desktop Skills** | Workflows propriétaires | **13 Skills visuels officiels signés** ([`dive.makeup/fr/skills`](https://dive.makeup/fr/skills)) — MITNC-1.0 (auparavant Apache-2.0 dans `v0.6.0`–`v0.7.6`), lecture seule (`guide_only` / `L0`), zéro script, signature Ed25519 hors ligne, compatibilité `agentskills.io` `SKILL.md` &amp; **Record a Skill** |
| **Permissions par défaut** | Automatisation bureau à privilèges élevés | **M1 Lecture seule par défaut** (aucun paquet d'écriture OS lié ; M1.5 opt-in ; porte de consentement IA cloud ; matrice **S01–S32**) |
| **Interopérabilité Agent** | Runtime fermé | **MCP 2.0 (`stdio` + HTTP/SSE local)** avec garde Observe-First, arrêt préemptif `<15ms`, annulation LIFO `ActionJournal` et SQLite WAL VFS |

---

## Captures d'écran

Toutes les captures ci-dessous proviennent directement de Dive Makeup `v0.7.12` exécuté nativement sur macOS (2× Retina CoreText) et Windows 11 24H2 (Direct3D 11).

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/macos-real-desktop.png" width="100%" alt="LiveBar flottante Dive Makeup sur bureau macOS réel" />
      <br /><sub><strong>macOS réel (2× Retina)</strong> — Barre de menus native + LiveBar flottante &amp; Centre de contrôle</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/windows-real-desktop.png" width="100%" alt="Dive Makeup LiveBar et Onboarding sur bureau Windows 11 24H2 réel" />
      <br /><sub><strong>Windows 11 24H2 réel (D3D11)</strong> — Île Flottante véritablement transparente + Onboarding minimal</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/onboarding-models.png" width="100%" alt="Configuration symétrique des modèles 2+2" />
      <br /><sub><strong>Configuration symétrique 2+2 (NOUVEAU)</strong> — Plateformes IA multi-modèles, ponts CLI lecture seule, LLM locaux 5 backends &amp; clés API</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/skills-practice.png" width="100%" alt="Desktop Skills et pratique en 8 langues" />
      <br /><sub><strong>Desktop Skills &amp; Pratique (NOUVEAU)</strong> — 13 Skills visuels officiels signés en 8 langues UI + Record a Skill</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-cli-bridge.png" width="100%" alt="Panneau de pont d'abonnement CLI lecture seule" />
      <br /><sub><strong>Pont d'abonnement CLI (NOUVEAU)</strong> — Codex, OpenCode, Claude Code, Pi &amp; Tier-2 vérifiés en lecture seule (builds Direct)</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-models.png" width="100%" alt="Centre de contrôle des modèles et profils" />
      <br /><sub><strong>Studio Modèles Master-Detail (Modèle principal)</strong> — Qwen3.8 Omni, Gemini 4 Live, OpenAI Realtime, Doubao-Seed-Realtime-1.0 et Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-decision.png" width="100%" alt="Routage des rôles L1, L2 et L3" />
      <br /><sub><strong>Routage par rôle (L1 / L2 / L3)</strong> — Attribution indépendante pour Décision, Grounding visuel, Planificateur &amp; Voix</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-local-engine.png" width="100%" alt="Moteur local 5 backends Dive Makeup (Intégré, Ollama, LM Studio, Lemonade, oMLX)" />
      <br /><sub><strong>Moteur local 5 backends</strong> — <code>llama-server</code> géré (Thin et Bundled) + Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-grounding.png" width="100%" alt="Coffre-fort de clés API sur 10 plateformes dans le trousseau système" />
      <br /><sub><strong>Coffre OS Keychain 10 plateformes</strong> — Stockage unifié dans le trousseau OS avec tests de connexion par fournisseur</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-permissions.png" width="100%" alt="Cartes de permissions multi-écrans" />
      <br /><sub><strong>Écran &amp; Permissions</strong> — Autorisation explicite écran par écran via des cartes visuelles</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/isolated-approval.png" width="100%" alt="Fenêtre d'approbation isolée M1.5 460×280 en coin sûr" />
      <br /><sub><strong>Approbation isolée 460×280</strong> — Synchronisée Broker via <code>MsgApprovalWindowBounds</code> + clic souris armé 350ms</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/replay-timeline.png" width="100%" alt="Chronologie Replay GPU native" />
      <br /><sub><strong>Chronologie Replay GPU native</strong> — Relecture d'audit expurgée étape par étape avec projection des annotations</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>Plus d'écrans 2× Retina (Accueil, bacs à sable, confidentialité &amp; réglages généraux)</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/onboarding-welcome.png" width="100%" alt="Assistant de bienvenue Dive Makeup" />
      <br /><sub><strong>Onboarding sans friction</strong> — Présentation M1 lecture seule &amp; accès immédiat aux bacs à sable hors ligne</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/onboarding-practice.png" width="100%" alt="Bacs à sable hors-ligne intégrés Dive Makeup" />
      <br /><sub><strong>3 bacs à sable hors-ligne intégrés</strong> — Testez immédiatement le guidage visuel sans clé API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-privacy.png" width="100%" alt="Garde-fous de confidentialité et de budget" />
      <br /><sub><strong>Confidentialité &amp; Budget</strong> — Pause automatique sur gestionnaires de mots de passe, Private Mode &amp; plafonds</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/fr/control-center-general.png" width="100%" alt="Réglages généraux (8 langues, thème, position LiveBar &amp; raccourcis)" />
      <br /><sub><strong>Général</strong> — 8 langues UI, thème clair/sombre/système, position LiveBar &amp; raccourcis globaux</sub>
    </td>
  </tr>
</table>

</details>

---

## Nouveautés de la v0.7.12

`v0.7.12` apporte le **routage `open_url` en 3 couches ciblant le navigateur**, le **verrouillage URL `One window only`**, la **détection de fenêtre macOS indépendante de la langue (`proc_pidpath`)**, la **reprise adaptative HTTP `413`** et les **pipelines CI/Release natifs `node24`**, dans la continuité de `v0.7.11` :

| Pilier | Apports v0.7.12 |
| :--- | :--- |
| **Routage `open_url` en 3 couches** | Nouveau `domain.Action.App` (limité à `ActionOpenURL`) sur Planner (HTTP + CLI Bridge), MCP `divemakeup_propose_action` et micro-commandes 0-Token ; héritage vérifié sous verrou du navigateur au premier plan (`1 A`) + mémoire `LastOpenedBrowser` (`CheckpointState`) et micro-commandes composées ancrées `^...$` refusant les suites multi-étapes. |
| **Verrou `One window only` &amp; lancement de confiance** | Bloque `ActionOpenURL` sous `windowLock` (`ErrWindowLockActionOutsideScope`) ; `ValidateOpenURLTarget` refuse `"` et `\` bruts (préserve `%22`) ; macOS passe par `/usr/bin/open -b &lt;BundleID&gt;`, Windows uniquement via `HKLM`/chemins système (sans `HKCU`/`LookPath`/reparse points), et Linux lance en asynchrone depuis des préfixes fiables (`EvalSymlinks`). |
| **Détection insensible à la locale** | macOS résout `CFBundleIdentifier` en lecture seule via `proc_pidpath` + `Info.plist` (cache par `(pid, startNano)`, sans `NSRunLoop` ni SPI privée). Linux X11 met en cache `/proc/&lt;pid&gt;/exe` contre l'usurpation de `WM_CLASS`. |
| **Reprise adaptative HTTP `413`** | Jusqu'à 1 reprise bornée de compression/réduction JPEG en Go pur sur `OpenAICompatPlanner`, `AnthropicCompatPlanner` et `OpenAIResponsesPlanner`, avec rétroprojection automatique des coordonnées en cas de réduction. |
| **Workflows natifs `node24` &amp; Gate 0** | Les 4 workflows migrés vers les versions majeures natives `node24` (`checkout@v7`, `setup-go@v7`, `upload-artifact@v7`, `download-artifact@v8`) ; `release.yml` copie `docs/releases/${TAG}.md` tel quel (rejet de `..`, aucune interpolation shell) ; Gate 0 dans `scripts/check_gates.sh` vérifie tout avec auto-test. |

<details>
<summary><strong>Rappel v0.7.11 (Refonte voix &amp; reconnexion temps réel + Fiabilité navigateur/macOS #18)</strong></summary>

`v0.7.11` refond la **saisie vocale et la reconnexion temps réel** et renforce la **fiabilité navigateur &amp; macOS (Issue `#18`)**, dans la continuité de `v0.7.10` :

| Pilier | Apports v0.7.11 |
| :--- | :--- |
| **Voix hybride Tap-to-Talk &amp; Hold-to-Talk** | Un clic bref (`&lt;300ms`) verrouille l'écoute continue sur `LiveBar` malgré les changements de focus (chien de garde 45s `MaxTogglePTTDurationSec` + VAD de silence) ; un appui long (`&gt;=300ms`) conserve l'envoi au relâchement. Le bouton bleu `[🎤]` reste toujours accessible au repos en exécution contrôlée. |
| **Retour vocal en 3 étapes &amp; reconnexion propre** | **Préparation vocale → Écoute en direct → Transcription** élimine les débuts coupés et les attentes silencieuses. Libération silencieuse des WebSockets inactifs et reconnexion à la demande (Qwen Omni, OpenAI Realtime, Gemini Live, Doubao), synchronisation auto du brouillon au réessai, repli de clés Bailian/Qwen et séparation stricte entre `IssueCaptureTransientBusy` et `IssueNetworkDisconnected`. |
| **Normalisation d'alias &amp; micro-lots atomiques (`#18`)** | Repli partagé HTTP + CLI Bridge (`url`/`href`/`app`/`app_name`/`target`/`value` → `text` avec validation stricte `ValidateOpenURLTarget`/`ValidateOpenAppTarget`), prévalidation atomique avant `SafetyBroker` et jusqu'à 2 réparations sans capture supplémentaire. |
| **Reprise non bloquante `ErrObservationChanged` (`#18`)** | `Observer` libère `capMu` et réessaie avec backoff `60ms → 110ms → 160ms`, coupe court immédiatement sur blocage de confidentialité (`ErrCaptureBlockedSensitive`) et corrige l'ordre de `coldRetryUsed`. |
| **macOS Stage Manager &amp; Mode Isolement (`#18`)** | Filtre les couches `WindowManager`/`Dock` avec routage minimal `"desktop"` (actions non-pointeur `ActionOpenApp`/`ActionOpenURL`/raccourcis uniquement) et stabilisation sur 2 échantillons `WindowID` + `Bounds` ; ajoute le repli `AXFrontmost` et le diagnostic lecture seule `LDMGlobalEnabled` dans l'autodiagnostic 5 lignes. |
| **Re-échantillonnage clic `220ms` &amp; disjoncteur (`#18`)** | Les clics ordinaires non-L3 ré-échantillonnent après `220ms`, poursuivent une fois en mode doux (`OutcomeSubmittedUnverifiedContinued`) avec invite anti-répétition et mettent en pause (`RunPausedUnchangedScreen`) si l'étape suivante reste inchangée. |

</details>

<details>
<summary><strong>Rappel v0.7.10 (Garde vocale full-duplex, défilement 9 lignes, verrou de fenêtre, MCP Observe-First &amp; SenseVoice-Small)</strong></summary>

## Nouveautés de la v0.7.10

`v0.7.10` apporte la **garde vocale full-duplex en 4 pièces**, la **vérification directionnelle du défilement sur 9 lignes avec pause de 120ms**, le **verrou de portée `One window only` et l'autodiagnostic en 5 lignes `Check my computer`**, la **cédence au clavier physique en saisie découpée et la cession UAC Windows `GetWindowBand`**, **MCP Observe-First (`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`) avec repli par cooldown, HUD de coût de session et palier OpenAI `Priority`**, ainsi que la **voix hors ligne `SenseVoice-Small int8` (~166 Mo)**, dans la continuité de `v0.7.9` :

| Pilier | Apports v0.7.10 |
| :--- | :--- |
| **Garde Vocale Full-Duplex en 4 Pièces** | Filtrage audio/transcription spéculatifs pendant les actions (`MaxSpeculativeAudioFrames=125` / `MaxSpeculativeTranscriptChunks=512`), atténuation des acquittements (`AudioDuckGain=0.15`), alertes d'échec honnêtes et protection d'attaque vocale (onset guard). |
| **Vérification de Défilement sur 9 Lignes &amp; 120ms** | Corrélation de pixels parallèle sur 9 lignes (`verified` / `reversed` / `no_directional_shift` / `inconclusive_low_contrast`) et pause de 120ms pour détecter immédiatement les défilements inversés ou sans effet. |
| **Verrou `One window only` &amp; Autodiagnostic 5 Lignes** | `ipc.MsgSetWindowLock` réservé à `RoleLauncher` verrouille l'exécution à la fenêtre cible (bloque `open_app`, changement de fenêtre et `Alt+Tab`/`Cmd+Tab` même en `full_auto`, expose uniquement `locked_app_label` expurgé), plus autodiagnostic 5 lignes `Check my computer`. |
| **Saisie Découpée &amp; Cession UAC `GetWindowBand`** | Saisie par blocs avec suivi en direct des interruptions clavier (`DispatchedRunes`, `ProgressUnconfirmed`, anti-rejeu sémantique) et détection/cession sûre des invites UAC/élevées sous Windows via `GetWindowBand`. |
| **MCP Observe-First, Cooldown, HUD de Coût &amp; OpenAI `Priority`** | Nouvel outil MCP n°9 `divemakeup_observe` délivrant des jetons `obs-...` à usage unique (30s, expurgés même en `full_auto`) + `observe: true` en ligne, `--print-mcp-config --mcp-host antigravity|agy|claude|cursor|codex|opencode|all`, repli par cooldown sur erreurs transitoires (HTTP 429/502/503/504/529 et timeouts), HUD de coût en nanodollars et palier OpenAI `Priority`. |
| **Voix Hors Ligne `SenseVoice-Small int8` (~166 Mo)** | `sherpa-onnx` (`v2.0.4`, `Apache-2.0`) épinglé par SHA-256 pour une STT multilingue locale sans port (builds Direct uniquement ; désactivé sur MAS/MSStore). |

</details>

<details>
<summary><strong>Rappel v0.7.9 (Sécurité 4 modes, Curseur IA 60fps, OpenCode Go &amp; #16/#17/#18)</strong></summary>

`v0.7.9` introduit la **sécurité opérationnelle à 4 modes (`Full Auto` pour VMs + `AI Auto` sans friction + sélecteurs intégrés)**, le **compagnon curseur IA 60fps suivant la souris (Opensky / Freefall)**, le **durcissement MSIX Windows 11 et pool `--mcp-stdio` multi-instance (`#16`)**, un **préréglage natif OpenCode Go multi-modèles compatible modèles de raisonnement (`#17`)** et un **durcissement macOS pour la récupération du focus après approbation, la tolérance de patch RGB et le clic trackpad (`#18`)**, dans la continuité du moteur Skydive 10x, de la barre unifiée, de FluidCursor, de l'exécution vocale temps réel et de **`MIT + NO CLAUDE License (MITNC-1.0)`** (`v0.7.8`) :

| Pilier | Apports v0.7.9 |
| :--- | :--- |
| **Sécurité Opérationnelle à 4 Modes &amp; Sélecteurs Intégrés** | Nouveau niveau **`Full Auto` (`full_auto`)** pour VMs et bacs à sable : 100 % zéro popup d'approbation sur terminal, installations, suppressions, actions inter-apps et invites mot de passe/admin VM non masquées (protégé par une confirmation physique au pointeur anti-clavier ; conserve l'arrêt `&lt;15ms` `Esc` / `[■ Arrêter]` / voix `"stop"` et le fail-closed sur écran verrouillé). **`AI Auto` (`relaxed_safe`)** sans friction : ouvrir les apps quotidiennes et navigateurs (`open_app "Safari"`, `Notes`, `VS Code`), changer de fenêtre (`Cmd+Tab` / `FocusWindow`), fermer un onglet (`Cmd+W`) et cliquer entre apps s'exécutent sans popup même en session marquée web (demande uniquement pour vrais terminaux, paiements, suppressions destructives, gestionnaires de mots de passe ou fermeture complète d'app). Sélecteur 1 clic à 4 modes (`Full Auto | AI Auto | Ask First | Read-Only`) sur le **premier écran des Réglages de la barre flottante** ET intégré dans le **dialogue isolé `dive-approval`** (8 langues réactives). |
| **Compagnon Curseur IA 60fps** | Curseur IA 60fps suivant la souris sur macOS, Windows et Linux pendant la réflexion ou l'exécution : flèche lumineuse + ruban comète 2D FluidCursor + pastille de phase en direct (`Thinking...` / `Click` / `Typing` / `✓`), glissement fluide vers les contrôles cibles (y compris clics directs macOS `AXPress` sans curseur), interrogation visuelle rapide `28ms` et charge `0%` au repos lorsqu'il est masqué. |
| **Windows 11 MSIX &amp; Pool `--mcp-stdio` (`#16`)** | Vérification Win32 `FindFirstFile` sans handle des étiquettes reparse pour sockets `AF_UNIX` dans `%LOCALAPPDATA%\Temp` virtualisé par `Wcifs` sous MSIX, répertoires d'état SQLite/`InputLedger` isolés par session (plus `--data-dir` / `DIVE_DATA_DIR`) permettant aux pools MCP concurrents et à la GUI Dive Makeup de tourner sans collision de verrou, et résilience de la file du hook souris 1000Hz sous Windows. |
| **Préréglage OpenCode Go &amp; Modèles de Raisonnement (`#17`)** | Préréglage natif **OpenCode Go** (`opencode.ai/inference/go/v1`) avec 5 modèles (`deepseek-v4.1-flash`, `glm-5.4`, `kimi-k3.1-pro`, `minimax-m4`, `qwen3.8-flash` et modèle personnalisé) ; en-têtes anonymes `x-opencode-session` par session sur Classic Planner, Realtime/Custom Tutor, L1 Decision, L2 Visual Grounding, TurnJudge et sondes de connexion ; suppression du raisonnement selon le modèle (`thinking: {"type": "disabled"}` avec repli automatique `reasoning_effort: "low"`, filtrage `&lt;think&gt;`, budget 2048 tokens et timeout 45s) ; et repli automatique texte + contrôles AX Top-40 pour modèles texte uniquement. |
| **Récupération du Focus, Tolérance RGB &amp; Trackpad macOS (`#18`)** | Fermeture immédiate de `dive-approval` avant la RPC de reprise de focus, résilience au rebond de focus `TargetRevision` préservant les contrôles stricts d'instance et de limites de fenêtre, vérification de patch RGB `240x108` sans faux positif SHA-256 1-LSB de barre de titre (avec pause de redessin 90ms) et exclusion du micro-glissement trackpad strictement dans la boîte d'approbation. |

</details>

<details>
<summary><strong>Rappel v0.7.8 (Moteur Skydive 10x, FluidCursor Comète 2D &amp; Voix vers Action)</strong></summary>

`v0.7.8` *(fusionnant `v0.7.7` directement)* introduit un **moteur d'exécution Skydive 10x prêt à l'emploi**, **FluidCursor à traînée comète 2D et retour visuel 0ms**, **l'exécution vocale temps réel avec arrêt vocal `<30ms` et clarification** ainsi qu'un **durcissement macOS / Windows / Linux approfondi** sous **`MIT + NO CLAUDE License (MITNC-1.0)`** :

| Pilier | Apports v0.7.8 |
| :--- | :--- |
| **Moteur d'exécution Skydive 10x** | `open_url` / `open_app` audités par Broker (`<100ms`), micro-lots en un tour (`actions[1..4]`), index AX Top-40 en direct avec `element_id` exact, `PostVerifier` multi-signaux, disjoncteur de boucle sans changement, stabilisation après défilement et vision par défaut avec une seule clé (`Planner.SendImage = true` pour Bailian, Gemini, OpenAI, OpenRouter, SiliconFlow et GLM) avec avis générique OpenRouter. |
| **FluidCursor Comète 2D &amp; Retour 0ms** | Anneau de réflexion bleu glacier 270° à `0ms` après parole/Entrée, traînée comète 2D pilotée par la vitesse (`240–1050 px/s`), 5 formes sémantiques (`Thinking`, `Arrow`, `PressPulse`, `IBeam`, `ScrollChevron`), notification discrète de reprise en haut au centre (zéro spam inactif) et Windows Direct System FluidCursor expérimental. |
| **Voix vers Action &amp; Arrêt Vocal** | Exécution vocale `0ms` pour Qwen Omni &amp; OpenAI Realtime (`input_audio_transcription` + isolation `item_id`), arrêt vocal local `<30ms` en 8 langues (`"停" / "stop"`), clarification en un tour et reprise, repli local Whisper en un clic et chronomètre dans la barre de menu. |
| **Barre Unifiée, Coexistence &amp; Micro-commandes `&lt;250ms`** | Barre flottante unifiée (`Invoquer = Écouter + Saisir`, la frappe coupe le micro) avec VAD local adaptatif Speak-and-Go (`~340ms` ordres courts / `~920ms` phrases), retour immédiat du focus avec emplacement fixe `Arrêter` et réouverture conservant la consigne en cas d'échec ; mode `coexist` par défaut (ignore les micro-chocs accidentels de la souris tandis qu'`Échap`, clavier, clics, glisser, molette &amp; voix `"stop"` reprennent la main en `&lt;15ms` ; mode `strict` en option) ; clic direct `AXPress` sans curseur sur macOS et collage rapide non destructif (`NSPasteboard` / Win32 préservant les formats riches et restaurant le texte brut) ; micro-commandes 0-token `&lt;250ms` (défilement, `"un peu plus / revenir"` sur 15s, ouverture URL/app, raccourcis navigateur sûrs), `"afficher les numéros"` (badges `1..24` asynchrones sur bureau &amp; Safari `AXWebArea` pour `"clic 2"`) et `AI Auto` fluide dans le navigateur (approbations physiques L3 maintenues pour paiements, suppressions, mots de passe et escalade inter-app/terminal). |
| **Durcissement Multiplateforme &amp; MITNC-1.0** | Exclusion par application macOS ScreenCaptureKit (`excludingApplications`), claviers non-US macOS (`UCKeyTranslate` : AZERTY/QWERTZ/Dvorak) &amp; causes d'autorisation granulaires, attente de focus double écran Windows, Linux pur Go Wayland (`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + Portail `RemoteDesktop` + X11 `XTEST`) &amp; garde physique `evdev`, et migration vers **`MITNC-1.0`**. |

</details>

<details>
<summary><strong>Rappel v0.7.6 (Auto-Opération IA par défaut, Sélecteurs &amp; Durcissement)</strong></summary>

`v0.7.6` active le **mode Auto-Opération IA par défaut sur les builds directs**, ajoute des **sélecteurs de mode en un clic partout**, active la **capture d'écran automatique en mode exécution**, intègre l'**ouverture directe des autorisations macOS Accessibilité et Surveillance de l'entrée** et **renforce le durcissement sécurité** :

| Pilier | Apports v0.7.6 |
| :--- | :--- |
| **Auto-Opération IA par défaut (Builds directs)** | Démarre directement en `controlled_exec` + `ApprovalTierRelaxedSafe` tout en conservant les garde-fous non contournables de `SafetyBroker` (mots de passe, paiements, suppression/envoi, fermeture de fenêtre, Entrée terminal, reprise souris, arrêt d'urgence `Esc`) ; les builds Mac App Store restent strictement en lecture seule. |
| **Sélecteurs de mode en un clic** | Badge compact dans LiveBar et QuickInput, sélecteur 3 segments dans QuickSettings (`IA Auto` / `Approbation` / `Lecture seule`) et carte `Execution Mode &amp; Safety` dans le Centre de contrôle (persisté sans assouplir silencieusement `strict`/`standard`). |
| **Captures d'écran automatiques en exécution** | `vendor_fallback` et `config.provider.custom` envoient automatiquement des captures lors d'une inférence locale en loopback ou avec consentement `&lt;provider&gt;:screen` (plus d'interrupteur redondant `Planner.SendImage` ; `ax_only` reste strictement respecté). |
| **Autorisations macOS en un clic** | Bannières d'action dans LiveBar, QuickInput, QuickSettings et le Centre de contrôle ouvrant directement Réglages Système (`Privacy_Accessibility` / `Privacy_ListenEvent`) via IPC autorisé (`dive-launcher`) avec nouvelle tentative immédiate. |
| **Sécurité &amp; Durcissement** | Passage atomique de `policyRevision` avant `executor.Execute`, récupération fail-closed sur configuration corrompue, respect de `approval_tier` enregistré par `--mcp-stdio`, `reconcileBrokerTier` sur erreur de bascule à chaud et source unique `ClassifyRemoteAIProviderID`. |

</details>

<details>
<summary><strong>Rappel v0.7.4 (Curseur d'Action IA &amp; Anneau de Guidage 270°)</strong></summary>

`v0.7.4` introduit le **Curseur d'Action IA &amp; Anneau de Guidage 270° fidèle au logo**, unifiant le curseur fantôme M1 Tutor/Skills et le retour visuel d'exécution M1.5 en temps réel, avec badge de saisie sans texte clair et réglage de mouvement à 4 niveaux en 8 langues :

| Pilier | Apports v0.7.4 |
| :--- | :--- |
| **Curseur IA Logo &amp; Anneau 270°** | Flèche vectorielle et anneau de guidage 270° unifiés pour M1 Tutor/Skills et le retour visuel d'exécution M1.5. |
| **Saisie Zéro Texte Clair &amp; 8 Langues** | Les actions de saisie affichent strictement `Saisie` (jamais de texte clair ni secret). Badges d'état (`En attente`, `Refusé`, `Repris`) et raccourcis sûrs en 8 langues. |
| **Intensité de Mouvement (4 Niveaux)** | `Système` / `Complet` / `Discret` / `Désactivé` dans le Centre de contrôle et Réglages rapides, avec filtrage d'epoch, effacement TTL et effacement `0ms` à l'arrêt. |

</details>

<details>
<summary><strong>Rappel v0.7.3 (Capture native Linux M1 et correctifs)</strong></summary>

`v0.7.3` apporte la **capture native Linux M1 en lecture seule (Issue #14, `purego`, `CGO_ENABLED=0`)**, le **démarrage auto du micro au repos sur toutes les plateformes**, et des **correctifs proxy, sécurité et modèles de raisonnement** (l'exécution contrôlée Linux M1.5 reste en Preview / Planifié ; macOS et Windows disposent du M1.5 complet) :

| Pilier | Apports v0.7.3 |
| :--- | :--- |
| **Capture native Linux M1 (Issue #14)** | Wayland (`org.freedesktop.portal.ScreenCast` + PipeWire + `restore_token` + verrou D-Bus) &amp; X11 (`libX11`/`libXrandr` + masquage des fenêtres propres/sensibles), 100 % `CGO_ENABLED=0`. Les paquets conservent le suffixe `-preview`. |
| **Micro au repos &amp; proxy/mises à jour** | Appuyer sur Micro au repos démarre la session sans faux `"Sensitive Settings Changed"` ; `http.ProxyFromEnvironment` sur OpenAI/Custom/Doubao ; détection 403/429 GitHub avec repli HTML non authentifié. |
| **Sécurité &amp; modèles de raisonnement** | Échappement/rejet des caractères Hangul filler (`U+115F`/`U+1160`/`U+3164`/`U+FFA0`) ; marge `max_tokens` relevée (`TurnJudge` `512`/`128`, VLM `512`) ; tolérance UTF-8 BOM ; Gemini Live `mediaResolution` ; `cloudflare/circl v1.6.3`. |

---

## Nouveautés de la v0.7.2

`v0.7.2` apporte une **composition véritablement transparente de l'Île Flottante &amp; du MiniOrb sous Windows 11 (zéro dalle Acrylic DWM / ghosting)**, l'**activation pré-sonde de `WDA_EXCLUDEFROMCAPTURE`** et l'**élimination des interblocages AB-BA**, tout en consolidant la **configuration symétrique 2+2**, le **coffre OS Keychain 10 plateformes**, les **13 Desktop Skills en 8 langues** et l'**approbation isolée `460×280` synchronisée avec le Broker** de `v0.7.1` :

| Pilier | Apports v0.7.1 – v0.7.2 |
| :--- | :--- |
| **Île Flottante 260×44 + MiniOrb 44×44** | Glisser-déposer fluide et **composition véritablement transparente sous Windows 11** (zéro dalle Acrylic DWM ni ghosting) et **macOS 26 Tahoe**, avec `MiniOrb` repliable et `IslandSheet` de `368px`. |
| **Onboarding symétrique 2+2** | Assistant en 4 étapes proposant symétriquement **Plateformes IA multi-modèles / Ponts CLI lecture seule (builds Direct) / LLM locaux 5 backends / Clés API standard**, avec puces recommandées par rôle et ID personnalisés. |
| **Coffre OS Keychain 10 plateformes** | Stockage natif unifié sur 10 plateformes (dont **BigModel**, **ModelScope**, **Vercel AI Gateway**, **AMD Lemonade**, **Apple oMLX**) et **ports loopback personnalisés persistants pour Ollama / LM Studio**. |
| **13 Desktop Skills officiels (8 langues UI)** | Les 13 guides visuels officiels sont localisés en **8 langues d'interface** tout en conservant des définitions **`SKILL.md` canoniques en anglais** et une **isolation stricte de provenance officielle**. |
| **Sécurité &amp; stabilité** | Approbation isolée **`460×280` en coin sûr** synchronisée avec le Broker (`MsgApprovalWindowBounds`), **activation pré-sonde de `WDA_EXCLUDEFROMCAPTURE` sous Windows**, **élimination d'interblocage AB-BA**, **plancher de confidentialité UAC 8 langues &amp; Polkit**, **`RedactUserHomePath` sans regex** et licence standard **`Apache-2.0` `LICENSE`**. |

</details>

<details>
<summary><strong>Socle v0.7.0 (Île Flottante, registre 10 plateformes &amp; Issues #11 / #12)</strong></summary>

`v0.7.0` réinvente l'expérience bureau au quotidien avec l'**Île Flottante (`260×44` LiveBar + `368px` IslandSheet + 8 lignes de réglages rapides)**, un **Onboarding cinématique en 4 étapes avec choix IA 1+3**, un **registre unifié de clés sur 10 plateformes &amp; ponts d'abonnement CLI en lecture seule**, une **mascotte pilotée par RMS audio temps réel &amp; animations overlay nouvelle génération**, ainsi que la **localisation intégrale en 8 langues et la fiabilité d'affichage macOS (Issues #11 &amp; #12)** :

| Pilier | Apports v0.7.0 |
| :--- | :--- |
| **Île Flottante &amp; 8 lignes de réglages rapides** | **`260×44` LiveBar flottante sans prise de focus** (se replie en mini-orbe `44×44`, s'aimante aux bords d'écran et se masque proprement quand `IslandSheet` s'ouvre, zéro double barre) associée à une **`IslandSheet` en verre dépoli de `368px`** focalisable et de hauteur dynamique, un **tiroir de 8 réglages rapides** immédiats (`Your AI`, `Desktop Skills`, `Voice & Sound`, `Safety`, `Access`, `Shortcut`, `Show in / Open at login`, `More` avec `Custom Instructions` &amp; `What you can say`), **13 commandes locales M1 sûres à `0ms`** (EN/ZH) et un menu barre des tâches/menus dédupliqué. |
| **Onboarding en 4 étapes &amp; configuration IA 1+3** | Parcours linéaire **`720×596` Deep-Dive Gauge** : `Bienvenue` (aperçu simulé &amp; bac à sable hors ligne en 3s) → `Permissions` (affichage Finder &amp; mode texte seul) → `Choisir votre IA` 1+3 (carte Hero selon la langue : Alibaba Cloud Bailian pour ZH / Google Gemini 4 Live pour EN+, téléchargement local en arrière-plan, **registre de clés sur 10 plateformes** &amp; **ponts CLI sans clé**) → `Pratique` et raccourci unifié `CmdOrCtrl+Shift+Space`. |
| **Registre 10 plateformes &amp; ponts CLI (`!mas && !msstore`)** | Registre transactionnel unifié sur **10 plateformes** (`Bailian/DashScope`, `Google Gemini`, `OpenAI`, `Volcengine Doubao` avec séparation honnête double clé, `DeepSeek`, `Zhipu BigModel`, `ModelScope`, `OpenRouter`, `Vercel AI Gateway`, `Custom/LAN` avec `AllowLANPlaintextHTTP` opt-in excluant IPv6 IMDS). Les **ponts d'abonnement CLI en lecture seule** hors processus dans `cmd/dive-runtime` (`Codex App-Server`, `OpenCode ACP`, `Claude Code`, `Pi RPC`, Tier-2 ACP) sont isolés derrière `MsgCLIBridge` (`RoleUI` uniquement) et exclus des builds Mac App Store (`-tags=mygo_appstore,mas`) &amp; Microsoft Store (`-tags=msstore`) (Gate 7 : zéro `os/exec`). |
| **RMS audio temps réel, earcons anti-écho &amp; animations** | Side-tap atomique sans verrou animant une **mascotte expressive à 9 états &amp; onde en direct** ; earcons anti-écho (`PlayCueFloat32`) protégés par `EchoGate` ; jetons de thème **WCAG AA (`>= 4.5:1`)** avec rayons/vibrance natifs ; **voile Spotlight inversé** traversable au clic, tracés progressifs à double contour, badges numérotés adaptatifs (`1/2/3`), **curseur fantôme + ondes de clic** et arrêt `Esc` en deux temps. |
| **Sécurité, 8 langues &amp; correctifs macOS (Issues #11 &amp; #12)** | `cmd/dive-approval` durci (échappement borné en un point unique des caractères de contrôle/bidi/`U+2028`/`U+2029`, troncature fail-closed, armement exclusif à `OnShow`, **localisation complète en 8 langues**). **Issue #11** : les réponses par défaut du tuteur suivent désormais la langue système/UI (`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`), tout comme l'Onboarding, les Réglages rapides, le menu système et `dive-approval`. **Issue #12** : purge automatique des entrées fantômes `CGDirectDisplayID` déconnectées lors du basculement/enregistrement (avec avertissement transparent), correctif `ShareFollowActive`, diagnostics explicites lorsque ScreenCaptureKit ne retourne aucun écran et affichage exact des ID d'écrans autorisés/manquants dans `--doctor`. |

</details>

<details>
<summary><strong>Points forts v0.6.0 (Écosystème Desktop Skills, signature Ed25519 &amp; double boutique)</strong></summary>

`v0.6.0` a inauguré l'**écosystème Desktop Skills** sur **[`dive.makeup/fr/skills`](https://dive.makeup/fr/skills)** — **13 packs visuels officiels Apache-2.0, en lecture seule (`guide_only` / `L0`) et sans script** avec **signature cryptographique hors ligne Ed25519**, compatibilité **`agentskills.io` `SKILL.md`** et **Record a Skill** interactif — ainsi que la **conformité et le packaging double boutique** prêts pour Mac App Store et Microsoft Store :

| Pilier | Apports v0.6.0 |
| :--- | :--- |
| **Écosystème Desktop Skills ([`dive.makeup/fr/skills`](https://dive.makeup/fr/skills))** | **13 packs visuels officiels Apache-2.0, lecture seule (`guide_only` / `L0`) et zéro script** (6 Starter intégrés + 7 du catalogue communautaire) couvrant **Adobe Photoshop, Figma, Blender, DaVinci Resolve, OBS Studio, VS Code, Docker Desktop, GitHub Desktop, Proxmox VE, Cloudflare Dashboard, WordPress, Microsoft Excel et Finder / Explorateur**, avec **catalogue web interactif en 8 langues** et pages dédiées. |
| **Signature Ed25519 hors ligne &amp; intégrité** | Chaque publication est vérifiée hors ligne par **signature Ed25519** (`release.json.sig`), anti-rollback monotone **`release_seq`**, liste de révocation et **vérification SHA-256 en mémoire** avant installation. |
| **`SKILL.md`, Record a Skill &amp; navigation bidirectionnelle** | Repli compatible **`agentskills.io` `SKILL.md`**, capture interactive **Record a Skill** avec approbation liée par empreinte, et **navigation bidirectionnelle (`Précédent` / `Suivant` / `Passer`) + aperçu Dry-Run** dans le Centre de contrôle et la LiveBar. |
| **Conformité double boutique &amp; consentement IA** | Porte explicite de **consentement au partage de données avec les IA cloud tierces** révocable en un clic (sessions locales et bacs à sable exemptés), accompagnée de la **[Politique de confidentialité](https://dive.makeup/privacy)** sans télémétrie et du **[Centre d'assistance](https://dive.makeup/support)**. |
| **Packaging boutique à canaux isolés** | Étiquettes de compilation séparées : **`-tags=mygo_appstore,mas`** (Mac App Store avec **porte 0-SPI**) et **`-tags=msstore`** (Microsoft Store avec manifeste **PerMonitorV2 DPI** et pipeline vérifié **WACK 24/24**). |

</details>

<details>
<summary><strong>Points forts v0.5.0 – v0.5.3 (Moteur local 5 backends, Zoom 2× &amp; durcissement OS)</strong></summary>

`v0.5.3` étend le moteur local unifié à **5 backends (`Intégré | Ollama | LM Studio | AMD Lemonade | Apple oMLX`)** sur le modèle principal, Décision L1, Grounding L2, Planificateur L3 et Voix STT/TTS, ajoute le **grounding zoom 2× et l'inspection lecture seule `inspect_roi` / `inspect_region`**, renforce la **sécurité OS, la détection d'écran verrouillé, les chemins Unicode Windows et l'anonymisation des chemins personnels**, et introduit la **réconciliation transactionnelle d'outils Qwen, la confirmation des énoncés courts et les clés KV-cache officielles** :

| Pilier | Apports v0.5.0 – v0.5.3 |
| :--- | :--- |
| **Moteur local 5 backends : AMD Lemonade &amp; Apple oMLX (`v0.5.3`)** | **`Intégré | Ollama | LM Studio | Lemonade (:13305, bascule auto /v1 -> /api/v1) | oMLX (:8000)`** unifié sur tous les rôles + préréglages Lemonade Whisper/Kokoro et OpenAI TTS, avec emplacements trousseau locaux isolés par port et contrôle périodique `catalog-verify.yml`. |
| **Sécurité OS, Zoom 2× &amp; durcissement vocal (`v0.5.3`)** | macOS `primary+tab -> ctrl+tab`, plancher L3 + `NeedsHand` pour `cmd/alt+tab`, résolution autoritaire du scroll sans coordonnées avant approbation, fraîcheur stricte post-approbation, détection fail-closed 3 états verrouillage/économiseur (gardée par AST), filtre de scintillement du curseur, repli chemin court Unicode Windows et masquage du répertoire utilisateur ; zoom bilinéaire 2× (garde anti-bombe de décompression &amp; zones sensibles), `inspect_roi` / `inspect_region` à rétroprojection déterministe ; zéro prompt synthétique sur STT vide, confirmation optionnelle des phrases courtes (mots d'arrêt 8 langues exemptés), réconciliation Qwen et esquive visuelle multi-écrans de la LiveBar. |
| **Moteur local unifié, CDN durci &amp; UI épurée (`v0.5.2`)** | Moteur local unifié pour le modèle principal et L1/L2/L3 avec isolation stricte des clés loopback ; liste blanche CDN HTTPS/443 durcie, vérification SHA-256 au démarrage et codes d'erreur fermés `local_llm_err:*` sans fuite d'URL ; catalogue vérifié unique, puces homogènes et cartes d'écran 16:10. |
| **Doubao Realtime & Responses API** | Fournisseur natif **`Doubao-Seed-Realtime-1.0`** JSON V3 (isolation stricte des clés Volcengine Ark + signaux de coupure micro) et support complet **OpenAI `/v1/responses`** (`store: false`). |
| **Moteur Voice UX Full-Duplex** | `MicArbiter` unifié + capture Hands-Free, veille 2 niveaux (veille douce 60s + Pre-roll 400ms / déconnexion 10m), `CorrelatedEchoFilter` opt-in, `TurnJudge` 4 états, `SessionLedger` zéro texte libre + `PoliteScheduler` et `--replay-turns` hors ligne. |
| **Studio Master-Detail** | Distinction claire entre modèle principal requis et rôles optionnels (L1 / L2 / L3 / Voix / Local / Clés), saisie de modèle personnalisé partout et guide intégré des offres gratuites. |
| **Moteur LLM local embarqué** | Cycle de vie géré de `llama-server` avec jeton `0600` lié au port et reaper pipe-EOF sur macOS ; proposé en édition **Thin** (légère) ou **Bundled** (modèle local préintégré). |
| **Clés persistantes &amp; finition OS** | Persistance fiable des clés API au redémarrage, grounder L2 VLM compatible OpenAI, captures d'écran autorisées par défaut sur macOS (mode furtif optionnel) et icônes natives sur Windows. |
| **Défense en profondeur (S01–S32)** | Plancher strict **`window_close`**, canonisation unique des raccourcis côté Broker, vérification de stabilité `VerifyTargetPatchStable` (`<=150ms`) et zone morte optionnelle de micro-mouvements (`<=24px`). |
| **8 langues natives** | Interface complète en 8 langues dont le français avec suivi automatique de la langue système et `ui.ShortcutRecorder` natif. |
| **Politique de signature de code** | **[Politique de signature de code](docs/CODE_SIGNING_POLICY.md)** publiée ; les releases macOS sont signées Apple Developer ID et notarisées. `MITNC-1.0` étant source-available (et non approuvée OSI), la future signature Windows utilisera un certificat Authenticode commercial/d'organisation ou la signature Microsoft Store. |

</details>

---

## Fonctionnement

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="Flux sécurisé en quatre étapes : Observer en privé, Guider visuellement, Approuver les écritures, Reprendre la main à tout moment" />
</p>

- **Zéro auto-pollution** : Exclut nativement sa LiveBar et ses calques d'annotation via `SCContentFilter` (macOS), `WDA_EXCLUDEFROMCAPTURE` (Windows) et Portal/X11 (Linux), avec détection automatique d'auto-pollution.
- **Garde-fous de confidentialité** : Mise en pause ou masquage automatique dès qu'un gestionnaire de mots de passe, une fenêtre d'authentification, un champ SecureInput, l'écran verrouillé ou un terminal protégé prend le focus ; **Private Mode** verrouille la capture sur un seul PID autorisé.
- **Bacs à sable hors ligne &amp; Replay GPU** : 3 espaces d'entraînement sans clé API ni réseau et lecture GPU native.

---

## Téléchargements et plateformes prises en charge

Téléchargez les paquets précompilés (Thin et Bundled) sur **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)** :

| Plateforme | Architectures | Paquets | Statut |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **100 % natif** — ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap, AX optionnel ; signature Developer ID &amp; notarisation Apple |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **100 % natif** — DXGI Desktop Duplication, tone-mapping HDR LUT, exclusion `WDA`, `SendInput`, Win32 UIA &amp; hooks bas niveau |
| **Linux (Wayland &amp; X11)** | `amd64`, `arm64` | `-preview.deb`, `-preview.rpm`, `-preview.pkg.tar.zst`, `-preview.tar.gz`, AUR `divemakeup-bin` / `divemakeup` | **M1 lecture seule + Aperçu M1.5 natif Wayland/X11 (`CGO_ENABLED=0` `purego`)** — Wayland (Portal/PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + Portail `RemoteDesktop`) &amp; X11 (`libX11`/`libXrandr`/`XTEST`), garde physique `evdev`, géométrie wlroots 8 transformations, IPC `SO_PEERCRED`, MCP 2.0. Arch Linux : `sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` ou `yay -S divemakeup-bin`. |

---

## Démarrage rapide

### 1. Compiler et lancer localement

Nécessite **Go 1.27.5** (`GOTOOLCHAIN=local`). Lancez toujours via `dive-launcher` (mode M1 lecture seule par défaut) :

```bash
go build -o bin/ ./cmd/...
./bin/dive-launcher --lang fr
```

### 2. Diagnostics, benchmarks, évaluation hors ligne &amp; MCP

```bash
./bin/dive-launcher --doctor --json
./bin/dive-launcher --bench --json
./bin/dive-launcher --eval
./bin/dive-launcher --print-mcp-config --mcp-host antigravity
```

<details>
<summary><strong>Portes développeur, audit de licences &amp; packaging local</strong></summary>

```bash
./scripts/check_gates.sh
./scripts/check_third_party_licenses.sh
VERSION=0.7.12 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## Architecture et isolation

Dive Makeup sépare strictement son interface GPU MyGo d'un **cœur Go pur Zero-MyGo** (`CGO_ENABLED=0` sur les 6 cibles : `darwin/windows/linux` × `amd64/arm64`).

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Architecture multi-processus de défense en profondeur Dive Makeup" />
</p>

| Binaire | Responsabilité | Porte d'isolation |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | Point d'entrée unifié, orchestrateur de modes, moteur LLM local et diagnostics | Zero-MyGo (Gate 1), aucun Broker/Executor/Store/SQLite (Gate 2e) |
| `cmd/dive` | UI GPU native lecture seule, Onboarding, Studio modèles, LiveBar, Tableau blanc, Replay | Liste blanche ADR-0002/0004, AST Gates 2b–2d, zéro écriture/IPC direct |
| `cmd/dive-broker` | Unique `SafetyBroker`, IPC AF_UNIX vérifié OS + HMAC-SHA256, exécuteur OS, SQLite WAL | Zero-MyGo (Gate 1), moniteur de reprise fail-closed |
| `cmd/dive-approval` | Fenêtre d'approbation isolée minimale (lecture complète + clic souris armé 350ms) | Aucun DSL/UI/`uiclient`/Broker/Executor/Store (Gate 3) |
| `cmd/dive-supervisor` | Chien de garde du Broker et libération d'urgence `InputLedger` des touches/boutons | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | Double moteur de proposition (Temps réel + Planificateur classique, L0–L3, AX/SoM/VLM) | Zero-MyGo (Gate 1), aucun Broker/Executor/Store (Gate 2e) |
| `cmd/dive-mcp` | Serveur officiel Go MCP SDK (`stdio` + HTTP/SSE local) avec Observe-First et arrêt `<15ms` | Zero-MyGo (Gate 1), stdout JSON-RPC pur |

---

## QA, Fuzzing et E2E sur OS réel

```bash
make fuzz FUZZ_TIME=10s
make bench
make visual-offline
```

Pour la vérification automatisée sur bureaux réels, consultez **[`qa/README.md`](qa/README.md)**.

---

## Feuille de route

| Jalon | Statut | Priorités |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | Publié | Isolation multi-processus (`ADR-0001`–`0006`), M1 lecture seule &amp; M1.5 `SafetyBroker`, studio 4 niveaux, moteur local 5 backends, Doubao/Responses, MCP 2.0, Linux M4 &amp; S01–S32 |
| **`v0.6.0`** | Publié | **Écosystème Desktop Skills** (`dive.makeup/fr/skills`, 13 packs visuels Apache-2.0 signés, `SKILL.md`, Record a Skill) &amp; **conformité / packaging double boutique** (consentement IA, MAS 0-SPI &amp; MS Store WACK 24/24) |
| **`v0.7.0`** | Publié | **Île Flottante (`260×44` + `368px` IslandSheet) &amp; 8 lignes de réglages rapides**, Onboarding 4 étapes &amp; IA 1+3, registre 10 plateformes, ponts CLI lecture seule (`!mas && !msstore`), mascotte RMS &amp; animations overlay, `dive-approval` 8 langues &amp; **Issues #11 &amp; #12** |
| **`v0.7.1` – `v0.7.2`** | Publié | **Île Flottante &amp; `44×44` MiniOrb véritablement transparents sous Windows 11**, **configuration symétrique 2+2**, **coffre OS Keychain 10 plateformes** + ports loopback persistants, **13 Desktop Skills (8 langues UI)**, approbation `460×280` synchronisée (`MsgApprovalWindowBounds`), `WDA_EXCLUDEFROMCAPTURE` pré-sonde, élimination deadlock AB-BA, plancher UAC/Polkit 8 langues, `RedactUserHomePath` sans regex &amp; `LICENSE` `Apache-2.0` standard |
| **`v0.7.3`** | Publié | **Capture native Linux M1 lecture seule (Issue #14, Wayland Portal/PipeWire + X11 `purego`, `CGO_ENABLED=0` ; M1.5 Preview/Planifié)**, démarrage auto Micro au repos, `ProxyFromEnvironment`, durcissement Hangul filler, `max_tokens` raisonnement, tolérance UTF-8 BOM, Gemini Live `mediaResolution`, repli GitHub 403/429 &amp; `cloudflare/circl v1.6.3` |
| **`v0.7.4`** | Publié | **Curseur d'Action IA &amp; Anneau 270° fidèle au logo** (curseur fantôme M1 + retour M1.5 temps réel), badge `Saisie` sans texte clair, mouvement 4 niveaux &amp; badges 8 langues |
| **`v0.7.5`** | Publié | **Exécution Contrôlée LiveBar E2E** (`dive-runtime -stdin-bootstrap` + continuation `MsgActionResult` + repli Chat/VL), **Qwen3.8-Omni-Flash-Realtime** (`tools` imbriqué + `ApplyResultCh` + anti-hallucination), `LocalLLMManager.CancelDownload`, bacs à sable 8 langues (zéro décalage 25px), LiveBar/QuickInput transparentes macOS &amp; pastille de mode cliquable |
| **`v0.7.6`** | Publié | **Auto-Opération IA par défaut sur builds directs** (`controlled_exec` + `ApprovalTierRelaxedSafe` ; garde-fous `SafetyBroker` ; MAS lecture seule), **sélecteurs de mode en un clic** (badge LiveBar/QuickInput, QuickSettings 3 segments, Centre de contrôle), **captures automatiques en exécution** (loopback ou `&lt;provider&gt;:screen` ; `ax_only` respecté), **autorisations macOS en un clic** (IPC autorisé + retry immédiat) &amp; **durcissement `policyRevision` atomique / config fail-closed / `--mcp-stdio` / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID`** |
| **`v0.7.8`** | Publié | **Moteur Skydive 10x** (`open_url`/`open_app` `<100ms`, lots `actions[1..4]`, AX Top-40 `element_id`, `PostVerifier`, disjoncteur de boucle, vision par défaut), **FluidCursor comète 2D** (anneau 270° `0ms`, traînée `240–1050 px/s`, 5 formes, toast discret, Windows Direct System FluidCursor expérimental), **Voix vers Action** (Qwen Omni/OpenAI Realtime `0ms`, arrêt vocal `<30ms` 8 langues, clarification/reprise, Whisper local, chronomètre), **Durcissement multiplateforme** (macOS `excludingApplications`, `UCKeyTranslate` AZERTY/QWERTZ/Dvorak, double écran Windows, Linux pur Go Wayland/X11 + `evdev`) &amp; **`MITNC-1.0`** *(fusionne `v0.7.7`)* |
| **`v0.7.9`** | Publié | **Sécurité Opérationnelle à 4 Modes** (`Full Auto` pour VMs avec garde pointeur physique, `AI Auto` sans friction, sélecteurs intégrés Barre Flottante &amp; `dive-approval`, 8 langues), **Curseur IA 60fps** (flèche + comète 2D + pastille de phase, sondage `28ms`, `0%` au repos), **Windows 11 MSIX &amp; Pool `--mcp-stdio` (`#16`)** (`FindFirstFile` reparse-tag, répertoires SQLite/`InputLedger` isolés + `--data-dir`/`DIVE_DATA_DIR`, file hook 1000Hz), **Préréglage OpenCode Go &amp; Modèles de Raisonnement (`#17`)** (`opencode.ai/inference/go/v1`, 5 préréglages + modèle personnalisé, `x-opencode-session` anonyme, suppression raisonnement &amp; filtrage `&lt;think&gt;`, 2048 tokens / 45s, repli texte + AX Top-40) &amp; **Récupération du Focus, Tolérance RGB &amp; Trackpad macOS (`#18`)** (fermeture pré-RPC, résilience `TargetRevision`, patch RGB `240x108` avec pause 90ms, exclusion micro-glissement dans le dialogue) |
| **`v0.7.10`** | Publié | **Garde Vocale Full-Duplex en 4 Pièces** (filtrage, atténuation `0.15`, alertes honnêtes et onset guard), **Vérification de Défilement sur 9 Lignes &amp; 120ms** (détection des défilements inversés/nuls), **Verrou `One window only` &amp; Autodiagnostic 5 Lignes** (`ipc.MsgSetWindowLock`, `locked_app_label` expurgé), **Saisie Découpée &amp; Cession UAC `GetWindowBand`** (`DispatchedRunes`, anti-rejeu), **MCP Observe-First (`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`), Cooldown, HUD de Coût &amp; OpenAI `Priority`** &amp; **Voix Hors Ligne `SenseVoice-Small int8` (~166 Mo)** (`sherpa-onnx` `v2.0.4`, builds Direct) |
| **`v0.7.11`** | Publié | **Refonte voix &amp; reconnexion** (hybride Tap `&lt;300ms`/Hold `&gt;=300ms`, `[🎤]` bleu persistant, retour 3 étapes, libération WebSocket silencieuse &amp; auto-reconnexion, sync brouillon, repli Bailian/Qwen &amp; `IssueCaptureTransientBusy`) &amp; **fiabilité navigateur/macOS (`#18`)** (alias HTTP+CLI Bridge &amp; micro-lots atomiques, reprise `ErrObservationChanged`, filtre Stage Manager + `"desktop"` + `Bounds`, `AXFrontmost` &amp; `LDMGlobalEnabled`, re-échantillonnage clic `220ms`) |
| **`v0.7.12`** | **Publié (Actuel)** | **Routage `open_url` en 3 couches** (`Action.App` explicite, héritage vérifié `1 A` + `LastOpenedBrowser`, micro-commandes composées ancrées), **verrou URL `windowLock` &amp; lancement de confiance** (URL sans guillemets, macOS `-b &lt;BundleID&gt;`, Windows `HKLM`/système, Linux asynchrone), **détection macOS `proc_pidpath`**, **reprise adaptative HTTP `413`** &amp; **workflows natifs `node24` + Gate 0** |
| **`v0.8` – `v0.9`** | Prévu | Mémoire contextuelle chiffrée par tâche, **`Dive Runtime`** SDK Go headless pour agents &amp; **`Dive Benchmark`** suite d'évaluation publique reproductible |
| **`v1.0`** | Prévu | Certification multiplateforme stable, audit de sécurité externe &amp; distribution complète boutiques / gestionnaires de paquets |

---

## Dossiers de conception et conformité

Dive Makeup est une implémentation **100 % Clean-Room** sous licence **MIT + NO CLAUDE (`MITNC-1.0` / `LicenseRef-MITNC-1.0`, source-available)** — autorisations de type MIT pour tous sauf Anthropic, PBC et ses affiliés, robots d'indexation automatisés et pipelines d'entraînement — sans aucun code ni actif AGPL, GPL, non licencié ou propriétaire. Les versions historiques **`v0.2.0`–`v0.7.6`** restent sous leur licence **Apache-2.0** d'origine ; les dépendances tierces conservent leurs propres licences dans [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).

- [Catalogue Desktop Skills (`dive.makeup/fr/skills`)](https://dive.makeup/fr/skills)
- [Politique de confidentialité (`dive.makeup/privacy`)](https://dive.makeup/privacy)
- [Centre d'assistance (`dive.makeup/support`)](https://dive.makeup/support)
- [Spécification de design Glacier Ceramic &amp; Liquid Glass](docs/DESIGN.md)
- [Feuille de route produit (`v0.7.12` – `v1.0`)](docs/ROADMAP.md)
- [ADR-0001 : Architecture de référence](docs/adr/0001-architecture-baseline.md)
- [ADR-0002 : Frontières lecture seule M1](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003 : Exécution contrôlée M1.5 &amp; SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004 : Lanceur unifié &amp; IPC RoleUI](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005 : Frontières d'accessibilité optionnelles M1.5](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006 : Frontière de confiance du pont CLI opt-in](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Provenance Clean-Room &amp; conformité](docs/CLEANROOM.md)
- [Politique de signature de code](docs/CODE_SIGNING_POLICY.md)
- [Brouillon de divulgation Microsoft Store 7.20](docs/compliance/ms-store-7.20-draft.md)
- [Licence MIT + NO CLAUDE (MITNC-1.0)](LICENSE)

> **Avis de marques et d'indépendance** : *Skydive* et *ChatGPT* sont des produits/marques déposées d'OpenAI. **Dive Makeup** est une alternative source-available indépendante `MITNC-1.0` clean-room à Skydive et n'est ni affiliée, ni sponsorisée, ni approuvée par OpenAI.
