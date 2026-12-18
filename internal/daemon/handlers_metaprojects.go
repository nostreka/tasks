package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/nostreka/tasks/internal/api"
	"github.com/nostreka/tasks/internal/db"
)

// Metaprojects are instance-wide. The host-access default therefore requires
// all-project authority before any group lookup or mutation.
func registerMetaprojectHandlers(humaAPI huma.API, cfg ServerConfig) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "listMetaprojects", Method: http.MethodGet, Path: "/api/v1/metaprojects",
	}, func(ctx context.Context, _ *api.ListMetaprojectsRequest) (*api.ListMetaprojectsResponse, error) {
		groups, err := cfg.DB.ListMetaprojects(ctx)
		if err != nil {
			return nil, metaprojectAPIError(err)
		}
		if groups == nil {
			groups = []db.Metaproject{}
		}
		out := &api.ListMetaprojectsResponse{}
		out.Body.Metaprojects = groups
		return out, nil
	})
	huma.Register(humaAPI, huma.Operation{
		OperationID: "createMetaproject", Method: http.MethodPost, Path: "/api/v1/metaprojects", DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *api.CreateMetaprojectRequest) (*api.MetaprojectMutationResponse, error) {
		actor, err := attributedActor(ctx, in.Body.Actor)
		if err != nil {
			return nil, err
		}
		group, event, err := cfg.DB.CreateMetaproject(ctx, db.CreateMetaprojectIn{
			Name: in.Body.Name, Body: in.Body.Body, Metadata: json.RawMessage(in.Body.Metadata), Actor: actor,
		})
		if err != nil {
			return nil, metaprojectAPIError(err)
		}
		cfg.Publish().Event(event.ProjectID, event)
		return metaprojectMutationResponse(group, &event, true), nil
	})
	huma.Register(humaAPI, huma.Operation{
		OperationID: "showMetaproject", Method: http.MethodGet, Path: "/api/v1/metaprojects/{ref}",
	}, func(ctx context.Context, in *api.ShowMetaprojectRequest) (*api.ShowMetaprojectResponse, error) {
		group, err := cfg.DB.GetMetaproject(ctx, in.Ref)
		if err != nil {
			return nil, metaprojectAPIError(err)
		}
		out := &api.ShowMetaprojectResponse{ETag: fmt.Sprintf(`"rev-%d"`, group.Revision)}
		out.Body.Metaproject = group
		return out, nil
	})
	huma.Register(humaAPI, huma.Operation{
		OperationID: "patchMetaproject", Method: http.MethodPatch, Path: "/api/v1/metaprojects/{ref}",
	}, func(ctx context.Context, in *api.PatchMetaprojectRequest) (*api.MetaprojectMutationResponse, error) {
		actor, err := attributedActor(ctx, in.Body.Actor)
		if err != nil {
			return nil, err
		}
		revision, err := parseIfMatchRevision(in.IfMatch)
		if err != nil {
			return nil, err
		}
		result, err := cfg.DB.PatchMetaproject(ctx, db.PatchMetaprojectIn{
			Ref: in.Ref, Name: in.Body.Name, Body: in.Body.Body, Patch: in.Body.Metadata,
			IfMatchRev: revision, Actor: actor,
		})
		if err != nil {
			return nil, metaprojectAPIError(err)
		}
		if result.Event != nil {
			cfg.Publish().Event(result.Event.ProjectID, *result.Event)
		}
		return metaprojectMutationResponse(result.Metaproject, result.Event, result.Changed), nil
	})
	huma.Register(humaAPI, huma.Operation{
		OperationID: "deleteMetaproject", Method: http.MethodDelete, Path: "/api/v1/metaprojects/{ref}", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *api.DeleteMetaprojectRequest) (*api.DeleteMetaprojectResponse, error) {
		actor, err := attributedActor(ctx, in.Actor)
		if err != nil {
			return nil, err
		}
		revision, err := parseIfMatchRevision(in.IfMatch)
		if err != nil {
			return nil, err
		}
		event, err := cfg.DB.DeleteMetaproject(ctx, db.DeleteMetaprojectIn{
			Ref: in.Ref, IfMatchRev: revision, Actor: actor,
		})
		if err != nil {
			return nil, metaprojectAPIError(err)
		}
		cfg.Publish().Event(event.ProjectID, event)
		return &api.DeleteMetaprojectResponse{}, nil
	})
	huma.Register(humaAPI, huma.Operation{
		OperationID: "addMetaprojectMembers", Method: http.MethodPost, Path: "/api/v1/metaprojects/{ref}/members",
	}, metaprojectMembersHandler(cfg, false))
	huma.Register(humaAPI, huma.Operation{
		OperationID: "removeMetaprojectMembers", Method: http.MethodDelete, Path: "/api/v1/metaprojects/{ref}/members",
	}, metaprojectMembersHandler(cfg, true))
	huma.Register(humaAPI, huma.Operation{
		OperationID: "listMetaprojectIssues", Method: http.MethodGet, Path: "/api/v1/metaprojects/{ref}/issues",
	}, func(ctx context.Context, in *api.ListMetaprojectIssuesRequest) (*api.ListAllIssuesResponse, error) {
		issues, err := cfg.DB.ListAllIssues(ctx, db.ListAllIssuesParams{
			Metaprojects: []string{in.Ref}, Status: in.Status, Limit: in.Limit,
		})
		if err != nil {
			return nil, metaprojectAPIError(err)
		}
		return globalIssueListResponse(ctx, cfg.DB, issues, true)
	})
}

