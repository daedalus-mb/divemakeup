package control

import (
	"context"
	"errors"
	"strings"
	"time"
)

// IssueSeverity classifies user-facing severity for structured Issue/Action cards.
type IssueSeverity string

const (
	IssueSeverityInfo     IssueSeverity = "info"
	IssueSeverityWarning  IssueSeverity = "warning"
	IssueSeverityError    IssueSeverity = "error"
	IssueSeverityCritical IssueSeverity = "critical"
)

// IssueCode uniquely identifies one of the 20 structured M1 Tutor runtime issues.
type IssueCode string

const (
	IssueScreenPermissionRequired      IssueCode = "screen_permission_required"
	IssueScreenPermissionRestartNeeded IssueCode = "screen_permission_restart_needed"
	IssueMicPermissionDenied           IssueCode = "mic_permission_denied"
	IssueAPIKeyMissing                 IssueCode = "api_key_missing"
	IssueAPIKeyRejected                IssueCode = "api_key_rejected"
	IssueWorkspaceIDRequired           IssueCode = "workspace_id_required"
	IssueSecretStoreUnavailable        IssueCode = "secret_store_unavailable"
	IssueNoAuthorizedDisplay           IssueCode = "no_authorized_display"
	IssueSensitiveWindowPaused         IssueCode = "sensitive_window_paused"
	IssueSelfPollutionDetected         IssueCode = "self_pollution_detected"
	IssueExclusionDegraded             IssueCode = "exclusion_degraded"
	IssueNetworkDisconnected           IssueCode = "network_disconnected"
	IssueBudgetSoftWarning             IssueCode = "budget_soft_warning"
	IssueBudgetHardLimitReached        IssueCode = "budget_hard_limit_reached"
	IssueHotkeyUnavailable             IssueCode = "hotkey_unavailable"
	IssueTogglePTTTimeout              IssueCode = "toggle_ptt_timeout"
	IssueReauthorizationRequired       IssueCode = "reauthorization_required"
	IssueSessionNotStarted             IssueCode = "session_not_started"
	IssueCaptureBackendUnavailable     IssueCode = "capture_backend_unavailable"
	IssueCaptureTransientBusy          IssueCode = "capture_transient_busy"
)

// IssueActionKind enumerates purely declarative user-clickable actions attached to an Issue.
// Pure-core control NEVER executes OS commands directly; execution lives strictly in internal/ui
// via explicit user clicks through narrow adapters/mygo bindings.
type IssueActionKind string

const (
	ActionOpenScreenSettings IssueActionKind = "open_screen_settings"
	ActionOpenMicSettings    IssueActionKind = "open_mic_settings"
	ActionRecheckPermissions IssueActionKind = "recheck_permissions"
	ActionRestartAfterTCC    IssueActionKind = "restart_after_tcc"
	ActionContinueTextOnly   IssueActionKind = "continue_text_only"
	ActionOpenSettings       IssueActionKind = "open_settings"
	ActionRetrySession       IssueActionKind = "retry_session"
	ActionSwitchProvider     IssueActionKind = "switch_provider"
	ActionTryOfflineSandbox  IssueActionKind = "try_offline_sandbox"
	ActionResumeWhenSafe     IssueActionKind = "resume_when_safe"
	ActionEndSession         IssueActionKind = "end_session"
	ActionDismiss            IssueActionKind = "dismiss"
)

// IssueAction pairs a declarative action kind with bilingual button labels (single i18n source of truth).
type IssueAction struct {
	Kind    IssueActionKind
	LabelZH string
	LabelEN string
	Primary bool
}

// Label returns the localized button label for lang across all 8 supported languages (default zh).
func (a IssueAction) Label(lang string) string {
	norm := normalizeIssueLang(lang)
	if norm == "zh" {
		return a.LabelZH
	}
	if norm == "en" {
		return a.LabelEN
	}
	if m, ok := localizedActionLabels[norm]; ok {
		if txt, exists := m[a.Kind]; exists && txt != "" {
			return txt
		}
	}
	return a.LabelEN
}

