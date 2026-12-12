package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/events"
)

// DatabaseSpace is how large the database file is and how much of it is
// free.
type DatabaseSpace struct {
	FileBytes int64 `json:"fileBytes" doc:"The database file's size in bytes, without its write-ahead log"`
	FreeBytes int64 `json:"freeBytes" doc:"Bytes of the file that are free pages: kept for later writes until a compaction gives them back to the disk"`
}

type databaseSpaceOutput struct {
	Body DatabaseSpace
}

type compactDatabaseOutput struct {
	Body struct {
		Job events.Job `json:"job" doc:"The database.compact job, or the one already queued or running"`
	}
}

// registerAdminDatabase adds the database's size and compacting it, in
// Settings > Monitoring.
func registerAdminDatabase(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "getDatabaseSpace", Method: http.MethodGet, Path: "/api/v1/admin/database",
		Summary: "The database file's size and how much of it is free", Tags: tags, Errors: errs,
	}, d.getDatabaseSpace)

	huma.Register(api, huma.Operation{
		OperationID: "compactDatabase", Method: http.MethodPost, Path: "/api/v1/admin/database/compact",
		Summary:     "Queue the job that gives the database's free pages back to the disk",
		Description: "The job rewrites the database file (VACUUM). It needs free disk space about the size of the data, and other writes wait while it runs. A compaction already queued or running is returned instead of a new one.",
		Tags:        tags, Errors: errs, DefaultStatus: http.StatusAccepted,
	}, d.compactDatabase)
}

// getDatabaseSpace serves GET /api/v1/admin/database.
func (d Deps) getDatabaseSpace(ctx context.Context, _ *struct{}) (*databaseSpaceOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	space, err := a.DatabaseSpace(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "read database space", err)
	}
	return &databaseSpaceOutput{Body: DatabaseSpace{FileBytes: space.FileBytes, FreeBytes: space.FreeBytes}}, nil
}

// compactDatabase serves POST /api/v1/admin/database/compact.
func (d Deps) compactDatabase(ctx context.Context, _ *struct{}) (*compactDatabaseOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	run, _, err := a.StartCompact(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "start database compaction", err)
	}
	out := &compactDatabaseOutput{}
	out.Body.Job = jobJSON(run)
	return out, nil
}
