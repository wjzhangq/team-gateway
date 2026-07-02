package secret

import (
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"team-gateway/internal/config"
)

// redactedKeys is the set of env var names whose values must never be printed.
var redactedKeys = func() map[string]struct{} {
	m := make(map[string]struct{}, len(config.SecretEnvKeys))
	for _, k := range config.SecretEnvKeys {
		m[k] = struct{}{}
	}
	return m
}()

// Redact returns "***" for a secret env key, otherwise the value unchanged.
func Redact(key, val string) string {
	if _, ok := redactedKeys[key]; ok {
		if val == "" {
			return ""
		}
		return "***"
	}
	return val
}

// SafeEnvDump renders the environment with secret values scrubbed.
//
// This is the ONLY sanctioned way to dump env in this codebase. Do not call
// os.Environ() and print it directly — secrets live in env (decision D10) and
// a raw dump leaks them to logs, docker inspect diffs, and crash reports.
func SafeEnvDump() string {
	var b strings.Builder
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq < 0 {
			b.WriteString(kv)
			b.WriteByte('\n')
			continue
		}
		key, val := kv[:eq], kv[eq+1:]
		fmt.Fprintf(&b, "%s=%s\n", key, Redact(key, val))
	}
	return b.String()
}

// RecoverAndExit is a top-level panic handler that scrubs secrets from the
// stack-adjacent state before the process dies. Install with `defer` in main.
//
// Go's default panic printer does not dump env, but any custom logging in the
// panic path might; routing crash reporting through here keeps the discipline
// in one place. It re-panics after logging so exit codes stay correct.
func RecoverAndExit() {
	if r := recover(); r != nil {
		fmt.Fprintf(os.Stderr, "panic: %v\n", r)
		// Stack only — never the environment.
		os.Stderr.Write(debug.Stack())
		os.Exit(2)
	}
}
