package gate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCandidateGoSandbox(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Bubblewrap requires Linux")
	}
	if _, err := os.Stat("/usr/bin/bwrap"); err != nil {
		t.Skip("Bubblewrap is not installed")
	}
	root := t.TempDir()
	wrapper := filepath.Join(root, "wrapper", "go")
	workspace := filepath.Join(root, "candidate")
	toolchain := filepath.Join(root, "toolchain")
	for _, dir := range []string{filepath.Dir(wrapper), workspace, filepath.Join(toolchain, "bin"),
		filepath.Join(root, "home"), filepath.Join(root, "gopath"), filepath.Join(root, "tmp"),
		filepath.Join(root, "gocache"), filepath.Join(root, "modcache")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, data string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "..", "scripts", "candidate-go-sandbox.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(wrapper, string(script), 0o755)
	write(filepath.Join(filepath.Dir(wrapper), "goroot"), toolchain+"\n", 0o644)
	write(filepath.Join(filepath.Dir(wrapper), "workspace"), workspace+"\n", 0o644)
	controllerFile := filepath.Join(root, "controller")
	write(controllerFile, "fixture", 0o600)
	hostNetwork, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(toolchain, "bin", "go"), fmt.Sprintf(`#!/bin/bash
set -euo pipefail
[[ ! -e %q ]]
[[ -z "${GOORT_TEST_SECRET:-}" ]]
[[ "$(readlink /proc/self/ns/net)" != %q ]]
if touch candidate-write || touch "$GOMODCACHE"/module-write; then exit 1; fi
touch "$GOCACHE"/cache-write
`, controllerFile, hostNetwork), 0o755)
	cmd := exec.CommandContext(t.Context(), wrapper)
	cmd.Dir = workspace
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "HOME=" + filepath.Join(root, "home"),
		"GOPATH=" + filepath.Join(root, "gopath"), "TMPDIR=" + filepath.Join(root, "tmp"),
		"GOCACHE=" + filepath.Join(root, "gocache"), "GOMODCACHE=" + filepath.Join(root, "modcache"),
		"GOORT_TEST_SECRET=sentinel",
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("candidate sandbox: %v\n%s", err, out)
	}
}