func metaprojectMembersHandler(cfg ServerConfig, remove bool) func(context.Context, *api.MetaprojectMembersRequest) (*api.MetaprojectMembersResponse, error) {
	return func(ctx context.Context, in *api.MetaprojectMembersRequest) (*api.MetaprojectMembersResponse, error) {
		actor, err := attributedActor(ctx, in.Body.Actor)
		if err != nil {
			return nil, err
		}
		input := db.MetaprojectMembersIn{Ref: in.Ref, IssueUIDs: in.Body.IssueUIDs, Actor: actor}
		var events []db.Event
		if remove {
			events, err = cfg.DB.RemoveMetaprojectMembers(ctx, input)
		} else {
			events, err = cfg.DB.AddMetaprojectMembers(ctx, input)
		}
		if err != nil {
			return nil, metaprojectAPIError(err)
		}
		for _, event := range events {
			cfg.Publish().Event(event.ProjectID, event)
		}
		if events == nil {
			events = []db.Event{}
		}
		out := &api.MetaprojectMembersResponse{}
		out.Body.Events, out.Body.Changed = events, len(events) != 0
		return out, nil
	}
}

func metaprojectMutationResponse(group db.Metaproject, event *db.Event, changed bool) *api.MetaprojectMutationResponse {
	out := &api.MetaprojectMutationResponse{ETag: fmt.Sprintf(`"rev-%d"`, group.Revision)}
	out.Body.Metaproject, out.Body.Event, out.Body.Changed = group, event, changed
	return out
}

func metaprojectAPIError(err error) error {
	if conflict, ok := errors.AsType[*db.RevisionConflictError](err); ok {
		return api.NewError(http.StatusPreconditionFailed, "revision_conflict",
			fmt.Sprintf("metaproject revision is %d", conflict.CurrentRevision), "", nil)
	}
	switch {
	case errors.Is(err, db.ErrNotFound):
		return api.NewError(http.StatusNotFound, "not_found", "metaproject or task not found", "", nil)
	case errors.Is(err, db.ErrInvalidMetaproject):
		return api.NewError(http.StatusBadRequest, "validation", err.Error(), "", nil)
	case errors.Is(err, db.ErrMetaprojectNameExists):
		return api.NewError(http.StatusConflict, "name_conflict", "metaproject name already exists", "", nil)
	default:
		return internalAPIError(err)
	}
}
