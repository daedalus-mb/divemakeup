//go:build darwin

package observe

import (
	"os"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const darwinMaxEnvValueBytes = 4096

var darwinSandboxEnvOnce sync.Once

// SyncDarwinSandboxEnv synchronizes macOS App Sandbox container environment variables
// (APP_SANDBOX_CONTAINER_ID, HOME, TMPDIR) from libc's C environ into Go's os environment.
//
// Under CGO_ENABLED=0 inside macOS App Sandbox, libSystem's _libsecinit_initializer updates
// C environ to point inside ~/Library/Containers/<bundle-id>/Data, whereas Go's pure-Go
// runtime reads only the pre-libsecinit kernel envp vector. Calling SyncDarwinSandboxEnv at
// the start of main() ensures os.UserConfigDir(), os.UserCacheDir(), and os.TempDir() resolve
// cleanly inside the writable App Sandbox container instead of failing with EPERM (MAS-01).
func SyncDarwinSandboxEnv() {
	darwinSandboxEnvOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		var cGetenv func(name *byte) *byte
		if err := registerLibFuncSafe(&cGetenv, lib, "getenv"); err != nil {
			return
		}
		syncDarwinSandboxEnvWith(func(key string) (string, bool) {
			return lookupDarwinCEnv(cGetenv, key)
		}, os.Setenv)
	})
}

func lookupDarwinCEnv(cGetenv func(name *byte) *byte, key string) (string, bool) {
	if cGetenv == nil || key == "" {
		return "", false
	}
	nameBuf := append([]byte(key), 0)
	ptr := cGetenv(&nameBuf[0])
	if ptr == nil {
		return "", false
	}
	var out []byte
	for i := 0; i < darwinMaxEnvValueBytes; i++ {
		b := *(*byte)(unsafe.Add(unsafe.Pointer(ptr), i))
		if b == 0 {
			break
		}
		out = append(out, b)
	}
	return string(out), true
}
