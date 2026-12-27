package api_test

import (
	"encoding/json"
	"testing"

	"github.com/nostreka/tasks/internal/api"
	"github.com/nostreka/tasks/internal/metadata"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestActionRequest_RoundTripWithEvidence pins the close-action wire shape
// (anti-agent-justification): message, evidence, and dry_run fields land on
// Body, and Evidence decodes via its UnmarshalJSON union check.
func TestActionRequest_RoundTripWithEvidence(t *testing.T) {
	in := `{
      "actor": "wesm",
      "reason": "done",
      "message": "Fixed Safari callback double-submit.",
      "evidence": [{"type":"commit","sha":"abc1234"}],
      "dry_run": false
    }`
	var req api.ActionRequest
	require.NoError(t, json.Unmarshal([]byte(in), &req.Body))
	assert.Equal(t, "done", req.Body.Reason)
	assert.Equal(t, "Fixed Safari callback double-submit.", req.Body.Message)
	require.Len(t, req.Body.Evidence, 1)
	assert.Equal(t, api.EvidenceCommit, req.Body.Evidence[0].Type)
}

// TestMetadataKeyConstantsMirrorRegistry verifies that every api-package
// metadata key constant resolves to a server-reserved registry entry,
// catching any typos or registry/constant skew at test time.
func TestMetadataKeyConstantsMirrorRegistry(t *testing.T) {
	for _, k := range []string{
		api.MetadataKeyScheduledOn, api.MetadataKeyDeadlineOn, api.MetadataKeySomeday,
		api.MetadataKeyChecklist, api.MetadataKeyTimezone,
	} {
		_, ok := metadata.IssueRegistry[k]
		assert.True(t, ok, "api constant %q absent from issue registry", k)
	}
	for _, k := range []string{
		api.ProjectMetadataKeyArea,
	} {
		_, ok := metadata.ProjectRegistry[k]
		assert.True(t, ok, "api constant %q absent from project registry", k)
	}
}
