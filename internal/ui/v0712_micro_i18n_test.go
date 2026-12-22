package ui

import (
	"testing"

	"github.com/web-casa/divemakeup/internal/uiclient"
)

func TestV0712LocalizeCanonicalExecSummary(t *testing.T) {
	gotZH := formatExecTaskStage(LangZH, uiclient.ExecTaskStatus{
		State:   "completed",
		Summary: "Open URL https://www.google.com/?q=%22test in Safari",
	})
	wantZH := "已完成: 已在 Safari 中打开 https://www.google.com/?q=%22test"
	if gotZH != wantZH {
		t.Fatalf("formatExecTaskStage(zh) = %q, want %q", gotZH, wantZH)
	}

	gotEN := formatExecTaskStage(LangEN, uiclient.ExecTaskStatus{
		State:   "completed",
		Summary: "Open URL https://example.org",
	})
	wantEN := "Done: Opened https://example.org"
	if gotEN != wantEN {
		t.Fatalf("formatExecTaskStage(en) = %q, want %q", gotEN, wantEN)
	}

	gotJA := formatExecTaskStage(LangJA, uiclient.ExecTaskStatus{
		State:   "completed",
		Summary: "Open app Safari",
	})
	wantJA := "完了: Safari を起動しました"
	if gotJA != wantJA {
		t.Fatalf("formatExecTaskStage(ja) = %q, want %q", gotJA, wantJA)
	}
}
