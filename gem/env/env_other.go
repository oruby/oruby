//go:build !unix || oruby_pure

package env

import (
	"os"
	"runtime"
	"strings"
	"syscall"
)

// sysEnviron: on Windows without the hidden per-drive entries ("=C:=C:\x"),
// which MRI's ENV leaves out as well
func sysEnviron() []string {
	env := os.Environ()
	if runtime.GOOS != "windows" {
		return env
	}
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "=") {
			out = append(out, kv)
		}
	}
	return out
}

func sysLookupEnv(key string) (string, bool) { return os.LookupEnv(key) }

// sysSetenv: a name with "=" (or none) is EINVAL, as MRI's ruby_setenv
// (Windows would take "=" as its own per-drive entries)
func sysSetenv(key, val string) error {
	if key == "" || strings.Contains(key, "=") {
		return syscall.EINVAL
	}
	return os.Setenv(key, val)
}
func sysUnsetenv(key string) error { return os.Unsetenv(key) }

// sysClearenv: what ENV shows goes (on Windows the hidden entries stay)
func sysClearenv() {
	if runtime.GOOS != "windows" {
		os.Clearenv()
		return
	}
	for _, kv := range sysEnviron() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			_ = os.Unsetenv(kv[:i])
		}
	}
}