// Issue is a structured, PII-free, secret-free, actionable runtime issue card.
// Raw upstream error payloads, API keys, URL queries, and WSS close reasons MUST NEVER
// be embedded in any field of Issue.
type Issue struct {
	Code       IssueCode
	Severity   IssueSeverity
	TitleZH    string
	TitleEN    string
	SummaryZH  string
	SummaryEN  string
	Actions    []IssueAction
	OccurredAt time.Time
}

// Title returns the localized title for lang across all 8 supported languages (default zh).
func (i Issue) Title(lang string) string {
	norm := normalizeIssueLang(lang)
	if norm == "zh" {
		return i.TitleZH
	}
	if norm == "en" {
		return i.TitleEN
	}
	if m, ok := localizedIssueTexts[norm]; ok {
		if txt, exists := m[i.Code]; exists && txt.Title != "" {
			return txt.Title
		}
	}
	return i.TitleEN
}

// Summary returns the localized summary for lang across all 8 supported languages (default zh).
func (i Issue) Summary(lang string) string {
	norm := normalizeIssueLang(lang)
	if norm == "zh" {
		return i.SummaryZH
	}
	if norm == "en" {
		return i.SummaryEN
	}
	if m, ok := localizedIssueTexts[norm]; ok {
		if txt, exists := m[i.Code]; exists && txt.Summary != "" {
			return txt.Summary
		}
	}
	return i.SummaryEN
}

func makeAction(kind IssueActionKind, primary bool) IssueAction {
	zh, en := ActionLabels(kind)
	return IssueAction{
		Kind:    kind,
		LabelZH: zh,
		LabelEN: en,
		Primary: primary,
	}
}

// ActionLabels returns the canonical bilingual button text for kind.
func ActionLabels(kind IssueActionKind) (zh, en string) {
	switch kind {
	case ActionOpenScreenSettings:
		return "打开屏幕录制设置", "Open Screen Recording Settings"
	case ActionOpenMicSettings:
		return "打开麦克风设置", "Open Microphone Settings"
	case ActionRecheckPermissions:
		return "重新检查权限", "Recheck Permissions"
	case ActionRestartAfterTCC:
		return "重启以生效", "Restart to Apply"
	case ActionContinueTextOnly:
		return "仅用文字继续", "Continue Text-Only"
	case ActionOpenSettings:
		return "打开设置", "Open Settings"
	case ActionRetrySession:
		return "重试连接", "Retry Session"
	case ActionSwitchProvider:
		return "切换模型提供方", "Switch Provider"
	case ActionTryOfflineSandbox:
		return "体验离线沙盒", "Try Offline Sandbox"
	case ActionResumeWhenSafe:
		return "安全后继续", "Resume When Safe"
	case ActionEndSession:
		return "结束会话", "End Session"
	case ActionDismiss:
		return "知道了", "Dismiss"
	default:
		return "关闭", "Close"
	}
}

// AllIssueCodes returns all 20 canonical M1 IssueCode values in deterministic order.
func AllIssueCodes() []IssueCode {
	return []IssueCode{
		IssueScreenPermissionRequired,
		IssueScreenPermissionRestartNeeded,
		IssueMicPermissionDenied,
		IssueAPIKeyMissing,
		IssueAPIKeyRejected,
		IssueWorkspaceIDRequired,
		IssueSecretStoreUnavailable,
		IssueNoAuthorizedDisplay,
		IssueSensitiveWindowPaused,
		IssueSelfPollutionDetected,
		IssueExclusionDegraded,
		IssueNetworkDisconnected,
		IssueBudgetSoftWarning,
		IssueBudgetHardLimitReached,
		IssueHotkeyUnavailable,
		IssueTogglePTTTimeout,
		IssueReauthorizationRequired,
		IssueSessionNotStarted,
		IssueCaptureBackendUnavailable,
		IssueCaptureTransientBusy,
	}
}

