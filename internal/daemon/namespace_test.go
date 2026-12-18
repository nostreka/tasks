package daemon_test

import (
	"path/filepath"
	"testing"

	"github.com/nostreka/tasks/internal/config"
	"github.com/nostreka/tasks/internal/daemon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupMockEnv creates a temp dir and points $NTSK_HOME and $NTSK_DB at it
// for the test's lifetime. Returns the temp dir so callers can construct
// dbhash-derived paths or layer additional env vars on top before calling
// daemon.NewNamespace().
func setupMockEnv(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("NTSK_HOME", tmp)
	t.Setenv("NTSK_DB", filepath.Join(tmp, "tasks.db"))
	return tmp
}

func TestNamespace_DataDirIsKataHomeRuntime(t *testing.T) {
	tmp := setupMockEnv(t)

	ns, err := daemon.NewNamespace()
	require.NoError(t, err)
	hash := config.DBHash(filepath.Join(tmp, "tasks.db"))
	assert.Equal(t, filepath.Join(tmp, "runtime", hash), ns.DataDir)
	assert.Equal(t, hash, ns.DBHash)
}

func TestNamespace_SocketDirHonorsXDGRuntimeDir(t *testing.T) {
	setupMockEnv(t)
	xdg := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", xdg)

	ns, err := daemon.NewNamespace()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(xdg, "ntsk", ns.DBHash), ns.SocketDir)
}

func TestNamespaceSeparatesPostgresSchemas(t *testing.T) {
	t.Setenv("NTSK_HOME", t.TempDir())
	t.Setenv("NTSK_DSN", "postgres://user@db.example/kata?sslmode=verify-full")
	t.Setenv("NTSK_POSTGRES_SCHEMA", "alpha")
	alpha, err := daemon.NewNamespace()
	require.NoError(t, err)

	t.Setenv("NTSK_POSTGRES_SCHEMA", "beta")
	beta, err := daemon.NewNamespace()
	require.NoError(t, err)

	assert.NotEqual(t, alpha.DBHash, beta.DBHash)
	assert.NotEqual(t, alpha.DataDir, beta.DataDir)
	assert.NotEqual(t, alpha.SocketDir, beta.SocketDir)
}

func TestNamespace_SocketDirFallsBackToTmpDir(t *testing.T) {
	setupMockEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", "/var/folders/xy")

	ns, err := daemon.NewNamespace()
	require.NoError(t, err)
	assert.Contains(t, ns.SocketDir, "ntsk-")
	assert.Contains(t, ns.SocketDir, ns.DBHash)
}
