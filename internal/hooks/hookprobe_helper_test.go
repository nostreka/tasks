package hooks

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

var (
	hookprobeOnce sync.Once
	hookprobeBin  string
	hookprobeErr  error
)

// hookprobePath returns the absolute path to the built hookprobe binary,
// building it on first call. Subsequent calls reuse the same binary.
func hookprobePath(t testing.TB) string {
	t.Helper()
	hookprobeOnce.Do(func() {
		// Not t.TempDir(): cleanup must outlive whichever test wins the sync.Once
		// race; TestMain handles removal explicitly below.
		dir, err := os.MkdirTemp("", "hookprobe-")
		if err != nil {
			hookprobeErr = err
			return
		}
		out := filepath.Join(dir, "hookprobe")
		if runtime.GOOS == "windows" {
			out += ".exe" // Windows won't exec a binary without a recognized extension
		}
		// Test-only build of an in-tree helper; args are constants.
		cmd := exec.Command("go", "build", "-o", out, "./hookprobe") //nolint:gosec // test build
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			hookprobeErr = fmt.Errorf("go build ./hookprobe: %w: %s", err, stderr.String())
			return
		}
		hookprobeBin = out
	})
	if hookprobeErr != nil {
		t.Fatalf("build hookprobe: %v", hookprobeErr)
	}
	return hookprobeBin
}

// TestMain cleans up the cached binary directory.
func TestMain(m *testing.M) {
	code := m.Run()
	if hookprobeBin != "" {
		_ = os.RemoveAll(filepath.Dir(hookprobeBin))
	}
	os.Exit(code)
}
