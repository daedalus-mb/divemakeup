<div align="center">

<p>
  <a href="./README.md">English</a> · <a href="./README.zh-CN.md">简体中文</a> · <a href="./README.zh-TW.md">繁體中文</a> · <a href="./README.ja.md">日本語</a> · <strong>한국어</strong> · <a href="./README.de.md">Deutsch</a> · <a href="./README.es.md">Español</a> · <a href="./README.fr.md">Français</a>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — 소스 공개(Source-Available) 크로스플랫폼 Skydive 대안, 100% Go + MyGo 네이티브 GPU 실시간 화면 튜터 및 제어 가능한 AI Computer Use 컴패니언" />
</p>

<p>
  <strong>소스 공개(Source-Available) 크로스플랫폼 Skydive 대안 (Skydive Alternative)</strong> — 100% 순수 Go + MyGo 네이티브 GPU로 제작된 실시간 화면 안내 튜터 및 안전한 AI Computer Use 컴패니언. macOS 14+, Windows 10/11, Linux(Wayland &amp; X11)를 네이티브로 지원합니다.
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/Website-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="공식 웹사이트 dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="최신 릴리스" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI 상태" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/Default%20Mode-M1%20Read--Only-059669?style=flat&labelColor=ECFDF5" alt="기본 M1 읽기 전용" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#소스-공개-skydive-대안을-찾고-계신가요">Skydive 비교</a> ·
  <a href="#제품-스크린샷">스크린샷</a> ·
  <a href="#v0712-주요-업데이트">v0.7.12 새 기능</a> ·
  <a href="https://dive.makeup/ko/skills">스킬 카탈로그</a> ·
  <a href="#다운로드-및-지원-플랫폼">다운로드</a> ·
  <a href="#빠른-시작">빠른 시작</a> ·
  <a href="#멀티프로세스-심층-격리-아키텍처">아키텍처</a> ·
  <a href="#qa-퍼징-및-실기기-e2e">QA 및 검증</a> ·
  <a href="#로드맵">로드맵</a> ·
  <a href="#설계-문서-및-컴플라이언스">컴플라이언스</a>
</p>

</div>

---

