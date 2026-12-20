package broker

import (
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV071PaymentExpediteAndCurrencyRiskPolicy(t *testing.T) {
	normalWin := domain.WindowIdentity{
		WindowID:             "win-shop",
		PID:                  400,
		ProcessStartUnixNano: 1000,
		AppID:                "com.example.shop",
		Title:                "Store",
		Integrity:            domain.IntegrityMedium,
	}

	// Positive cases: 8-language payment/expedite/subscription phrases and currency amounts on interactive actions.
	positiveCases := []struct {
		name string
		act  domain.Action
	}{
		{"zh_expedite_plus_rmb", domain.Action{Kind: domain.ActionClick, Summary: "加急 +¥30", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_fullwidth_rmb", domain.Action{Kind: domain.ActionClick, Summary: "点击 ＋￥３０", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_yuan_suffix", domain.Action{Kind: domain.ActionClick, Summary: "确认 30元", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_yuan_qi", domain.Action{Kind: domain.ActionClick, Summary: "30元起", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_yuan_zheng", domain.Action{Kind: domain.ActionClick, Summary: "100元整", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_plus_yuan", domain.Action{Kind: domain.ActionClick, Summary: "+30元", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_yuan_per_month", domain.Action{Kind: domain.ActionClick, Summary: "30元/月", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_yuan_paren", domain.Action{Kind: domain.ActionClick, Summary: "（30元）", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_yuan_punct", domain.Action{Kind: domain.ActionClick, Summary: "需30元，确认", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_yuan_plus_right", domain.Action{Kind: domain.ActionClick, Summary: "加急 30元+", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_subscribe_now", domain.Action{Kind: domain.ActionClick, Summary: "立即开通会员", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_confirm_open", domain.Action{Kind: domain.ActionClick, Summary: "确认开通", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_renew", domain.Action{Kind: domain.ActionClick, Summary: "自动续费", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_immediate_sub", domain.Action{Kind: domain.ActionClick, Summary: "立即订阅", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_paid_upgrade", domain.Action{Kind: domain.ActionClick, Summary: "付费升级", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_tw_pay", domain.Action{Kind: domain.ActionClick, Summary: "付費升級", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_tw_renew", domain.Action{Kind: domain.ActionClick, Summary: "立即續費", BaseRisk: domain.RiskL1LowImpact}},
		{"zh_tw_rush", domain.Action{Kind: domain.ActionClick, Summary: "即時加急", BaseRisk: domain.RiskL1LowImpact}},
		{"en_pay_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Pay $19.99", BaseRisk: domain.RiskL1LowImpact}},
		{"en_us_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Confirm US$9.99", BaseRisk: domain.RiskL1LowImpact}},
		{"en_expedite", domain.Action{Kind: domain.ActionClick, Summary: "Expedite shipping", BaseRisk: domain.RiskL1LowImpact}},
		{"en_express_fee", domain.Action{Kind: domain.ActionClick, Summary: "Apply express fee", BaseRisk: domain.RiskL1LowImpact}},
		{"en_paid_upgrade", domain.Action{Kind: domain.ActionClick, Summary: "Paid upgrade", BaseRisk: domain.RiskL1LowImpact}},
		{"en_subscribe_now", domain.Action{Kind: domain.ActionClick, Summary: "Subscribe now", BaseRisk: domain.RiskL1LowImpact}},
		{"en_renew_sub", domain.Action{Kind: domain.ActionClick, Summary: "Renew subscription", BaseRisk: domain.RiskL1LowImpact}},
		{"en_euro_code", domain.Action{Kind: domain.ActionDoubleClick, Summary: "Select EUR 12.50", BaseRisk: domain.RiskL1LowImpact}},
		{"en_euro_sym", domain.Action{Kind: domain.ActionPress, Keys: []string{"enter"}, Summary: "Confirm €9.99", BaseRisk: domain.RiskL1LowImpact}},
		{"en_pound_sym", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "enter"}, Summary: "Confirm £5", BaseRisk: domain.RiskL1LowImpact}},
		{"en_text_amount", domain.Action{Kind: domain.ActionText, Text: "$49.00", Summary: "Enter tip", BaseRisk: domain.RiskL1LowImpact}},
		{"ja_paid", domain.Action{Kind: domain.ActionClick, Summary: "有料プラン", BaseRisk: domain.RiskL1LowImpact}},
		{"ja_sub", domain.Action{Kind: domain.ActionClick, Summary: "定期購入", BaseRisk: domain.RiskL1LowImpact}},
		{"ja_yen", domain.Action{Kind: domain.ActionClick, Summary: "500円", BaseRisk: domain.RiskL1LowImpact}},
		{"de_paid", domain.Action{Kind: domain.ActionClick, Summary: "Kostenpflichtig bestellen", BaseRisk: domain.RiskL1LowImpact}},
		{"ko_paid", domain.Action{Kind: domain.ActionClick, Summary: "유료 전환", BaseRisk: domain.RiskL1LowImpact}},
		{"ko_won", domain.Action{Kind: domain.ActionClick, Summary: "10000원", BaseRisk: domain.RiskL1LowImpact}},
		{"es_paid", domain.Action{Kind: domain.ActionClick, Summary: "Suscripción de pago", BaseRisk: domain.RiskL1LowImpact}},
		{"fr_paid", domain.Action{Kind: domain.ActionClick, Summary: "Abonnement payant", BaseRisk: domain.RiskL1LowImpact}},
		{"fullwidth_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Total ＄９．９９", BaseRisk: domain.RiskL1LowImpact}},
		{"fullwidth_pound", domain.Action{Kind: domain.ActionClick, Summary: "Charge ￡５０", BaseRisk: domain.RiskL1LowImpact}},
		{"fullwidth_won", domain.Action{Kind: domain.ActionClick, Summary: "Confirm ￦１０００", BaseRisk: domain.RiskL1LowImpact}},
		{"inr_rupee", domain.Action{Kind: domain.ActionClick, Summary: "Tip ₹99", BaseRisk: domain.RiskL1LowImpact}},
		{"rub_ruble", domain.Action{Kind: domain.ActionClick, Summary: "Confirm ₽500", BaseRisk: domain.RiskL1LowImpact}},
		{"vnd_dong", domain.Action{Kind: domain.ActionClick, Summary: "Confirm ₫50000", BaseRisk: domain.RiskL1LowImpact}},
		{"leading_dot_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Fee $.99", BaseRisk: domain.RiskL1LowImpact}},
		{"leading_dot_yen", domain.Action{Kind: domain.ActionClick, Summary: "Add ¥.50", BaseRisk: domain.RiskL1LowImpact}},
		{"fullwidth_leading_dot", domain.Action{Kind: domain.ActionClick, Summary: "Add ＄．９９", BaseRisk: domain.RiskL1LowImpact}},
	}
	for _, tc := range positiveCases {
		t.Run("pos_"+tc.name, func(t *testing.T) {
			v := ClassifyActionFloor(tc.act, normalWin, ApprovalTierRelaxedSafe, false)
			if !v.HardFloor || !v.NeedsHand || !v.RequireApproval || v.FloorCategory != "pay" || v.EffectiveRisk != domain.RiskL3HighRisk {
				t.Fatalf("expected pay hard-floor L3 NeedsHand=true for %q, got %+v", tc.act.Summary, v)
			}
		})
	}

	// Negative cases: benign cart/status/preview/version labels must NOT false-positive.
	negativeCases := []struct {
		name string
		act  domain.Action
	}{
		{"add_one_item", domain.Action{Kind: domain.ActionClick, Summary: "+ 加一件", BaseRisk: domain.RiskL1LowImpact}},
		{"not_opened", domain.Action{Kind: domain.ActionClick, Summary: "未开通", BaseRisk: domain.RiskL1LowImpact}},
		{"already_subscribed", domain.Action{Kind: domain.ActionClick, Summary: "已订阅", BaseRisk: domain.RiskL1LowImpact}},
		{"free_subscription", domain.Action{Kind: domain.ActionClick, Summary: "免费订阅", BaseRisk: domain.RiskL1LowImpact}},
		{"price_preview", domain.Action{Kind: domain.ActionClick, Summary: "价格预览", BaseRisk: domain.RiskL1LowImpact}},
		{"price_display", domain.Action{Kind: domain.ActionClick, Summary: "价格展示", BaseRisk: domain.RiskL1LowImpact}},
		{"version_number", domain.Action{Kind: domain.ActionClick, Summary: "版本号 v2.0", BaseRisk: domain.RiskL1LowImpact}},
		{"zero_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Claim $0.00", BaseRisk: domain.RiskL1LowImpact}},
		{"zero_leading_dot_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Fee $.00", BaseRisk: domain.RiskL1LowImpact}},
		{"zero_leading_dot_yen", domain.Action{Kind: domain.ActionClick, Summary: "Add ¥.00", BaseRisk: domain.RiskL1LowImpact}},
		{"zero_rupee", domain.Action{Kind: domain.ActionClick, Summary: "Balance ₹0.00", BaseRisk: domain.RiskL1LowImpact}},
		{"dangling_dot_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Symbol $.", BaseRisk: domain.RiskL1LowImpact}},
		{"dot_alpha_dollar", domain.Action{Kind: domain.ActionClick, Summary: "Var $.abc", BaseRisk: domain.RiskL1LowImpact}},
		{"scroll_with_price", domain.Action{Kind: domain.ActionScroll, Summary: "Scroll past $19.99", DeltaY: -3, BaseRisk: domain.RiskL1LowImpact}},
		{"move_with_price", domain.Action{Kind: domain.ActionMove, Summary: "Hover ¥99", BaseRisk: domain.RiskL1LowImpact}},
		{"word_eur_false_hit", domain.Action{Kind: domain.ActionClick, Summary: "Amateur 3", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_3_tuple", domain.Action{Kind: domain.ActionClick, Summary: "查看 3元组", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_30_element", domain.Action{Kind: domain.ActionClick, Summary: "选择 30元素", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_2_component", domain.Action{Kind: domain.ActionClick, Summary: "连接 2元件", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_100_metadata", domain.Action{Kind: domain.ActionClick, Summary: "导出 100元数据", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_5_vowel", domain.Action{Kind: domain.ActionClick, Summary: "学习 5元音", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_yuan_alpha", domain.Action{Kind: domain.ActionClick, Summary: "30元abc", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_yuan_kana", domain.Action{Kind: domain.ActionClick, Summary: "30元あ", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_yuan_hangul", domain.Action{Kind: domain.ActionClick, Summary: "30元가", BaseRisk: domain.RiskL1LowImpact}},
		{"cjk_yuan_digit", domain.Action{Kind: domain.ActionClick, Summary: "30元2", BaseRisk: domain.RiskL1LowImpact}},
		{"ja_yen_compound", domain.Action{Kind: domain.ActionClick, Summary: "100円玉", BaseRisk: domain.RiskL1LowImpact}},
		{"ko_won_hangul_suffix", domain.Action{Kind: domain.ActionClick, Summary: "100원가", BaseRisk: domain.RiskL1LowImpact}},
	}
	for _, tc := range negativeCases {
		t.Run("neg_"+tc.name, func(t *testing.T) {
			v := ClassifyActionFloor(tc.act, normalWin, ApprovalTierRelaxedSafe, false)
			if v.HardFloor || v.FloorCategory == "pay" {
				t.Fatalf("unexpected hard-floor hit for benign action %q: %+v", tc.act.Summary, v)
			}
		})
	}
}

func TestV071HotkeyAliasDriftHardFloors(t *testing.T) {
	termWin := domain.WindowIdentity{
		WindowID:             "win-term",
		PID:                  500,
		ProcessStartUnixNano: 2000,
		AppID:                "com.apple.Terminal",
		Title:                "zsh",
		Integrity:            domain.IntegrityMedium,
	}
	chatWin := domain.WindowIdentity{
		WindowID:             "win-chat",
		PID:                  600,
		ProcessStartUnixNano: 3000,
		AppID:                "com.tinyspeck.slackmacgap",
		Title:                "Slack",
		Integrity:            domain.IntegrityMedium,
	}
	normalWin := domain.WindowIdentity{
		WindowID:             "win-edit",
		PID:                  700,
		ProcessStartUnixNano: 4000,
		AppID:                "com.example.editor",
		Title:                "Notes",
		Integrity:            domain.IntegrityMedium,
	}

	// Terminal Enter aliases MUST hit terminal_run hard floor (note: Terminal itself matches privacy floor
	// when AllowTerminals=false, so verify ClassifyActionFloor returns HardFloor + NeedsHand + L3).
	for _, alias := range []string{"ret", "RET", "kp_enter", "KP_ENTER", "↵"} {
		vTerm := ClassifyActionFloor(domain.Action{Kind: domain.ActionPress, Keys: []string{alias}, Summary: "press"}, termWin, ApprovalTierRelaxedSafe, false)
		if !vTerm.HardFloor || !vTerm.NeedsHand || vTerm.EffectiveRisk != domain.RiskL3HighRisk {
			t.Fatalf("terminal alias %q did not hit hard floor: %+v", alias, vTerm)
		}
		vChat := ClassifyActionFloor(domain.Action{Kind: domain.ActionPress, Keys: []string{alias}, Summary: "press"}, chatWin, ApprovalTierRelaxedSafe, false)
		if !vChat.HardFloor || !vChat.NeedsHand || vChat.FloorCategory != "chat_send" || vChat.EffectiveRisk != domain.RiskL3HighRisk {
			t.Fatalf("chat alias %q expected chat_send hard floor, got %+v", alias, vChat)
		}
	}

	// Window close aliases MUST hit window_close hard floor.
	closeCombos := [][]string{
		{"ctl", "w"},
		{"CTL+SHIFT+W"},
		{"opt", "f4"},
		{"OPT+F4"},
		{"ctl", "q"},
	}
	for _, keys := range closeCombos {
		v := ClassifyActionFloor(domain.Action{Kind: domain.ActionHotkey, Keys: keys, Summary: "hotkey"}, normalWin, ApprovalTierRelaxedSafe, false)
		if !v.HardFloor || !v.NeedsHand || v.FloorCategory != "window_close" || v.EffectiveRisk != domain.RiskL3HighRisk {
			t.Fatalf("close combo %v expected window_close hard floor, got %+v", keys, v)
		}
	}
}
