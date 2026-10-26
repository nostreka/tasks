//go:build windows || !cgo

package vector

import (
	"strconv"
	"strings"

	kitvec "go.kenn.io/kit/vector"
	_ "modernc.org/sqlite"     // pure-Go SQLite driver registered as "sqlite"
	_ "modernc.org/sqlite/vec" // register the sqlite-vec extension
)

// sidecarDriver selects the database/sql driver the vector sidecar opens
// with. The cgo sqlite-vec bindings do not build on Windows, so this build
// registers the pure-Go extension and opens modernc's "sqlite" driver.
// driver_cgo.go substitutes mattn/go-sqlite3 on cgo Unix builds.
const sidecarDriver = "sqlite"

// sidecarDSN builds the modernc "sqlite" DSN for the sidecar. Connection-local
// settings live here so every pooled connection receives them; ConfigureWAL
// enables WAL separately after fast-mode settings take effect.
func sidecarDSN(path string, fast bool) string {
	pragmas := []string{"_pragma=busy_timeout(5000)"}
	if fast {
		pragmas = append(pragmas,
			"_pragma=synchronous(OFF)",
			"_pragma=temp_store(MEMORY)",
		)
	}
	return path + "?" + strings.Join(pragmas, "&")
}

func sidecarVectorValue(vector kitvec.Vector) (string, any, error) {
	var value strings.Builder
	value.WriteByte('[')
	for i, component := range vector {
		if i > 0 {
			value.WriteByte(',')
		}
		value.WriteString(strconv.FormatFloat(float64(component), 'g', -1, 32))
	}
	value.WriteByte(']')
	return "vec_f32(?)", value.String(), nil
}
