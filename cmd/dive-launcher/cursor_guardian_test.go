package main

import (
	"bytes"
	"flag"
	"runtime"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

func parseRestoreCursorsTestFlags(args []string) (bool, error) {
	fs := flag.NewFlagSet("dive-launcher", flag.ContinueOnError)
	var sink bytes.Buffer
	fs.SetOutput(&sink)
	restoreFlag := fs.Bool("restore-system-cursors", false, "")
	if err := fs.Parse(filterLaunchArgs(args)); err != nil {
		return false, err
	}
	return *restoreFlag, nil
}

func TestRestoreSystemCursorsFlagAndNoCursorGuardian(t *testing.T) {
	restore, err := parseRestoreCursorsTestFlags([]string{"-psn_0_12345", "--restore-system-cursors"})
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if !restore {
		t.Fatal("expected restore=true")
	}

	if _, err := parseRestoreCursorsTestFlags([]string{"--cursor-guardian", "12345"}); err == nil {
		t.Fatal("expected removed --cursor-guardian flag to fail parsing")
	}

	var stderr bytes.Buffer
	if handled, code := handleRestoreSystemCursorsArgs(false, &stderr); handled || code != 0 {
		t.Fatalf("expected unhandled no-op, got handled=%v code=%d", handled, code)
	}

	if runtime.GOOS != "windows" || buildflags.IsMSStore() {
		stderr.Reset()
		if handled, code := handleRestoreSystemCursorsArgs(true, &stderr); !handled || code != 0 {
			t.Fatalf("restore on non-windows/msstore: got handled=%v code=%d stderr=%q", handled, code, stderr.String())
		}
	}
}