// NewIssue builds a fully populated, bilingual, zero-secret structured Issue for code.
func NewIssue(code IssueCode) Issue {
	now := time.Now()
	switch code {
	case IssueScreenPermissionRequired:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityError,
			TitleZH:    "需要屏幕录制权限",
			TitleEN:    "Screen Recording Permission Required",
			SummaryZH:  "M1 只读教学模式仅申请屏幕录制权限以观察画面，不会申请辅助功能或键鼠控制权限。您也可以先使用离线沙盒。",
			SummaryEN:  "Read-only Tutor mode requests Screen Recording only (never Accessibility or input control). You can also practice in the offline sandbox first.",
			Actions:    []IssueAction{makeAction(ActionOpenScreenSettings, true), makeAction(ActionRecheckPermissions, false), makeAction(ActionTryOfflineSandbox, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueScreenPermissionRestartNeeded:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "授权后需要重启 Dive Makeup",
			TitleEN:    "Restart Dive Makeup to Apply Permission",
			SummaryZH:  "macOS 屏幕录制权限通常在重新启动应用后才生效。点击下方重启后将自动回到当前引导步骤。",
			SummaryEN:  "macOS Screen Recording access usually takes effect after relaunching the app. Dive Makeup will resume this step automatically after restart.",
			Actions:    []IssueAction{makeAction(ActionRestartAfterTCC, true), makeAction(ActionRecheckPermissions, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueMicPermissionDenied:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "麦克风未授权（可继续文字输入）",
			TitleEN:    "Microphone Unavailable (Text Input Ready)",
			SummaryZH:  "麦克风是可选权限。您可以前往系统设置开启语音提问，或直接以文字模式继续使用。",
			SummaryEN:  "Microphone access is optional. You can grant it in System Settings for voice input, or continue seamlessly in text-only mode.",
			Actions:    []IssueAction{makeAction(ActionContinueTextOnly, true), makeAction(ActionOpenMicSettings, false), makeAction(ActionRecheckPermissions, false)},
			OccurredAt: now,
		}
	case IssueAPIKeyMissing:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "尚未配置当前提供方的 API Key",
			TitleEN:    "API Key Not Configured",
			SummaryZH:  "请在设置中将您的 API Key 安全写入系统凭据库（永不写入 config.json），或先使用离线沙盒体验。",
			SummaryEN:  "Save your API key in Settings (stored securely in your OS credential store, never in config.json), or try the offline sandbox.",
			Actions:    []IssueAction{makeAction(ActionOpenSettings, true), makeAction(ActionTryOfflineSandbox, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueAPIKeyRejected:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityError,
			TitleZH:    "云端鉴权失败（API Key 或权限无效）",
			TitleEN:    "Provider Authentication Failed",
			SummaryZH:  "上游服务拒绝了当前凭据或访问权限。出于安全保护未显示原始响应，请在设置中重新保存密钥或切换提供方。",
			SummaryEN:  "The upstream provider rejected the current credentials or permissions. Raw upstream payloads are redacted; re-save your key in Settings or switch providers.",
			Actions:    []IssueAction{makeAction(ActionOpenSettings, true), makeAction(ActionSwitchProvider, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueWorkspaceIDRequired:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "Qwen3.8 Workspace ID 格式无效",
			TitleEN:    "Invalid Qwen3.8 Workspace ID",
			SummaryZH:  "如使用专属空间，请填写单段 DNS 标签 Workspace ID（仅限 cn / intl 区域）；标准 API Key 可留空使用官方公共节点。",
			SummaryEN:  "Enter a valid single-label DNS Workspace ID for dedicated MaaS endpoints (cn/intl), or leave empty for the standard DashScope endpoint.",
			Actions:    []IssueAction{makeAction(ActionOpenSettings, true), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueSecretStoreUnavailable:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityError,
			TitleZH:    "系统凭据库不可用或已锁定",
			TitleEN:    "OS Credential Store Unavailable or Locked",
			SummaryZH:  "无法访问系统钥匙串/凭据管理器。Dive Makeup 绝不回退到明文文件保存密钥，请解锁系统凭据库或使用离线模式。",
			SummaryEN:  "Unable to access the OS keychain or credential manager. Dive Makeup never falls back to plaintext files; unlock the credential store or use offline mode.",
			Actions:    []IssueAction{makeAction(ActionTryOfflineSandbox, true), makeAction(ActionOpenSettings, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueNoAuthorizedDisplay:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "未选择可共享的显示器",
			TitleEN:    "No Authorized Display Selected",
			SummaryZH:  "当前没有有效授权的显示器（或原锁定屏幕已断开），屏幕共享已安全停止。请在设置中重新勾选需要共享的屏幕。",
			SummaryEN:  "No authorized display is currently available (or the pinned display was disconnected). Screen sharing stopped fail-closed; re-select a display in Settings.",
			Actions:    []IssueAction{makeAction(ActionOpenSettings, true), makeAction(ActionTryOfflineSandbox, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueSensitiveWindowPaused:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "检测到敏感窗口或安全输入，已自动暂停",
			TitleEN:    "Paused for Sensitive Window or Secure Input",
			SummaryZH:  "检测到密码管理器、系统认证/锁屏、安全输入或受保护终端，画面与麦克风采集已立即暂停。切回普通窗口后可手动继续。",
			SummaryEN:  "A password manager, OS auth/lock screen, secure input field, or protected terminal was detected. Screen and microphone capture paused immediately.",
			Actions:    []IssueAction{makeAction(ActionResumeWhenSafe, true), makeAction(ActionEndSession, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueSelfPollutionDetected:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityCritical,
			TitleZH:    "自身窗口排除失效，已阻断画面上传",
			TitleEN:    "Own-Window Exclusion Failed — Upload Blocked",
			SummaryZH:  "检测到 Dive Makeup 自身悬浮窗未能被捕获排除或存在自污染泄漏，已 fail-closed 阻断全部外发画面。请结束并重建会话。",
			SummaryEN:  "Dive Makeup detected own-window capture exclusion failure or self-pollution leakage and blocked all outbound frames fail-closed. Restart the session to re-verify.",
			Actions:    []IssueAction{makeAction(ActionEndSession, true), makeAction(ActionRetrySession, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueExclusionDegraded:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "已启用自有窗口遮罩兜底（降级模式）",
			TitleEN:    "Fallback Own-Window Masking Active (Degraded)",
			SummaryZH:  "部分自有窗口（或缺乏系统级排除能力的 Linux Wayland/X11 会话）未能通过系统级排除；Dive Makeup 已自动启用遮罩兜底及/或自污染标记检测，确保不发生自污染。",
			SummaryEN:  "Some non-fullscreen Dive Makeup windows (or Linux Wayland/X11 sessions without OS-level exclusion) are not OS-excluded; Dive Makeup automatically applies fallback masking and/or self-pollution marker scanning before encoding.",
			Actions:    []IssueAction{makeAction(ActionDismiss, true), makeAction(ActionEndSession, false)},
			OccurredAt: now,
		}
	case IssueNetworkDisconnected:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityError,
			TitleZH:    "实时连接已断开",
			TitleEN:    "Realtime Connection Disconnected",
			SummaryZH:  "与云端实时服务的网络连接中断或握手超时。请检查网络后重试，或切换至离线沙盒。",
			SummaryEN:  "The realtime connection dropped or timed out. Check your network connection and retry, or switch to the offline sandbox.",
			Actions:    []IssueAction{makeAction(ActionRetrySession, true), makeAction(ActionSwitchProvider, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueBudgetSoftWarning:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "已达到本次会话费用提醒阈值",
			TitleEN:    "Session Cost Soft Warning Reached",
			SummaryZH:  "当前会话预估费用已达到您设定的提醒阈值。您可继续使用、在设置中调整预算，或随时结束会话。",
			SummaryEN:  "Estimated session spend reached your soft warning threshold. You can continue, adjust limits in Settings, or end the session.",
			Actions:    []IssueAction{makeAction(ActionDismiss, true), makeAction(ActionOpenSettings, false), makeAction(ActionEndSession, false)},
			OccurredAt: now,
		}
	case IssueBudgetHardLimitReached:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityError,
			TitleZH:    "已达到会话预算或时长硬上限，已停止",
			TitleEN:    "Session Hard Budget or Duration Limit Reached",
			SummaryZH:  "为防止 BYOK 费用失控，会话已按您设置的硬上限自动停止。可在设置中调整上限后重新启动会话。",
			SummaryEN:  "To protect your BYOK spend, the session stopped automatically at your configured hard limit. Adjust limits in Settings before starting a new session.",
			Actions:    []IssueAction{makeAction(ActionOpenSettings, true), makeAction(ActionEndSession, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueHotkeyUnavailable:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "全局快捷键注册失败或已被占用",
			TitleEN:    "Global Hotkey Unavailable or In Use",
			SummaryZH:  "系统全局快捷键（切换录音 CmdOrCtrl+Shift+Space / 紧急停止 CmdOrCtrl+Alt+Shift+E）可能被其他应用占用；您仍可随时通过悬浮控制栏或托盘菜单操作。",
			SummaryEN:  "A global shortcut (Toggle Voice CmdOrCtrl+Shift+Space / Emergency Stop CmdOrCtrl+Alt+Shift+E) may already be in use. LiveBar buttons and the tray menu remain fully available.",
			Actions:    []IssueAction{makeAction(ActionDismiss, true)},
			OccurredAt: now,
		}
	case IssueTogglePTTTimeout:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "语音录音达到安全时长上限，已中止（未提交）",
			TitleEN:    "Voice Recording Hit Safety Cap — Aborted (Not Submitted)",
			SummaryZH:  "切换式语音录音已达到设定的最长时长上限，为避免误录与意外扣费已安全中止且未提交给模型。",
			SummaryEN:  "Toggle voice capture reached its configured maximum duration and was aborted without submitting a paid model turn.",
			Actions:    []IssueAction{makeAction(ActionDismiss, true), makeAction(ActionOpenSettings, false)},
			OccurredAt: now,
		}
	case IssueReauthorizationRequired:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityInfo,
			TitleZH:    "敏感配置已变更，旧会话已结束",
			TitleEN:    "Sensitive Settings Changed — Session Ended",
			SummaryZH:  "由于模型提供方、共享屏范围、麦克风或隐私规则发生变更，旧会话已安全撤销。请确认新配置后重新开始会话。",
			SummaryEN:  "Provider, display sharing scope, microphone, or privacy rules changed. The previous session was safely revoked; start a new session to apply.",
			Actions:    []IssueAction{makeAction(ActionRetrySession, true), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueSessionNotStarted:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityInfo,
			TitleZH:    "尚未启动实时会话",
			TitleEN:    "No Active Live Session",
			SummaryZH:  "请先启动实时会话后再使用语音录入，或前往设置检查模型配置。",
			SummaryEN:  "Start a live session before using voice capture, or configure your AI model in Settings.",
			Actions:    []IssueAction{makeAction(ActionRetrySession, true), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueCaptureBackendUnavailable:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityError,
			TitleZH:    "当前桌面环境暂无法采集屏幕",
			TitleEN:    "Screen Capture Unavailable on This Desktop",
			SummaryZH:  "当前桌面会话无法启动原生屏幕采集（Linux Wayland 请确认已安装 xdg-desktop-portal 与 PipeWire；X11 请确认 DISPLAY 正常）。您也可以在设置中将屏幕共享设为「关闭」，以纯语音/文字模式继续使用。",
			SummaryEN:  "Native desktop capture is unavailable in this environment (on Linux Wayland check xdg-desktop-portal and PipeWire; on X11 check DISPLAY). You can switch Screen Sharing to Disabled in Settings for voice/text-only mode.",
			Actions:    []IssueAction{makeAction(ActionOpenSettings, true), makeAction(ActionRetrySession, false), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	case IssueCaptureTransientBusy:
		return Issue{
			Code:       code,
			Severity:   IssueSeverityWarning,
			TitleZH:    "屏幕画面正在切换，请重试",
			TitleEN:    "Screen Changing During Capture — Please Retry",
			SummaryZH:  "抓帧瞬间检测到前台窗口或显示器画面发生变化，安全校验已中止本次采集。请待窗口动画稳定后点击重试。",
			SummaryEN:  "The active window or display layout changed mid-capture, so verification aborted safely. Retry once window animations settle.",
			Actions:    []IssueAction{makeAction(ActionRetrySession, true), makeAction(ActionDismiss, false)},
			OccurredAt: now,
		}
	default:
		return Issue{
			Code:       IssueNetworkDisconnected,
			Severity:   IssueSeverityError,
			TitleZH:    "实时会话发生异常",
			TitleEN:    "Realtime Session Error",
			SummaryZH:  "操作未能完成。出于隐私与凭据安全保护已隐藏原始底层详情，请重试或检查设置。",
			SummaryEN:  "The operation could not complete. Raw low-level details are redacted for privacy and credential safety; please retry or check Settings.",
			Actions:    []IssueAction{makeAction(ActionRetrySession, true), makeAction(ActionOpenSettings, false)},
			OccurredAt: now,
		}
	}
}

// ClassifyError maps an arbitrary error into a safe, secret-free structured Issue.
// It strictly inspects sentinel errors and bounded fixed keywords WITHOUT EVER copying
// err.Error(), URLs, keys, HTTP response bodies, or WSS close reasons into the returned Issue.
func ClassifyError(err error) Issue {
	if err == nil {
		return NewIssue(IssueNetworkDisconnected)
	}
	if errors.Is(err, ErrBudgetExhausted) {
		return NewIssue(IssueBudgetHardLimitReached)
	}

	// Inspect lowercased error message strictly for classification; NEVER copy any slice of msg into Issue.
	// Specific capture/portal/reauth keywords run BEFORE generic context.DeadlineExceeded so wrapped
	// Wayland Portal / PipeWire timeouts never misclassify as IssueNetworkDisconnected.
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "portal screencast canceled") || strings.Contains(msg, "screencast canceled") ||
		strings.Contains(msg, "screencast cancelled") || strings.Contains(msg, "portal permission denied"):
		return NewIssue(IssueScreenPermissionRequired)
	case strings.Contains(msg, "native desktop capture") || strings.Contains(msg, "capture backend unavailable") ||
		strings.Contains(msg, "portal screencast") || strings.Contains(msg, "pipewire") ||
		strings.Contains(msg, "x11 capture") || strings.Contains(msg, "headless linux session"):
		return NewIssue(IssueCaptureBackendUnavailable)
	case strings.Contains(msg, "self-pollut") || strings.Contains(msg, "self_pollut") ||
		strings.Contains(msg, "exclusion failed") || strings.Contains(msg, "exclusion unverified"):
		return NewIssue(IssueSelfPollutionDetected)
	case strings.Contains(msg, "sensitive window") || strings.Contains(msg, "sensitive or secure-input") ||
		strings.Contains(msg, "secure-input") || strings.Contains(msg, "secure input"):
		return NewIssue(IssueSensitiveWindowPaused)
	case strings.Contains(msg, "no authorized display") || strings.Contains(msg, "screen sharing disabled") || strings.Contains(msg, "share disabled"):
		return NewIssue(IssueNoAuthorizedDisplay)
	case strings.Contains(msg, "workspace_id") || strings.Contains(msg, "workspace id"):
		return NewIssue(IssueWorkspaceIDRequired)
	case strings.Contains(msg, "secret store unsupported") || strings.Contains(msg, "keychain") ||
		strings.Contains(msg, "credential store") || strings.Contains(msg, "credential manager") ||
		strings.Contains(msg, "secitem") || strings.Contains(msg, "errsec"):
		return NewIssue(IssueSecretStoreUnavailable)
	case strings.Contains(msg, "secret not found") || strings.Contains(msg, "api key missing") || strings.Contains(msg, "missing api key"):
		return NewIssue(IssueAPIKeyMissing)
	case strings.Contains(msg, "unauthorized") || strings.Contains(msg, "forbidden") ||
		strings.Contains(msg, "401") || strings.Contains(msg, "403") ||
		strings.Contains(msg, "invalid api key") || strings.Contains(msg, "authentication failed") ||
		strings.Contains(msg, "auth rejected"):
		return NewIssue(IssueAPIKeyRejected)
	case strings.Contains(msg, "screen recording") || strings.Contains(msg, "screen_recording") || strings.Contains(msg, "tcc"):
		return NewIssue(IssueScreenPermissionRequired)
	case strings.Contains(msg, "microphone") || strings.Contains(msg, "mic denied") ||
		strings.Contains(msg, "audiocapture") || strings.Contains(msg, "audio input") ||
		strings.Contains(msg, "no audio") || strings.Contains(msg, "device_invalidated") ||
		strings.Contains(msg, "iaudiocaptureclient"):
		return NewIssue(IssueMicPermissionDenied)
	case strings.Contains(msg, "hotkey") || strings.Contains(msg, "shortcut"):
		return NewIssue(IssueHotkeyUnavailable)
	case strings.Contains(msg, "ptt blocked") || strings.Contains(msg, "push-to-talk blocked"):
		return NewIssue(IssueSessionNotStarted)
	case strings.Contains(msg, "budget") || strings.Contains(msg, "hard limit"):
		return NewIssue(IssueBudgetHardLimitReached)
	case strings.Contains(msg, "turn already in progress") || strings.Contains(msg, "reauth in progress") ||
		strings.Contains(msg, "reauthorization in progress") || strings.Contains(msg, "lifecycle transition"):
		return Issue{
			Code:       IssueReauthorizationRequired,
			Severity:   IssueSeverityInfo,
			TitleZH:    "上一轮仍在处理中，请稍候或先点击打断",
			TitleEN:    "Previous Turn Still Running — Wait or Pause First",
			SummaryZH:  "当前回答或配置切换正在进行中，请稍等片刻或先点击「打断」再发送新提问。",
			SummaryEN:  "The current reply or settings transition is still in progress. Wait a moment or click Pause before sending a new prompt.",
			Actions:    []IssueAction{makeAction(ActionDismiss, true)},
			OccurredAt: time.Now(),
		}
	case strings.Contains(msg, "changed during capture") ||
		strings.Contains(msg, "topology or active window changed") ||
		strings.Contains(msg, "display topology changed"):
		return NewIssue(IssueCaptureTransientBusy)
	case strings.Contains(msg, "no active tutor session") ||
		strings.Contains(msg, "session: not active") ||
		strings.Contains(msg, "session not active") ||
		strings.Contains(msg, "session is not active") ||
		strings.Contains(msg, "provider is closed") ||
		strings.Contains(msg, "provider is not connected") ||
		strings.Contains(msg, "provider is single-use"):
		return NewIssue(IssueSessionNotStarted)
	case errors.Is(err, context.DeadlineExceeded):
		return NewIssue(IssueNetworkDisconnected)
	default:
		return NewIssue(IssueNetworkDisconnected)
	}
}
