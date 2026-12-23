//go:build linux || android

// Command androidshim is the libpybin.so replacement used by the embedded
// Android build. The client launcher starts libpybin.so on port 7902 and keeps
// its own 7901 gate; this shim locates the sibling Go server (libffserver.so),
// prepares the private data/config paths, and execs it in place.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

func main() {
	executable, err := os.Executable()
	if err != nil {
		fail("locate shim", err)
	}
	server := filepath.Join(filepath.Dir(executable), "libffserver.so")
	if _, err := os.Stat(server); err != nil {
		fail("find libffserver.so", err)
	}

	tmp := strings.TrimSpace(os.Getenv("TMPDIR"))
	if tmp == "" {
		fail("resolve app files dir", fmt.Errorf("TMPDIR is empty"))
	}
	root := filepath.Join(filepath.Dir(filepath.Clean(tmp)), "jhserver")
	if err := os.Chdir(root); err != nil {
		fail("chdir jhserver", err)
	}

	env := slices.Clone(os.Environ())
	env = setEnv(env, "FF_DATA_DIR", filepath.Join(root, "ff-data"))
	env = setEnv(env, "FF_PROTOCOL_CONFIG", filepath.Join(root, "config", "protocol.json"))
	env = setEnv(env, "FF_HTTP_ADDR", "127.0.0.1:7902")
	env = setEnvDefault(env, "FF_ENV", "prod")
	env = setEnvDefault(env, "FF_LOG_LEVEL", "info")
	env = setEnvDefault(env, "FF_COMMON_INTERNAL", "0")

	if err := syscall.Exec(server, []string{server}, env); err != nil {
		fail("exec libffserver.so", err)
	}
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	for i, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func setEnvDefault(env []string, key, value string) []string {
	for _, entry := range env {
		if strings.HasPrefix(entry, key+"=") {
			return env
		}
	}
	return append(env, key+"="+value)
}

func fail(action string, err error) {
	fmt.Fprintf(os.Stderr, "androidshim: %s: %v\n", action, err)
	os.Exit(1)
}
