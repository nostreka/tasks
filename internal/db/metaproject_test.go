package db_test

import (
	"encoding/json"
	"testing"

	"github.com/nostreka/tasks/internal/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNormalizeMetaprojectMetadataCanonicalizesEmptyForms catches metadata that
// is semantically empty but not literally "null" — a whitespace-padded null
// decodes to a nil map, so returning the raw bytes would hand the schema a
// non-object and surface as a generic write failure instead of validation.
func TestNormalizeMetaprojectMetadataCanonicalizesEmptyForms(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"", "null", " null ", "\n null\t", "{}"} {
		got, err := db.NormalizeMetaprojectMetadata(json.RawMessage(raw))
		require.NoErrorf(t, err, "input %q", raw)
		assert.Equalf(t, "{}", got, "input %q must normalize to an empty object", raw)
	}

	got, err := db.NormalizeMetaprojectMetadata(json.RawMessage(`{"docs":["example/tooling"]}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"docs":["example/tooling"]}`, got)

	for _, raw := range []string{`[]`, `"text"`, `7`, `{`} {
		_, err := db.NormalizeMetaprojectMetadata(json.RawMessage(raw))
		assert.ErrorIsf(t, err, db.ErrInvalidMetaproject, "input %q must be rejected", raw)
	}
}