> [!WARNING]
> **공식 도메인 및 사칭 사이트 주의 안내**
>
> **[https://dive.makeup](https://dive.makeup)** 은 Dive Makeup의 **유일한** 공식 웹사이트이며, **[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** 이 **유일한** 공식 소스 저장소 및 배포 채널입니다.
>
> `divemakeup.cn`, `divemakeup.com` 및 기타 유사 도메인은 **본 프로젝트와 전혀 무관**하며 악성코드, 변조된 설치 파일 또는 사기 위험이 있을 수 있습니다. 반드시 [GitHub Releases](https://github.com/web-casa/divemakeup/releases) 또는 공식 사이트 [https://dive.makeup](https://dive.makeup) 에서만 다운로드하고 `SHA256SUMS.txt`를 확인하세요.

## 소스 공개 Skydive 대안을 찾고 계신가요?

**OpenAI Skydive**가 선보인 실시간 화면 주석과 음성 데스크톱 가이드 워크플로를 좋아하지만 **Windows 10/11 및 Linux 지원**, **macOS 14+ 호환성**, **소스 코드 감사 가능성**, 또는 **BYOK(개인 API 키 사용) 및 내장 로컬 모델 기반 $0 튜터링**이 필요하다면 **Dive Makeup**이 바로 그 목적을 위해 클린룸 방식으로 처음부터 설계된 대안입니다.

| 비교 항목 | OpenAI Skydive (독점 소프트웨어) | Dive Makeup v0.7.12 (소스 공개 대안) |
| :--- | :--- | :--- |
| **지원 OS** | 출시 기준 macOS 26+ 전용 | **macOS 14+ (`arm64`/`amd64`)**, **Windows 10/11 (`amd64`/`arm64`)**, **Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **라이선스 및 런타임** | ChatGPT 내장 클로즈드 클라이언트 | **100% 클린룸 MITNC-1.0** (`LicenseRef-MITNC-1.0`, 소스 공개) 순수 Go + MyGo `v1.0.0-beta.14` 네이티브 GPU (~30 MB RSS, Electron/WebView 없음) |
| **모델 및 비용** | ChatGPT Pro / Business Premium 종속 | **Master-Detail 2단 모델 스튜디오 + 5백엔드 로컬 엔진** — 실시간(Qwen Omni, Gemini Live, OpenAI `gpt-realtime-2.1`, Doubao, Custom), L1 의사결정, L2 그라운딩(AX/UIA + SoM + VLM), L3 플래너, 내장 / Ollama / LM Studio / Lemonade / oMLX |
| **데스크톱 스킬** | 폐쇄형 워크플로 | **13개 공식 서명 시각 스킬**([`dive.makeup/ko/skills`](https://dive.makeup/ko/skills)) — MITNC-1.0(`v0.6.0`–`v0.7.6`은 기존 Apache-2.0), 읽기 전용(`guide_only` / `L0`), 무스크립트, 오프라인 Ed25519 서명·`agentskills.io` `SKILL.md` 호환·**Record a Skill** |
| **기본 권한 경계** | 높은 권한의 데스크톱 자동화 | **기본 M1 읽기 전용** (OS 쓰기 패키지 미링크, M1.5 쓰기 명시적 동의, 클라우드 AI 데이터 공유 동의 게이트, **S01–S32** 보안 매트릭스) |
| **에이전트 연동** | 폐쇄형 런타임 | **MCP 2.0 (`stdio` + 루프백 HTTP/SSE)**, Observe-First 가드, `<15ms` 선점 중지, LIFO `ActionJournal` 실행 취소, SQLite WAL VFS |

---

## 제품 스크린샷

아래 스크린샷은 모두 실제 macOS(2× Retina CoreText) 및 Windows 11 24H2(Direct3D 11) 환경에서 실행된 Dive Makeup `v0.7.12` 화면을 직접 캡처한 것입니다.

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/macos-real-desktop.png" width="100%" alt="실제 macOS 데스크톱의 Dive Makeup LiveBar" />
      <br /><sub><strong>실제 macOS (2× Retina)</strong> — 네이티브 메뉴 막대 + 플로팅 클릭 안전 LiveBar 및 제어 센터</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/windows-real-desktop.png" width="100%" alt="실제 Windows 11 24H2 데스크톱의 Dive Makeup" />
      <br /><sub><strong>실제 Windows 11 24H2 (D3D11)</strong> — 완전 투명 플로팅 아일랜드 + 최소 권한 온보딩</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/onboarding-models.png" width="100%" alt="Dive Makeup 대칭 2+2 모델 설정 온보딩" />
      <br /><sub><strong>대칭 2+2 모델 설정 (신규)</strong> — 멀티 모델 AI 플랫폼, 읽기 전용 CLI 구독 브리지, 5백엔드 로컬 LLM 및 API 키</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/skills-practice.png" width="100%" alt="Dive Makeup 8개 언어 데스크톱 스킬 및 연습" />
      <br /><sub><strong>8개 언어 데스크톱 스킬 및 연습 (신규)</strong> — 13개 공식 서명 시각 스킬 + Record a Skill</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-cli-bridge.png" width="100%" alt="Dive Makeup 읽기 전용 CLI 구독 브리지" />
      <br /><sub><strong>CLI 구독 브리지 (신규)</strong> — 검증된 읽기 전용 Codex, OpenCode, Claude Code, Pi 및 Tier-2 CLI (Direct 빌드)</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-models.png" width="100%" alt="Dive Makeup 모델 및 키 제어 센터" />
      <br /><sub><strong>2단 마스터 모델 스튜디오 (필수 기본 모델)</strong> — Qwen3.8 Omni · Gemini 4 Live · OpenAI Realtime · Doubao-Seed-Realtime-1.0 · Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-decision.png" width="100%" alt="L1/L2/L3 역할 라우팅 화면" />
      <br /><sub><strong>역할 라우팅 (L1 / L2 / L3)</strong> — 의사결정·시각 그라운딩·심층 계획·음성을 독립적으로 라우팅</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-local-engine.png" width="100%" alt="Dive Makeup 5백엔드 로컬 엔진 (내장 llama-server / Ollama / LM Studio / Lemonade / oMLX)" />
      <br /><sub><strong>통합 5백엔드 로컬 엔진</strong> — 관리형 <code>llama-server</code> (Thin / Bundled) + Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-grounding.png" width="100%" alt="OS 키체인 연동 10개 플랫폼 API 키 보관함" />
      <br /><sub><strong>10개 플랫폼 OS 키체인 보관함</strong> — 통합 자격 증명 저장소 + 공급자별 연결 테스트</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-permissions.png" width="100%" alt="멀티 디스플레이 권한 설정 화면" />
      <br /><sub><strong>화면 및 권한</strong> — 디스플레이별 시각적 카드로 명시적 권한 부여</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/isolated-approval.png" width="100%" alt="M1.5 460×280 안전 코너 격리 승인 창" />
      <br /><sub><strong>460×280 안전 코너 격리 승인 창</strong> — <code>MsgApprovalWindowBounds</code> 동기화 + 350ms 무장 클릭</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/replay-timeline.png" width="100%" alt="네이티브 GPU 리플레이 타임라인" />
      <br /><sub><strong>네이티브 GPU 리플레이 타임라인</strong> — 민감정보 제거된 감사 단계별 오버레이 동기 재생</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>추가 2× Retina 화면 (온보딩, 오프라인 샌드박스, 개인정보 보호 및 일반 설정)</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/onboarding-welcome.png" width="100%" alt="Dive Makeup 온보딩 시작 마법사" />
      <br /><sub><strong>간편한 초기 안내</strong> — M1 읽기 전용 튜터 소개 및 오프라인 연습 샌드박스 바로 시작</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/onboarding-practice.png" width="100%" alt="Dive Makeup 오프라인 연습 샌드박스" />
      <br /><sub><strong>내장 오프라인 연습 샌드박스 3종</strong> — API 키 없이 즉시 화면 원형 가이드 체험</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-privacy.png" width="100%" alt="개인정보 보호 및 예산 가드레일" />
      <br /><sub><strong>개인정보 및 예산 가드레일</strong> — 비밀번호 관리자 자동 일시정지, Private Mode 및 일일 지출 한도</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/ko/control-center-general.png" width="100%" alt="Dive Makeup 일반 설정 (8개 언어, 테마, LiveBar 위치 및 단축키)" />
      <br /><sub><strong>일반 설정</strong> — 8개 언어 전환, 라이트/다크/시스템 테마, LiveBar 위치 및 전역 단축키</sub>
    </td>
  </tr>
</table>

</details>

---

## v0.7.12 주요 업데이트

`v0.7.12`는 **3계층 브라우저 지정 `open_url` 라우팅**, **`One window only` URL 범위 잠금 강화**, **macOS `proc_pidpath` 로캘 비의존 창 감지**, **HTTP `413` 적응형 스크린샷 재시도** 및 **네이티브 `node24` CI/Release 파이프라인**을 제공하며 `v0.7.11`을 이어갑니다.

| 핵심 축 | v0.7.12 개선 사항 |
| :--- | :--- |
| **3계층 브라우저 지정 `open_url` 라우팅** | Planner(HTTP + CLI Bridge), MCP `divemakeup_propose_action`, 0-Token 마이크로 명령에서 명시적 `domain.Action.App`(`ActionOpenURL` 전용)을 지원합니다. `SafetyBroker` 잠금 검증 전면 브라우저 상속(`1 A`)과 `CheckpointState` 기반 `LastOpenedBrowser` 기억, 다단계 후속 절을 거부하는 전체 앵커 `^...$` 복합 마이크로 명령을 포함합니다. |
| **단일 창 잠금 및 신뢰 브라우저 실행** | `windowLock` 활성화 시 `ActionOpenURL`도 `ErrWindowLockActionOutsideScope`로 차단합니다. `ValidateOpenURLTarget`이 원본 `"`와 `\`를 거부(`%22` 유지)하며, macOS `/usr/bin/open -b &lt;BundleID&gt;`, Windows `HKLM`/고정 경로(`HKCU`/`LookPath`/재분석 지점 차단), Linux `EvalSymlinks` 비동기 신뢰 경로 실행을 적용합니다. |
| **로캘 비의존 창 감지** | macOS 읽기 전용 `proc_pidpath` + `Info.plist` `CFBundleIdentifier` 해석(`(pid, startNano)` 캐시, `NSRunLoop` 불필요, 비공개 SPI 없음)으로 한국어/중국어/독일어/일본어 환경에서도 브라우저 감지가 안정적입니다. Linux X11은 `/proc/&lt;pid&gt;/exe`를 캐시합니다. |
| **HTTP `413` 적응형 스크린샷 재시도** | OpenAI 호환 / Anthropic 호환 / OpenAI Responses 3개 Planner에서 HTTP `413` 수신 시 최대 1회 순수 Go JPEG 품질 저하·축소 재시도를 수행하고 축소 시 좌표를 자동 역투영합니다. |
| **네이티브 `node24` 워크플로 &amp; Gate 0** | 4개 GitHub Actions 워크플로를 모두 네이티브 `node24`(`checkout@v7`, `setup-go@v7`, `upload-artifact@v7`, `download-artifact@v8`)로 업그레이드하고 `release.yml`이 태그를 체크아웃해 `docs/releases/${TAG}.md`를 그대로 사용(`..` 차단, 셸 보간 없음)하며 Gate 0 자체 테스트를 추가했습니다. |

<details>
<summary><strong>v0.7.11 주요 업데이트 (음성 입력 &amp; 실시간 재연결 개편, Issue #18 브라우저 &amp; macOS 안정성)</strong></summary>

`v0.7.11`은 **음성 입력 및 실시간 재연결 전면 개편**과 **GitHub Issue `#18` 브라우저 및 macOS 데스크톱 자동화 안정성 강화**를 제공하며, `v0.7.10`의 전이중 음성 4종 가드, 9라인 스크롤 검증, 창 범위 잠금, MCP Observe-First, `SenseVoice-Small int8` 및 **`MITNC-1.0`**을 이어갑니다.

| 핵심 축 | v0.7.11 개선 사항 |
| :--- | :--- |
| **하이브리드 탭-투-토크 &amp; 홀드-투-토크 음성** | `LiveBar`에서 짧은 클릭(`&lt;300ms`)으로 포커스 전환 후에도 유지되는 연속 청취(45초 `MaxTogglePTTDurationSec` 워치독 + 무음 VAD), 길게 누르기(`&gt;=300ms`)로 떼면 전송되는 푸시-투-토크를 모두 지원합니다. 제어 실행 대기 상태에서도 파란색 `[🎤]` 버튼이 항상 유지됩니다. |
| **3단계 음성 피드백 &amp; 투명한 재연결** | **음성 준비 중 → 실시간 파형 듣기 → 음성 인식 중** 3단계 표시로 첫 단어 잘림과 발화 후 공백을 제거했습니다. Qwen Omni / OpenAI Realtime / Gemini Live / Doubao의 유휴 WebSocket을 조용히 회수하고 필요 시 자동 재연결하며, 재시도 시 제어 센터의 미저장 초안을 자동 동기화하고 Bailian/Qwen 키 폴백 및 `IssueCaptureTransientBusy`와 `IssueNetworkDisconnected`를 엄격히 분리합니다. |
| **Planner 별칭 정규화 &amp; 원자적 마이크로 배치(`#18`)** | HTTP 및 CLI Bridge 공통 별칭 폴백(`url`/`href`/`app`/`app_name`/`target`/`value` → `text`, 원본 `ValidateOpenURLTarget`/`ValidateOpenAppTarget` 검증 적용), `SafetyBroker` 전달 전 전체 배치 사전 검증 및 최대 2회 무스크린샷 스키마 복구 재시도. |
| **비잠금 `ErrObservationChanged` 재시도(`#18`)** | `Observer`가 `capMu` 잠금을 해제하고 `60ms → 110ms → 160ms` 백오프로 재시도하며, 개인정보 차단(`ErrCaptureBlockedSensitive`)은 즉시 fail-closed로 중단하고 `coldRetryUsed` 소비 순서를 수정했습니다. |
| **macOS 스테이지 매니저 &amp; 차단 모드 대응(`#18`)** | `WindowManager`/`Dock` 셸 레이어를 제외하고 최소 권한 `"desktop"` 실행 라우팅(비포인터 `ActionOpenApp`/`ActionOpenURL`/실행 단축키만 허용, 포인터 동작은 fail-closed) 및 2연속 `WindowID` + `Bounds` 안정 검증을 지원합니다. 차단 모드용 `AXFrontmost` 폴백과 5행 자가 진단의 읽기 전용 `LDMGlobalEnabled` 점검을 추가했습니다. |
| **`220ms` 비동기 클릭 재샘플링 &amp; 회로 차단(`#18`)** | 비-L3 일반 클릭은 화면 변화가 없을 때 `220ms` 후 1회 재샘플링하며, 소프트 무변화 계속(`OutcomeSubmittedUnverifiedContinued`)과 반복 좌표 방지 안내 후 연속 미변화 시 `RunPausedUnchangedScreen`으로 안전 정지합니다. |

</details>

<details>
<summary><strong>v0.7.10 주요 업데이트 (전이중 음성 가드, 9라인 스크롤 검증, 창 잠금, MCP Observe-First &amp; SenseVoice-Small)</strong></summary>

## v0.7.10 주요 업데이트

`v0.7.10`은 **전이중 음성 4종 가드**, **9라인 방향 스크롤 검증 및 120ms 안정화**, **`One window only` 범위 잠금 및 5행 `Check my computer` 자가 진단**, **청크 입력 물리 키 양보 및 Windows `GetWindowBand` UAC 양보**, **MCP Observe-First(`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`)·쿨다운 폴백·세션 비용 HUD·OpenAI `Priority` 티어**, 그리고 **`SenseVoice-Small int8`(~166 MB) 오프라인 음성 인식**을 추가하며, `v0.7.9`의 4모드 안전, 60fps 커서 동반자, OpenCode Go 프리셋 및 **`MITNC-1.0`**을 이어갑니다.

| 핵심 축 | v0.7.10 개선 사항 |
| :--- | :--- |
| **전이중 음성 4종 가드** | 작업 실행 중 추측성 오디오/전사 게이팅(`MaxSpeculativeAudioFrames=125` / `MaxSpeculativeTranscriptChunks=512`), 맞장구 볼륨 더킹(`AudioDuckGain=0.15`), 정직한 실패 안내 및 발화 시작 가드(onset guard)로 핸즈프리 끼어들기를 안정화. |
| **9라인 방향 스크롤 검증 &amp; 120ms 안정화** | 병렬 9개 스캔라인 픽셀 상관 분석(`verified` / `reversed` / `no_directional_shift` / `inconclusive_low_contrast`)과 120ms 스크롤 후 안정화 확인으로 무반응·역방향 스크롤을 즉시 탐지. |
| **`One window only` 잠금 &amp; 5행 자가 진단** | `RoleLauncher` 전용 `ipc.MsgSetWindowLock`으로 실행을 현재 대상 창에만 고정(`full_auto`에서도 `open_app`, 창 전환, `Alt+Tab`/`Cmd+Tab` 차단, 정제된 `locked_app_label`만 노출)하고 5행 `Check my computer` 자가 진단으로 빠르게 문제를 확인. |
| **청크 입력 물리 키 양보 &amp; `GetWindowBand` UAC 양보** | 물리 키 중단 추적(`DispatchedRunes`, `ProgressUnconfirmed`, 의미적 재전송 방지) 기반 청크 텍스트 입력 및 Windows `GetWindowBand` 고권한/UAC 프롬프트 감지·안전 양보. |
| **MCP Observe-First, 쿨다운, 비용 HUD &amp; OpenAI `Priority`** | 9번째 MCP 도구 `divemakeup_observe`로 30초 일회용 `obs-...` 토큰 발급(`full_auto`에서도 개인정보 마스킹 강제) + `observe: true` 인라인 후속 관찰, `--print-mcp-config --mcp-host antigravity|agy|claude|cursor|codex|opencode|all`, 일시 오류 쿨다운 폴백(HTTP 429/502/503/504/529·타임아웃), 나노달러 세션 비용 HUD 및 OpenAI `Priority` 티어 지원. |
| **`SenseVoice-Small int8` (~166 MB) 오프라인 음성** | SHA-256 고정 `sherpa-onnx`(`v2.0.4`, `Apache-2.0`) 제로 포트 다국어 로컬 STT 모델(Direct 빌드 전용, MAS/MSStore 비활성화). |

</details>

<details>
<summary><strong>v0.7.9 주요 업데이트 (4모드 안전, 60fps 커서 동반자, OpenCode Go &amp; #16/#17/#18 수정)</strong></summary>

`v0.7.9`는 **4모드 작업 안전(`Full Auto` VM 전용 + 마찰 없는 `AI Auto` + 플로팅 바/승인 창 인라인 전환기)**, **Opensky / Freefall 60fps 마우스 추적 AI 커서 동반자**, **Windows 11 MSIX 및 멀티 인스턴스 `--mcp-stdio` 풀 하드닝(`#16`)**, **네이티브 OpenCode Go 멀티모델 프리셋 및 추론 모델 호환성(`#17`)**, 그리고 **macOS 승인 후 포커스 복구·패치 허용 오차·트랙패드 클릭 하드닝(`#18`)**을 추가하며, `v0.7.8`의 10x Skydive 엔진, 통합 원바 UX, FluidCursor, 실시간 음성 실행 및 **`MIT + NO CLAUDE License (MITNC-1.0)`**을 이어갑니다.

| 핵심 축 | v0.7.9 개선 사항 |
| :--- | :--- |
| **4모드 작업 안전 &amp; 인라인 전환기** | VM·샌드박스 전용 **`Full Auto`(`full_auto`)** 등급: 터미널, 설치, 삭제, 앱 간 작업, 비마스킹 VM 비밀번호/관리자 프롬프트에서 승인 팝업 100% 제로(키 입력 오작동 방지용 물리 포인터 확인 가드 적용, `&lt;15ms` `Esc` / `[■ 중지]` / 음성 `"stop"` 긴급 정지 및 OS 잠금 화면 fail-closed 보호 유지). 마찰 없는 **`AI Auto`(`relaxed_safe`)**: 일상 앱·브라우저 열기(`open_app "Safari"`, `Notes`, `VS Code`), 창 전환(`Cmd+Tab` / `FocusWindow`), 탭 닫기(`Cmd+W`), 멀티 앱 클릭이 웹 오염 세션에서도 팝업 없이 진행되며 실제 셸/터미널, 결제, 파괴적 삭제, 비밀번호 관리자, 앱 완전 종료 시에만 확인. **플로팅 바 설정 첫 화면**과 **독립 `dive-approval` 대화상자 내부**에 원클릭 4모드 선택기(`Full Auto | AI Auto | Ask First | Read-Only`) 탑재(8개 언어 반응형 현지화). |
| **60fps 마우스 추적 AI 커서 동반자** | macOS, Windows, Linux 기본 내장 60fps 마우스 추적 AI 커서 동반자: AI가 사고·실행하는 동안 발광 화살표 + 2D FluidCursor 혜성 리본 + 실시간 단계 필(`Thinking...` / `Click` / `Typing` / `✓`)이 커서를 따라가며 대상 컨트롤로 부드럽게 이동(무커서 macOS `AXPress` 직접 클릭 포함), `28ms` 고속 시각 폴링 및 유휴 시 완전 숨김(`0%` 유휴 부하). |
| **Windows 11 MSIX &amp; `--mcp-stdio` 풀 하드닝(`#16`)** | MSIX `Wcifs` 가상화 `%LOCALAPPDATA%\Temp` 내 `AF_UNIX` 소켓에 대한 핸들 없는 Win32 `FindFirstFile` 리파스 태그 검증, 동시 MCP 호스트 연결 풀과 Dive Makeup GUI 간 잠금 충돌을 없애는 세션별 격리 SQLite/`InputLedger` 상태 디렉터리(`--data-dir` / `DIVE_DATA_DIR` 지원), 1000Hz Windows 마우스 훅 큐 내성 강화. |
| **OpenCode Go 프리셋 &amp; 추론 모델 호환성(`#17`)** | 네이티브 **OpenCode Go**(`opencode.ai/inference/go/v1`) 멀티모델 AI 플랫폼 프리셋(`deepseek-v4.1-flash`, `glm-5.4`, `kimi-k3.1-pro`, `minimax-m4`, `qwen3.8-flash` 및 사용자 지정 모델); Classic Planner, Realtime/Custom Tutor, L1 결정, L2 시각 그라운딩, TurnJudge 및 연결 프로브 전반에 익명 세션별 `x-opencode-session` 라우팅 헤더 자동 부여; 모델 인식형 추론 억제(`thinking: {"type": "disabled"}`, 상시 추론 모델은 `reasoning_effort: "low"` 자동 폴백, `&lt;think&gt;` 블록 제거, 2048 토큰 예산 및 45s 플래너 타임아웃); 텍스트 전용 모델의 텍스트 + Top-40 AX 컨트롤 자동 폴백. |
| **macOS 승인 후 포커스 복구·패치 허용 오차 &amp; 트랙패드 하드닝(`#18`)** | 포커스 복구 RPC 전 `dive-approval` 즉시 닫기; 엄격한 창 인스턴스 및 경계 검증을 유지한 승인 후 `TargetRevision` 포커스 바운스 복원력; 1-LSB SHA-256 타이틀바 색조 변화 오탐을 방지하는 `240x108` RGB 픽셀 패치 검증(승인 후 90ms 리페인트 대기 포함); 승인 대화상자 내부 한정 트랙패드 미세 드래그 제외. |

</details>

<details>
<summary><strong>v0.7.8 주요 업데이트 (10x Skydive 실행 엔진, FluidCursor 2D 혜성 모션 &amp; 실시간 음성 실행)</strong></summary>

`v0.7.8` *(`v0.7.7`을 통합하여 바로 출시)*은 **10배 빠른 즉시 사용형 Skydive 실행 엔진**, **FluidCursor 2D 혜성 꼬리 모션 및 발화 후 0ms 시각 피드백**, **실시간 음성 실행·`<30ms` 로컬 음성 정지·명확화 재개**, 그리고 **macOS / Windows / Linux 심층 크로스플랫폼 하드닝**을 **`MIT + NO CLAUDE License (MITNC-1.0)`**으로 제공합니다.

| 핵심 축 | v0.7.8 개선 사항 |
| :--- | :--- |
| **10x Skydive 실행 엔진** | Broker 감사 `open_url` / `open_app` (`<100ms` 직접 이동), 단일 턴 마이크로 배치(`actions[1..4]`), 실시간 Top-40 AX 컨트롤 인덱스 및 정확한 `element_id` 타기팅, 다중 신호 `PostVerifier`, 무변화 루프 차단기, 스크롤 후 안정화 대기, 단일 키 비전 기본값(Bailian/Gemini/OpenAI/OpenRouter/SiliconFlow/GLM `Planner.SendImage = true`, OpenRouter 업스트림 동의 안내 포함). |
| **FluidCursor 2D 혜성 모션 &amp; 0ms 피드백** | 발화/Enter 직후 `0ms` 회전 270° 아이스블루 사고 스캔 링, 속도 연동 2D 혜성 꼬리 융합(`240–1050 px/s`), 5종 의미론적 커서(`Thinking`/`Arrow`/`PressPulse`/`IBeam`/`ScrollChevron`), 차분한 상단 중앙 제어권 안내 토스트(유휴 스팸 제로), 실험적 Windows Direct System FluidCursor. |
| **실시간 음성 실행 &amp; 음성 정지** | Qwen Omni &amp; OpenAI Realtime `0ms` 음성 실행(`input_audio_transcription` + `item_id` 격리), `<30ms` 로컬 8개 언어 음성 정지(`"停" / "stop"`), 1턴 모호성 확인 및 재개, 원클릭 로컬 Whisper 음성 폴백, 메뉴 막대 실시간 타이머. |
| **통합 원바 UX·마우스 공존·`<250ms` 마이크로 명령** | 단일 플로팅 바 호출(`호출 = 듣기 + 입력`, 타이핑 시 마이크 자동 중지)과 적응형 로컬 Speak-and-Go VAD(짧은 명령 `~340ms` / 문장 `~920ms` 자동 전송), 전송 즉시 대상 창으로 포커스 반환 및 고정 `중지` 슬롯 유지, 실패 시 원래 프롬프트를 유지한 자동 재오픈; 기본 `coexist` 마우스 공존 모드(우발적 미세 이동 무시, `Esc`/키보드/클릭/드래그/휠/음성 `"stop"`은 `<15ms` 선점, 제어 센터에서 `strict` 선택 가능); macOS 무커서 `AXPress` 직접 클릭 및 서식 보존 안전 클립보드 빠른 붙여넣기(`NSPasteboard` / Win32); `<250ms` 0토큰 마이크로 명령(스크롤, 15초 맥락 `"조금 더 / 되돌리기"`, 단일 URL/앱 열기, 안전 브라우저 단축키), `"번호 표시"`(데스크톱·Safari `AXWebArea` `1..24` 비동기 번호 오버레이 및 `"2 클릭"`)와 부드러운 브라우저 내 `AI 자동` 실행(결제·삭제·비밀번호·앱 전환/터미널 권한 상승은 L3 물리 승인 하한 유지). |
| **크로스플랫폼 하드닝 &amp; MITNC-1.0** | macOS ScreenCaptureKit 앱 수준 자체 제외(`excludingApplications`, 자가 오염 오탐 제거), macOS 비-US 키보드 레이아웃(`UCKeyTranslate`: AZERTY/QWERTZ/Dvorak) 및 세분화된 권한 원인 전파, Windows 듀얼 모니터 포커스 대기, Linux 순수 Go Wayland(`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal + X11 `XTEST`) &amp; `evdev` 물리 제어권 가드, **`MITNC-1.0`** 전환. |

</details>

<details>
<summary><strong>v0.7.6 주요 업데이트 (AI 자동 조작 기본값, 원클릭 모드 전환기 &amp; 보안 강화)</strong></summary>

`v0.7.6`는 **직접 빌드 기본값을 AI 자동 조작 모드로 전환**하고, 모든 화면에 **원클릭 모드 전환기**를 배치하며, 실행 모드 **자동 스크린샷 지원**, **macOS 손쉬운 사용 및 입력 모니터링 원클릭 안내**, 그리고 **보안 및 정책 일관성 강화**를 제공합니다.

| 핵심 축 | v0.7.6 개선 사항 |
| :--- | :--- |
| **AI 자동 조작 기본값 (직접 빌드)** | `controlled_exec` + `ApprovalTierRelaxedSafe`로 바로 시작하면서도 `SafetyBroker`의 우회 불가능한 안전 하한(비밀번호, 결제, 삭제/전송, 창 닫기, 터미널 Enter, 마우스 제어권 회수, `Esc` 긴급 정지)을 유지하며, Mac App Store 빌드는 엄격한 읽기 전용을 유지합니다. |
| **전 화면 원클릭 모드 전환기** | LiveBar·QuickInput 컴팩트 모드 배지, QuickSettings 3단 전환기(`AI 자동` / `승인` / `읽기 전용`), 제어 센터 `Execution Mode &amp; Safety` 카드(재시작 후 유지되며 기존 `strict`/`standard` 등급을 임의로 완화하지 않음). |
| **실행 모드 자동 스크린샷 지원** | `vendor_fallback` 및 `config.provider.custom`이 로컬 루프백 추론 또는 `&lt;provider&gt;:screen` 범위 동의 시 스크린샷을 자동 전송합니다(중복 `Planner.SendImage` 토글 제거, `ax_only` 엄격 준수). |
| **macOS 권한 원클릭 이동 및 재시도** | LiveBar, QuickInput, QuickSettings, 제어 센터의 배너에서 허용 목록 기반 `dive-launcher` IPC로 macOS 시스템 설정(`Privacy_Accessibility` / `Privacy_ListenEvent`)을 바로 열고 즉시 재시도합니다. |
| **보안 및 하드닝** | `executor.Execute` 전 원자적 `policyRevision` 전달, 손상된 설정 fail-closed 복구, `--mcp-stdio` 저장된 `approval_tier` 반영, 핫 스위치 오류 시 `reconcileBrokerTier`, 단일 진실 공급원 `ClassifyRemoteAIProviderID` 공유. |

</details>

<details>
<summary><strong>v0.7.4 주요 업데이트 (로고형 AI 액션 커서 &amp; 270° 가이드 링)</strong></summary>

`v0.7.4`는 **로고와 조화를 이루는 AI 액션 커서 &amp; 270° 가이드 링**을 도입하여 M1 읽기 전용 튜터/스킬 고스트 커서와 M1.5 실시간 실행 피드백을 통합하고, 8개 언어 4단계 모션 설정과 제로 평문 입력 배지를 제공합니다.

| 핵심 축 | v0.7.4 개선 사항 |
| :--- | :--- |
| **로고형 AI 커서 &amp; 270° 링** | 브랜드 로고 기하 구조에서 파생된 벡터 커서와 270° 가이드 링을 M1 고스트 커서와 M1.5 실시간 실행 피드백에 공통 적용. |
| **제로 평문 입력 &amp; 8개 언어 배지** | 텍스트 입력은 항상 `입력 중` 배지만 표시(평문/비밀값 비노출). 상태 배지(`대기 중`, `미승인`, `직접 제어 중`) 및 안전한 단축키 칩을 8개 언어로 지원. |
| **4단계 모션 강도 제어** | 설정 및 빠른 설정에서 `시스템 설정` / `전체` / `절제` / `끄기` 즉시 전환, 오래된 Epoch 차단, 종료 TTL 자동 해제 및 정지 시 `0ms` 즉시 초기화 지원. |

</details>

<details>
<summary><strong>v0.7.3 주요 업데이트 (Linux M1 네이티브 캡처 및 추론 모델 수정)</strong></summary>

`v0.7.3`은 **Linux M1 네이티브 읽기 전용 화면 캡처(Issue #14, `purego`, `CGO_ENABLED=0`)**, **전 플랫폼 유휴 상태 마이크 자동 시작**, **프록시/보안/추론 모델 수정**을 제공합니다(Linux M1.5 제어 실행은 Preview / 계획 중, macOS·Windows는 전체 M1.5 지원):

| 핵심 축 | v0.7.3 개선 사항 |
| :--- | :--- |
| **Linux M1 네이티브 캡처 (Issue #14)** | Wayland(`org.freedesktop.portal.ScreenCast` + PipeWire + `restore_token` + D-Bus 화면 잠금 확인) &amp; X11(`libX11` + `libXrandr` + 자창/민감 창 마스킹), 100% `CGO_ENABLED=0`. 배포물은 `-preview` 접미사 유지. |
| **마이크 자동 시작 &amp; 프록시/업데이트** | 유휴 상태 마이크 클릭 시 잘못된 `"Sensitive Settings Changed"` 없이 세션 시작; OpenAI/Custom/Doubao에 `http.ProxyFromEnvironment` 추가; GitHub 403/429 제한 시 비인증 HTML 리디렉션 폴백. |
| **보안 &amp; 추론 모델 수정** | 한글 필러(`U+115F`/`U+1160`/`U+3164`/`U+FFA0`) 승인 이스케이프/워크플로 차단; `TurnJudge`(`512`/`128`) &amp; VLM(`512`) `max_tokens` 확장; UTF-8 BOM 허용; Gemini Live `mediaResolution`; `cloudflare/circl v1.6.3`. |

---

## v0.7.2 주요 업데이트

`v0.7.2`는 **Windows 11 완전 투명 플로팅 아일랜드 &amp; MiniOrb 합성(DWM 아크릴 슬랩/잔상 제거)**, **프로브 전 `WDA_EXCLUDEFROMCAPTURE` 활성화**, **AB-BA 교착 상태 제거**를 제공하며, `v0.7.1`의 **대칭 2+2 모델 설정**, **10개 플랫폼 OS 키체인 보관함**, **8개 언어 데스크톱 스킬**, **Broker 동기화 `460×280` 안전 코너 격리 승인**을 통합합니다:

| 핵심 축 | v0.7.1 – v0.7.2 구현 사항 |
| :--- | :--- |
| **260×44 플로팅 아일랜드 + 44×44 MiniOrb** | 부드러운 자유 드래그와 **Windows 11 완전 투명 합성**(DWM 아크릴 슬랩·잔상 제로) 및 **macOS 26 Tahoe** 지원, 접이식 `44×44` MiniOrb와 `368px` 빠른 설정 `IslandSheet` 결합. |
| **대칭 2+2 모델 설정 온보딩** | 4단계 온보딩에서 **멀티 모델 AI 플랫폼 / 읽기 전용 CLI 구독 브리지(Direct 빌드) / 5백엔드 로컬 LLM / 표준 API 키** 중 선택하며 역할별 추천 모델 칩과 사용자 정의 모델 ID를 지원합니다. |
| **10개 플랫폼 OS 키체인 보관함** | **Zhipu BigModel**, **ModelScope**, **Vercel AI Gateway**, **AMD Lemonade**, **Apple oMLX**를 포함한 10개 플랫폼 통합 키체인 보관함과 **Ollama / LM Studio 사용자 지정 루프백 포트** 영구 저장을 지원합니다. |
| **13개 공식 데스크톱 스킬 (8개 언어 UI)** | 통합 **스킬 및 연습** 패널의 13개 공식 스킬을 **8개 UI 언어**로 현지화하면서 **정식 영어 `SKILL.md` 정의**와 **공식 출처 격리**를 유지합니다. |
| **보안 및 안정성 강화** | Broker 동기화 **`460×280` 안전 코너 격리 승인 창**(`MsgApprovalWindowBounds`), **프로브 전 Windows `WDA_EXCLUDEFROMCAPTURE` 활성화**, **AB-BA 교착 상태 제거**, **8개 언어 UAC 및 시스템 고정 Polkit 개인정보 보호 하한**, 정규식 없는 전체 문자열 **`RedactUserHomePath`**, 표준 **`Apache-2.0` `LICENSE`** 적용. |

</details>

<details>
<summary><strong>v0.7.0 기반 주요 사항 (플로팅 아일랜드 · 10개 플랫폼 레지스트리 · Issues #11 &amp; #12)</strong></summary>

`v0.7.0`은 **새로 설계된 플로팅 아일랜드(`260×44` LiveBar + `368px` IslandSheet + 8행 빠른 설정)**, **4단계 온보딩 및 1+3 AI 설정**, **10개 플랫폼 단일 키 레지스트리 &amp; 프로세스 외부 읽기 전용 CLI 구독 브리지**, **실시간 오디오 RMS 마스코트 &amp; 차세대 오버레이 모션**, 그리고 **8개 언어 기본 응답 및 macOS 디스플레이 인증 수정(Issues #11 &amp; #12)**으로 일상적인 데스크톱 경험을 새롭게 정의합니다:

| 핵심 축 | v0.7.0 구현 사항 |
| :--- | :--- |
| **플로팅 아일랜드 &amp; 8행 빠른 설정** | 상시 접근 가능한 **`260×44` 비포커스 플로팅 LiveBar**(`44×44` 미니 오브로 축소, 화면 가장자리 부드러운 스냅 흡착, `IslandSheet` 확장 시 자동 숨김으로 이중 바 중복 제거)와 포커스 가능한 **`368px` 반투명 유리 `IslandSheet`**(동적 응답 높이), **8행 즉시 적용 빠른 설정 드로어**(`Your AI`, `Desktop Skills`, `Voice & Sound`, `Safety`, `Access`, `Shortcut`, `Show in / Open at login`, 실시간 `Custom Instructions` 및 `What you can say`를 포함한 `More`), **13개 지연 제로(`0ms`) M1 안전 로컬 명령**(EN/ZH), 중복 제거된 네이티브 트레이/메뉴 막대 메뉴를 제공합니다. |
| **4단계 온보딩 &amp; 1+3 AI 설정** | **`720×596` Deep-Dive Gauge** 선형 4단계 가이드: `환영`(시뮬레이션 미리보기 및 3초 오프라인 샌드박스) → `권한`(Finder 표시 및 텍스트 전용 모드) → `AI 선택` 1+3 피커(언어 맞춤 히어로 카드: 중국어는 Alibaba Cloud Bailian / 영어 등은 Google Gemini 4 Live, 백그라운드 로컬 모델 다운로드, **10개 플랫폼 API 키 레지스트리**, **키 없는 CLI 구독 브리지**) → `연습` 코치 카드 및 통합 `CmdOrCtrl+Shift+Space` 단축키. |
| **10개 플랫폼 키 레지스트리 &amp; CLI 브리지(`!mas && !msstore`)** | 통합 트랜잭션 **10개 플랫폼 단일 키 레지스트리**(`Bailian/DashScope`, `Google Gemini`, `OpenAI`, 듀얼 키 분리 `Volcengine Doubao`, `DeepSeek`, `Zhipu BigModel`, `ModelScope`, `OpenRouter`, `Vercel AI Gateway`, IPv6 IMDS 제외 옵트인 `AllowLANPlaintextHTTP` 지원 `Custom/LAN`). `cmd/dive-runtime` 내 프로세스 외부 읽기 전용 **CLI 구독 브리지**(`Codex App-Server`, `OpenCode ACP`, `Claude Code`, `Pi RPC`, Tier-2 ACP)는 `MsgCLIBridge`(`RoleUI` 전용) 뒤에 격리되며 Mac App Store(`-tags=mygo_appstore,mas`) 및 Microsoft Store(`-tags=msstore`) 빌드에서 완전히 제외됩니다(Gate 7: 스토어 바이너리 내 `os/exec` 제로). |
| **실시간 오디오 RMS · 에코 방지 효과음 · 오버레이 모션** | 락프리 원자적 오디오 RMS 사이드탭이 **9상태 표현형 마스코트 및 실시간 파형**을 구동하며, `EchoGate` 뒤의 에코 안전 효과음(`PlayCueFloat32`), **WCAG AA(`>= 4.5:1`)** 대비 검증 테마 토큰과 OS 네이티브 곡률/바이브런시, 클릭 투과 역방향 **Spotlight 스크림**, 이중 획 점진 주석, WCAG 적응형 번호 배지(`1/2/3`), **고스트 커서 + 클릭 리플**, 2단계 `Esc` 제어를 지원합니다. |
| **보안 · 8개 언어화 · macOS 디스플레이 수정(Issues #11 &amp; #12)** | `cmd/dive-approval` 강화(단일 지점 유계 Unicode 제어/양방향/`U+2028`/`U+2029` 이스케이프, fail-closed 절단, `OnShow` 전용 무장 시작, **8개 언어 완전 현지화**). **Issue #11**: 기본 AI 튜터 응답이 시스템/UI 언어(`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`)를 자동으로 따르며 온보딩·빠른 설정·트레이·`dive-approval` 전반에 8개 언어를 지원합니다. **Issue #12**: 전환/저장 시 연결 해제된 `CGDirectDisplayID` 고스트 항목을 자동 정리(투명 경고 표시)하고, `ShareFollowActive` 폴백을 수정하며, ScreenCaptureKit 빈 디스플레이 드롭을 실행 가능한 권한 진단으로 교체하고, `--doctor`가 승인/누락 디스플레이 ID를 정확히 보고하도록 업그레이드했습니다. |

</details>

<details>
<summary><strong>v0.6.0 주요 업데이트 (데스크톱 스킬 생태계 · Ed25519 서명 · 듀얼 스토어 준비)</strong></summary>

`v0.6.0`은 **[`dive.makeup/ko/skills`](https://dive.makeup/ko/skills)**에서 **데스크톱 스킬 생태계**를 공식 출시합니다. 오프라인 **Ed25519 암호화 서명**, **`agentskills.io` `SKILL.md` 호환**, 대화형 **Record a Skill**을 갖춘 **13개 공식 Apache-2.0 읽기 전용(`guide_only` / `L0`)·무스크립트 시각 가이드 팩**과 함께 Mac App Store 및 Microsoft Store용 **듀얼 스토어 규정 준수 및 채널 분리 패키징**을 제공합니다:

| 핵심 축 | v0.6.0 구현 사항 |
| :--- | :--- |
| **데스크톱 스킬 생태계 ([`dive.makeup/ko/skills`](https://dive.makeup/ko/skills))** | **13개 공식 Apache-2.0 읽기 전용(`guide_only` / `L0`)·무스크립트 시각 가이드 팩**(내장 Starter 6종 + 커뮤니티 카탈로그 7종): **Adobe Photoshop, Figma, Blender, DaVinci Resolve, OBS Studio, VS Code, Docker Desktop, GitHub Desktop, Proxmox VE, Cloudflare Dashboard, WordPress, Microsoft Excel, Finder/파일 탐색기** 지원 및 전용 상세 페이지를 갖춘 **8개 언어 대화형 웹 카탈로그**. |
| **오프라인 Ed25519 서명 및 무결성 검증** | 모든 카탈로그 릴리스에 오프라인 **Ed25519 암호화 서명**(`release.json.sig`), 롤백 방지 단조 증가 **`release_seq`**, 폐기 목록 확인 및 설치 전 **메모리 내 SHA-256 검증**을 적용해 미서명·변조 팩의 저장을 원천 차단합니다. |
| **`SKILL.md` 호환 · Record a Skill · 양방향 탐색** | 표준 **`agentskills.io` `SKILL.md` 호환 폴백**, 해시 바인딩 승인 기반 대화형 **Record a Skill** 초안 캡처, 제어 센터와 LiveBar의 **양방향 단계 이동(이전 / 다음 / 건너뛰기) 및 Dry-Run 미리보기**를 지원합니다. |
| **듀얼 스토어 규정 준수 및 동의 게이트** | 원클릭 철회가 가능한 명시적 **서드파티 클라우드 AI 데이터 공유 동의 게이트**(로컬·오프라인 샌드박스 면제)를 추가하고, 텔레메트리 제로 **[개인정보 처리방침](https://dive.makeup/privacy)** 및 **[지원 센터](https://dive.makeup/support)**를 공개했습니다. |
| **채널 분리 스토어 패키징** | 빌드 태그를 엄격히 분리: **`-tags=mygo_appstore,mas`**(Mac App Store, **0-SPI 게이트**) 및 **`-tags=msstore`**(Microsoft Store, **PerMonitorV2 DPI 매니페스트** 및 **WACK 24/24** 검증 파이프라인). |

</details>

<details>
<summary><strong>v0.5.0 – v0.5.3 주요 업데이트 (5백엔드 로컬 엔진, 2× 줌 그라운딩 및 OS 보안 강화)</strong></summary>

`v0.5.3`은 통합 로컬 엔진을 **5백엔드(`내장 | Ollama | LM Studio | AMD Lemonade | Apple oMLX`)** 로 확장하여 기본 모델·L1 의사결정·L2 그라운딩·L3 플래너·독립 STT/TTS 전반에 연결하고, **2× 줌 그라운딩 및 읽기 전용 Classic `inspect_roi` / `inspect_region`**, **OS 안전·잠금 화면 감지·Windows Unicode 경로/홈 경로 마스킹**, **Qwen 단일 트랜잭션 도구 조정·짧은 발화 오작동 확인·공식 호스트 KV 캐시 키**를 제공합니다:

| 핵심 축 | v0.5.0 – v0.5.3 구현 사항 |
| :--- | :--- |
| **5백엔드 로컬 엔진: AMD Lemonade & Apple oMLX (`v0.5.3`)** | **`내장 | Ollama | LM Studio | Lemonade(:13305, /v1 -> /api/v1 자동 폴백) | oMLX(:8000)`** 를 전 역할 및 Lemonade Whisper/Kokoro · OpenAI TTS 프리셋으로 통합 지원; 포트별 격리 로컬 키체인 슬롯(헤드리스 Linux 우아한 폴백)과 정기 CDN 링크 점검 `catalog-verify.yml` 추가. |
| **OS 보안 · 2× 줌 그라운딩 · 음성 프로토콜 강화 (`v0.5.3`)** | macOS `primary+tab -> ctrl+tab`, `cmd/alt+tab` L3 + `NeedsHand` 승인 하한, 무좌표 스크롤 승인 전 권위 해결, 승인 후 관찰 신선도 검증, 3상태 잠금/화면 보호기 fail-closed 감지(AST 보호), 캐럿 깜빡임 필터, Windows Unicode 단축 경로 및 홈 경로 마스킹; 2× 줌 크롭(압축 폭탄 방어 + 민감 영역 fail-closed) 및 Classic `inspect_roi` / `inspect_region` 결정적 좌표 역투영; 무음 STT 합성 프롬프트 차단, 짧은 발화 확인 토글(8개 언어 중지 명령 예외), Qwen 단일 트랜잭션 도구 조정, 멀티모니터 일괄 LiveBar 시각 회피 구현. |
| **통합 로컬 엔진 · CDN 보안 · UI 정돈 (`v0.5.2`)** | 기본 모델과 L1/L2/L3 전반에 로컬 엔진을 통합하고 루프백 자격 증명을 엄격 격리; HTTPS/443 CDN 리다이렉트 허용 목록 · 실행 시 SHA-256 검증 · 폐쇄형 오류 코드 `local_llm_err:*`(서명 URL 누출 차단) 적용; 검증된 단일 모델 카탈로그, 균일한 2단계 칩 높이, 16:10 디스플레이 승인 카드 리디자인 완료. |
| **Doubao 실시간 & Responses API** | **`Doubao-Seed-Realtime-1.0`** 공식 JSON V3 실시간 어댑터(Volcengine Ark 키 완전 분리·음소거 힌트 지원) 및 **OpenAI `/v1/responses`**(`store: false` 강제) 전 구간 지원. |
| **순수 Go Voice UX 전이중 엔진** | 통합 `MicArbiter` + Hands-Free 연속 캡처, 2단계 유휴 절전(60초 소프트 슬립 + 400ms Pre-roll / 10분 자동 종료), 실험적 `CorrelatedEchoFilter`, 4상태 `TurnJudge`, 자유 텍스트 제로 `SessionLedger` + `PoliteScheduler`, 오프라인 `--replay-turns` 평가. |
| **Master-Detail 모델 스튜디오** | 필수 기본 모델과 선택적 확장 역할(L1 의사결정 / L2 그라운딩 / L3 플래너 / 음성 / 로컬 엔진 / 키 보관함)을 명확히 구분하고, 모든 역할에서 사용자 정의 모델 입력과 무료 모델 가이드를 제공합니다. |
| **내장 로컬 LLM 엔진 (무료·오프라인)** | `0600` 포트 바인딩 토큰과 macOS 파이프 EOF 부모 종료 정리(Reaper)를 갖춘 관리형 `llama-server` 내장. 경량 **Thin** 버전과 즉시 실행 가능한 **Bundled** 버전 두 가지로 배포합니다. |
| **키 영속성 및 OS 완성도 향상** | 재시작 시 API 키 유지 문제를 해결하고 OpenAI 호환 L2 VLM 그라운더를 추가했습니다. macOS 창은 기본적으로 스크린샷 캡처 가능(선택적 스텔스 모드 지원)하며, Windows GUI 바이너리에 네이티브 아이콘을 포함했습니다. |
| **심층 방어 보안 (S01–S32)** | 우회 불가능한 **`window_close` 하드 플로어**, 신뢰 경계 단축키 정규화, `<=150ms` 안정화 검증 `VerifyTargetPatchStable`, 선택적 `<=24px` 마우스 미세 떨림 데드존을 제공합니다. |
| **8개 언어 네이티브 지원** | 한국어 포함 8개 언어 및 OS 언어 자동 감지를 지원하며 네이티브 `ui.ShortcutRecorder`와 온디맨드 업데이트 확인을 제공합니다. |
| **코드 서명 정책** | **[코드 서명 정책(CODE_SIGNING_POLICY.md)](docs/CODE_SIGNING_POLICY.md)**을 공개했으며 macOS 릴리스에 Apple Developer ID 서명과 공증을 적용합니다. `MITNC-1.0`은 OSI 승인 오픈소스가 아닌 소스 공개 라이선스이므로 향후 Windows 서명은 상용/조직 Authenticode 인증서 또는 Microsoft Store 서명을 사용합니다. |

</details>

---

## 작동 방식

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="프라이버시 기반 관찰, 시각적 안내, 격리된 쓰기 승인, 언제든 즉각 인계 가능한 4단계 워크플로" />
</p>

- **자가 오염 제로**: macOS `SCContentFilter`, Windows `WDA_EXCLUDEFROMCAPTURE`, Linux Portal/X11로 자체 LiveBar와 주석 창을 캡처에서 제외하며 자동 자가 오염 감지를 병행합니다.
- **프라이버시 하드 플로어**: 비밀번호 관리자, OS 인증 프롬프트, SecureInput, 잠금 화면, 보호 터미널이 포커스되면 즉시 캡처를 일시정지하거나 마스킹하며 단일 PID 제한 **Private Mode**를 제공합니다.
- **내장 오프라인 샌드박스 및 리플레이**: API 키나 네트워크 없이 3가지 모의 워크스페이스와 네이티브 GPU 리플레이 타임라인을 체험할 수 있습니다.

---

## 다운로드 및 지원 플랫폼

**[GitHub Releases](https://github.com/web-casa/divemakeup/releases)**에서 사전 빌드된 설치 파일(Thin / Bundled)을 다운로드하세요.

| 플랫폼 | 아키텍처 | 배포 패키지 | 상태 |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **완전 네이티브** — ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap, 선택적 AX 그라운딩; Apple Developer ID 서명 및 공증 |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **완전 네이티브** — DXGI Desktop Duplication, HDR LUT 톤매핑, `WDA` 제외, `SendInput`, Win32 UIA, 저수준 입력 훅 |
| **Linux (Wayland &amp; X11)** | `amd64`, `arm64` | `-preview.deb`, `-preview.rpm`, `-preview.pkg.tar.zst`, `-preview.tar.gz`, AUR `divemakeup-bin` / `divemakeup` | **M1 읽기 전용 + 네이티브 Wayland/X11 M1.5 미리보기 (`CGO_ENABLED=0` `purego`)** — Wayland(Portal/PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal) &amp; X11(`libX11`/`libXrandr`/`XTEST`), `evdev` 물리 제어권 가드, wlroots 8변환 좌표, `SO_PEERCRED` IPC, MCP 2.0. Arch Linux: `sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` 또는 `yay -S divemakeup-bin`. |

---

## 빠른 시작

### 1. 로컬 빌드 및 실행

필수 환경: **Go 1.27.5** (`GOTOOLCHAIN=local`). 항상 통합 진입점인 `dive-launcher`로 실행하세요(기본 M1 읽기 전용 모드).

```bash
# 전체 7개 바이너리 빌드
go build -o bin/ ./cmd/...

# Dive Makeup 실행 (한국어 UI)
./bin/dive-launcher --lang ko
```

### 2. 진단, 벤치마크, 오프라인 평가 및 MCP 설정

```bash
./bin/dive-launcher --doctor --json
./bin/dive-launcher --bench --json
./bin/dive-launcher --eval
./bin/dive-launcher --print-mcp-config --mcp-host antigravity
```

<details>
<summary><strong>개발자 게이트, 라이선스 감사 및 로컬 패키징 명령어</strong></summary>

```bash
./scripts/check_gates.sh
./scripts/check_third_party_licenses.sh
VERSION=0.7.12 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.12 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## 멀티프로세스 심층 격리 아키텍처

Dive Makeup은 MyGo GPU 인터페이스와 **Zero-MyGo 순수 Go 코어**를 엄격히 분리합니다(6개 타깃 전체 `CGO_ENABLED=0` 빌드).

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Dive Makeup 멀티프로세스 심층 방어 격리 아키텍처" />
</p>

| 바이너리 | 역할 | 하드 격리 게이트 |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | 통합 진입점, 모드 오케스트레이터, 로컬 LLM 관리, `--doctor`/`--bench`/`--eval`/`--mcp-stdio` | Zero-MyGo (Gate 1), Broker/Executor/Store/SQLite 미링크 (Gate 2e) |
| `cmd/dive` | 네이티브 GPU 읽기 전용 튜터 UI, 온보딩, 모델 제어 센터, LiveBar, 화이트보드, 리플레이 | ADR-0002/0004 허용 목록, AST Gates 2b–2d, 쓰기/직접 IPC 제로 |
| `cmd/dive-broker` | 단일 `SafetyBroker`, OS 피어 + HMAC-SHA256 IPC, OS 실행기, `ActionJournal`, SQLite WAL | Zero-MyGo (Gate 1), Fail-Closed 테이크오버 모니터 및 대상 검증 |
| `cmd/dive-approval` | 최소 독립 승인 창(끝까지 읽기 + 350ms 무장 새 마우스 클릭만 허용) | DSL/UI/`uiclient`/Broker/Executor/Store 미링크 (Gate 3) |
| `cmd/dive-supervisor` | Broker 워치독 및 크래시 복구 `InputLedger` 키/버튼 해제기 | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | 듀얼 엔진 프로포저(Realtime + Classic 플래너, L0–L3 의사결정, AX/SoM/VLM 그라운딩) | Zero-MyGo (Gate 1), Broker/Executor/Store 미링크 (Gate 2e) |
| `cmd/dive-mcp` | 공식 Go MCP SDK(`stdio` + 루프백 HTTP/SSE) 서버, Observe-First 가드 및 `<15ms` 중지 | Zero-MyGo (Gate 1), stdout 순수 JSON-RPC |

---

## QA, 퍼징 및 실기기 E2E

```bash
make fuzz FUZZ_TIME=10s
make bench
make visual-offline
```

실제 OS 데스크톱 자동화 검증 상세 내용은 **[`qa/README.md`](qa/README.md)**를 참고하세요.

---

## 로드맵

| 마일스톤 | 상태 | 핵심 내용 |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | 출시됨 | 멀티프로세스 격리(`ADR-0001`–`0006`), M1 읽기 전용 및 M1.5 `SafetyBroker`, 4단계 모델 스튜디오, 5백엔드 로컬 엔진, Doubao/Responses, MCP 2.0, Linux M4, S01–S32 보안 강화 |
| **`v0.6.0`** | 출시됨 | **데스크톱 스킬 생태계**(`dive.makeup/ko/skills`, 13개 서명 Apache-2.0 시각 팩, `SKILL.md` 호환, Record a Skill) 및 **듀얼 스토어 준수/패키징**(동의 게이트, MAS 0-SPI, MS Store WACK 24/24) |
| **`v0.7.0`** | 출시됨 | **플로팅 아일랜드(`260×44` + `368px` IslandSheet) &amp; 8행 빠른 설정**, 4단계 온보딩 &amp; 1+3 AI 설정, 10개 플랫폼 키 레지스트리, 읽기 전용 CLI 브리지(`!mas && !msstore`), 오디오 RMS 마스코트 &amp; 오버레이 모션, 8개 언어 강화 `dive-approval`, **Issues #11 &amp; #12** 수정 |
| **`v0.7.1` – `v0.7.2`** | 출시됨 | **Windows 11 완전 투명 플로팅 아일랜드 &amp; `44×44` MiniOrb 합성**, **대칭 2+2 모델 설정**, **10개 플랫폼 OS 키체인** + 사용자 지정 루프백 포트 영구 저장, **13개 공식 데스크톱 스킬 (8개 언어 UI)**, Broker 동기화 `460×280` 승인(`MsgApprovalWindowBounds`), 프로브 전 `WDA_EXCLUDEFROMCAPTURE`, AB-BA 교착 상태 제거, 8개 언어 UAC/Polkit 하한, 정규식 없는 `RedactUserHomePath`, 표준 `Apache-2.0` `LICENSE` |
| **`v0.7.3`** | 출시됨 | **Linux M1 네이티브 읽기 전용 캡처 (Issue #14, Wayland Portal/PipeWire + X11 `purego`, `CGO_ENABLED=0`; M1.5 Preview/계획 중)**, 유휴 마이크 자동 시작, `ProxyFromEnvironment`, 한글 필러 차단, 추론 모델 `max_tokens` 확장, UTF-8 BOM 허용, Gemini Live `mediaResolution`, GitHub 403/429 폴백, `cloudflare/circl v1.6.3` |
| **`v0.7.4`** | 출시됨 | **로고형 AI 액션 커서 &amp; 270° 가이드 링** (M1 고스트 커서 + M1.5 실시간 실행 피드백), 제로 평문 `입력 중` 배지, 4단계 모션 강도 제어 및 8개 언어 배지 |
| **`v0.7.5`** | 출시됨 | **LiveBar 제어 실행 E2E** (`dive-runtime -stdin-bootstrap` + 영속 `MsgActionResult` 연속 처리 + 벤더 Chat/VL 폴백), **Qwen3.8-Omni-Flash-Realtime** 중첩 `tools` + 실제 `ApplyResultCh` 커밋 확인 + 환각 방지, `LocalLLMManager.CancelDownload` 즉시 중단, 8개 언어 오프라인 샌드박스(25px 오프셋 제거), macOS 순수 투명 LiveBar/QuickInput 및 제어 센터 클릭형 모드 필 |
| **`v0.7.6`** | 출시됨 | **직접 빌드 기본 AI 자동 조작** (`controlled_exec` + `ApprovalTierRelaxedSafe`; `SafetyBroker` 안전 하한 유지; MAS 엄격 읽기 전용), **원클릭 모드 전환기** (LiveBar/QuickInput 배지, QuickSettings 3단 전환, 제어 센터 카드), **자동 실행 스크린샷** (루프백 또는 `&lt;provider&gt;:screen` 동의; `ax_only` 준수), **macOS 손쉬운 사용/입력 모니터링 원클릭 안내** (허용 목록 IPC + 즉시 재시도), **원자적 `policyRevision` / fail-closed 설정 복구 / `--mcp-stdio` 등급 / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID` 강화** |
| **`v0.7.8`** | 출시됨 | **10x Skydive 실행 엔진** (`open_url`/`open_app` `<100ms`, `actions[1..4]` 배치, Top-40 AX `element_id`, 다중 신호 `PostVerifier`, 루프 차단기, 단일 키 비전 기본값), **FluidCursor 2D 혜성 모션** (`0ms` 270° 사고 링, `240–1050 px/s` 꼬리 융합, 5종 커서, 차분한 토스트, 실험적 Windows Direct System FluidCursor), **실시간 음성 실행** (Qwen Omni/OpenAI Realtime `0ms`, `<30ms` 8개 언어 음성 정지, 명확화 재개, Whisper 폴백, 라이브 타이머), **크로스플랫폼 하드닝** (macOS `excludingApplications`, `UCKeyTranslate` AZERTY/QWERTZ/Dvorak, Windows 듀얼 모니터 대기, Linux 순수 Go Wayland/X11 + `evdev` 가드) 및 **`MITNC-1.0`** *(`v0.7.7` 통합)* |
| **`v0.7.9`** | 출시됨 | **4모드 작업 안전** (VM 전용 `Full Auto` + 물리 포인터 가드, 마찰 없는 `AI Auto`, 플로팅 바 설정 첫 화면·`dive-approval` 내장 4모드 전환기, 8개 언어), **60fps 마우스 추적 AI 커서 동반자** (발광 화살표 + 2D 혜성 + 단계 필, `28ms` 폴링, 유휴 `0%`), **Windows 11 MSIX &amp; `--mcp-stdio` 풀 하드닝(`#16`)** (`FindFirstFile` 리파스 태그 검증, 세션별 SQLite/`InputLedger` 격리 + `--data-dir`/`DIVE_DATA_DIR`, 1000Hz 훅 큐), **OpenCode Go 프리셋 &amp; 추론 모델 호환성(`#17`)** (`opencode.ai/inference/go/v1`, 5개 프리셋 + 사용자 지정 모델, 익명 `x-opencode-session`, 추론 억제 &amp; `&lt;think&gt;` 제거, 2048 토큰 / 45s, 텍스트 + Top-40 AX 폴백) 및 **macOS 승인 후 포커스 복구·패치 허용 오차 &amp; 트랙패드 하드닝(`#18`)** (RPC 전 즉시 닫기, `TargetRevision` 바운스 복원력, `240x108` RGB 패치 검증 및 90ms 대기, 대화상자 내 미세 드래그 제외) |
| **`v0.7.10`** | 출시됨 | **전이중 음성 4종 가드** (추측성 오디오/전사 게이팅, `0.15` 맞장구 더킹, 정직한 실패 안내 및 발화 시작 가드), **9라인 방향 스크롤 검증 &amp; 120ms 안정화** (역방향·무반응 스크롤 즉시 탐지), **`One window only` 범위 잠금 &amp; 5행 자가 진단** (`ipc.MsgSetWindowLock`, 정제된 `locked_app_label`), **청크 입력 물리 키 양보 &amp; `GetWindowBand` UAC 양보** (`DispatchedRunes`, 의미적 재전송 방지), **MCP Observe-First(`divemakeup_observe` + `observe: true` + `--mcp-host antigravity`)·쿨다운·비용 HUD·OpenAI `Priority`** 및 **`SenseVoice-Small int8` (~166 MB) 오프라인 음성** (`sherpa-onnx` `v2.0.4`, Direct 빌드) |
| **`v0.7.11`** | 출시됨 | **음성 입력 &amp; 실시간 재연결 개편** (탭 `&lt;300ms`/홀드 `&gt;=300ms` 하이브리드, 제어 실행 대기 중 파란색 `[🎤]` 유지, 3단계 피드백, 유휴 WebSocket 회수·자동 재연결, 초안 동기화, Bailian/Qwen 폴백 &amp; `IssueCaptureTransientBusy` 분리) 및 **브라우저/macOS 안정성(`#18`)** (HTTP+CLI Bridge 별칭 정규화 &amp; 원자적 배치 검증, 비잠금 `ErrObservationChanged` 재시도, 스테이지 매니저 필터 + `"desktop"` 실행 + `Bounds` 안정화, 차단 모드 `AXFrontmost` &amp; `LDMGlobalEnabled`, `220ms` 클릭 재샘플링 차단) |
| **`v0.7.12`** | **출시됨 (최신)** | **3계층 브라우저 지정 `open_url` 라우팅** (명시적 `Action.App`, `SafetyBroker` 전면 브라우저 상속 `1 A` + `LastOpenedBrowser` 기억, 전체 앵커 복합 마이크로 명령), **`windowLock` `open_url` 차단 &amp; 신뢰 브라우저 실행** (따옴표 거부, macOS `-b &lt;BundleID&gt;`, Windows `HKLM`/고정 경로, Linux 비동기 실행), **macOS `proc_pidpath` 로캘 비의존 감지**, **HTTP `413` 적응형 재시도** &amp; **네이티브 `node24` CI + Gate 0** |
| **`v0.8` – `v0.9`** | 계획됨 | 작업 범위 암호화 컨텍스트 메모리, **`Dive Runtime`** 헤드리스 Go SDK 및 **`Dive Benchmark`** 재현 가능한 공개 평가 스위트 |
| **`v1.0`** | 계획됨 | 크로스플랫폼 안정성 인증, 외부 보안 감사 및 스토어·패키지 매니저 전체 배포 |

---

## 설계 문서 및 컴플라이언스

Dive Makeup은 AGPL, GPL, 미허가 또는 독점 코드와 자산을 전혀 포함하지 않는 **100% 클린룸 `MIT + NO CLAUDE License (MITNC-1.0)`**(`LicenseRef-MITNC-1.0`, 소스 공개: Anthropic, PBC 및 계열사·크롤러·학습 파이프라인을 제외한 모든 사용자에게 MIT 수준의 권한 부여) 구현체입니다. 기존 릴리스 **`v0.2.0`–`v0.7.6`**은 원래의 **Apache-2.0** 라이선스로 유지되며, 서드파티 의존성은 [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)에 명시된 각자의 라이선스를 따릅니다.

- [데스크톱 스킬 카탈로그 (`dive.makeup/ko/skills`)](https://dive.makeup/ko/skills)
- [개인정보 처리방침 (`dive.makeup/privacy`)](https://dive.makeup/privacy)
- [지원 센터 (`dive.makeup/support`)](https://dive.makeup/support)
- [Glacier Ceramic &amp; Liquid Glass 디자인 사양](docs/DESIGN.md)
- [제품 로드맵 (`v0.7.12` – `v1.0`)](docs/ROADMAP.md)
- [ADR-0001: 아키텍처 베이스라인](docs/adr/0001-architecture-baseline.md)
- [ADR-0002: M1 읽기 전용 경계](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: M1.5 제어 실행 및 SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: 통합 멀티프로세스 런처 및 RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005: M1.5 선택적 접근성 그라운딩 경계](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006: 옵트인 CLI 구독 브리지 신뢰 경계](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Clean-Room 출처 및 컴플라이언스](docs/CLEANROOM.md)
- [코드 서명 정책](docs/CODE_SIGNING_POLICY.md)
- [Microsoft Store 7.20 공개 초안](docs/compliance/ms-store-7.20-draft.md)
- [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)

> **상표 및 독립성 고지**: *Skydive*와 *ChatGPT*는 OpenAI의 제품/상표입니다. **Dive Makeup**은 독립적으로 개발된 클린룸 `MITNC-1.0` 소스 공개 Skydive 대안이며 OpenAI와 제휴, 후원 또는 보증 관계가 없습니다.
