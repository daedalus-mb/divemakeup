package observe

import "testing"

func TestSyncDarwinSandboxEnvWith(t *testing.T) {
	// 1. Non-sandboxed process: APP_SANDBOX_CONTAINER_ID absent -> must NOT touch Go env.
	applied := make(map[string]string)
	ok := syncDarwinSandboxEnvWith(
		func(k string) (string, bool) {
			if k == "HOME" {
				return "/Users/alice", true
			}
			return "", false
		},
		func(k, v string) error {
			applied[k] = v
			return nil
		},
	)
	if ok || len(applied) != 0 {
		t.Fatalf("expected no-op outside App Sandbox, got ok=%v applied=%v", ok, applied)
	}

	// 2. Sandboxed process: must synchronize APP_SANDBOX_CONTAINER_ID, HOME, and TMPDIR cleanly.
	cEnv := map[string]string{
		"APP_SANDBOX_CONTAINER_ID": "com.webcasa.divemakeup",
		"HOME":                     "/Users/alice/Library/Containers/com.webcasa.divemakeup/Data",
		"TMPDIR":                   "/Users/alice/Library/Containers/com.webcasa.divemakeup/Data/tmp/",
	}
	ok = syncDarwinSandboxEnvWith(
		func(k string) (string, bool) {
			v, exists := cEnv[k]
			return v, exists
		},
		func(k, v string) error {
			applied[k] = v
			return nil
		},
	)
	if !ok {
		t.Fatal("expected sandbox env sync to return true when APP_SANDBOX_CONTAINER_ID is set")
	}
	for k, want := range cEnv {
		if applied[k] != want {
			t.Fatalf("env[%q] = %q, want %q", k, applied[k], want)
		}
	}
}
