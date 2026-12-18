package api

import "github.com/nostreka/tasks/internal/db"

type ListMetaprojectsRequest struct{}

type ListMetaprojectsResponse struct {
	Body struct {
		Metaprojects []db.Metaproject `json:"metaprojects"`
	}
}

type CreateMetaprojectRequest struct {
	Body struct {
		Name     string        `json:"name" minLength:"1"`
		Body     string        `json:"body,omitempty"`
		Metadata JSONRawObject `json:"metadata,omitempty"`
		Actor    string        `json:"actor,omitempty"`
	}
}

type MetaprojectMutationResponse struct {
	ETag string `header:"ETag"`
	Body struct {
		Metaproject db.Metaproject `json:"metaproject"`
		Event       *db.Event      `json:"event,omitempty"`
		Changed     bool           `json:"changed"`
	}
}

type ShowMetaprojectRequest struct {
	Ref string `path:"ref" required:"true" doc:"Metaproject UID or name"`
}

type ShowMetaprojectResponse struct {
	ETag string `header:"ETag"`
	Body struct {
		Metaproject db.Metaproject `json:"metaproject"`
	}
}

type PatchMetaprojectRequest struct {
	Ref     string `path:"ref" required:"true"`
	IfMatch string `header:"If-Match" required:"true"`
	Body    struct {
		Name     *string    `json:"name,omitempty"`
		Body     *string    `json:"body,omitempty"`
		Metadata JSONRawMap `json:"metadata,omitempty" doc:"Per-key metadata merge patch; null values remove keys"`
		Actor    string     `json:"actor,omitempty"`
	}
}

type DeleteMetaprojectRequest struct {
	Ref     string `path:"ref" required:"true"`
	IfMatch string `header:"If-Match" required:"true"`
	Actor   string `query:"actor,omitempty"`
}

type DeleteMetaprojectResponse struct{}

type MetaprojectMembersRequest struct {
	Ref  string `path:"ref" required:"true"`
	Body struct {
		IssueUIDs []string `json:"issue_uids" minItems:"1" doc:"Stable task UIDs; the complete batch is applied atomically"`
		Actor     string   `json:"actor,omitempty"`
	}
}

type MetaprojectMembersResponse struct {
	Body struct {
		Events  []db.Event `json:"events"`
		Changed bool       `json:"changed"`
	}
}

type ListMetaprojectIssuesRequest struct {
	Ref    string `path:"ref" required:"true"`
	Status string `query:"status,omitempty" enum:"open,closed,"`
	Limit  int    `query:"limit,omitempty" minimum:"0"`
}
