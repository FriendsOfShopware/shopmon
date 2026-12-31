package handler

import (
	"context"
	"errors"
	"log/slog"

	"github.com/danielgtaylor/huma/v2"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring"
	"github.com/friendsofshopware/shopmon/api/internal/ptr"
	"github.com/friendsofshopware/shopmon/api/internal/shopware"
)

const (
	maxLogPageSize = 200
	// maxLogOffset keeps the arithmetic on the shop's side in range. FroshTools
	// reads from the end of the file, so a deeper page is unusably slow anyway.
	maxLogOffset = 1_000_000
	noStore      = "no-store"
)

type getEnvironmentLogFilesOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         api.EnvironmentLogFiles
}

// GetEnvironmentLogFiles lists the shop's log files. A shop that cannot serve
// logs yet is a normal answer with a reason, so the page can say how to fix it.
func (h *Handler) GetEnvironmentLogFiles(ctx context.Context, input *environmentIDInput) (*getEnvironmentLogFilesOutput, error) {
	user, err := h.requireUser(ctx)
	if err != nil {
		return nil, err
	}

	out := &getEnvironmentLogFilesOutput{CacheControl: noStore}
	out.Body = api.EnvironmentLogFiles{Status: "available", Files: []string{}, MissingPrivileges: []string{}}

	files, err := h.monitoring.LogFiles(ctx, user.ID, int32(input.EnvironmentID))
	if privilege, ok := errors.AsType[*monitoring.LogPrivilegeError](err); ok {
		out.Body.Status = "missing_privilege"
		out.Body.MissingPrivileges = privilege.Missing
		return out, nil
	}
	if errors.Is(err, monitoring.ErrLogsUnsupported) {
		out.Body.Status = "unsupported"
		return out, nil
	}
	if err != nil {
		return nil, h.logReadError(ctx, input.EnvironmentID, err)
	}
	out.Body.Files = files
	return out, nil
}

type getEnvironmentLogEntriesInput struct {
	EnvironmentID api.EnvironmentId `path:"environmentId" doc:"Environment ID"`
	File          string            `query:"file" required:"true" doc:"Log file name as returned by the file list"`
	Offset        int               `query:"offset" default:"0" doc:"Number of newest lines to skip"`
	Limit         int               `query:"limit" default:"100" doc:"Number of lines, at most 200"`
}

type getEnvironmentLogEntriesOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         api.EnvironmentLogEntries
}

// GetEnvironmentLogEntries reads one page of a log file from the shop, newest
// line first.
func (h *Handler) GetEnvironmentLogEntries(ctx context.Context, input *getEnvironmentLogEntriesInput) (*getEnvironmentLogEntriesOutput, error) {
	user, err := h.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if input.File == "" {
		return nil, huma.Error400BadRequest("file is required")
	}
	if input.Limit < 1 || input.Limit > maxLogPageSize {
		return nil, huma.Error400BadRequest("limit must be between 1 and 200")
	}
	if input.Offset < 0 || input.Offset > maxLogOffset {
		return nil, huma.Error400BadRequest("offset must be between 0 and 1000000")
	}

	page, err := h.monitoring.LogEntries(ctx, user.ID, int32(input.EnvironmentID), input.File, input.Offset, input.Limit)
	if err != nil {
		return nil, h.logReadError(ctx, input.EnvironmentID, err)
	}

	entries := make([]api.EnvironmentLogEntry, len(page.Entries))
	for i, entry := range page.Entries {
		entries[i] = api.EnvironmentLogEntry{
			Date:      ptr.NonEmpty(entry.Date),
			Channel:   ptr.NonEmpty(entry.Channel),
			Level:     ptr.NonEmpty(entry.Level),
			Message:   entry.Message,
			Context:   ptr.NonEmpty(entry.Context),
			Extra:     ptr.NonEmpty(entry.Extra),
			Truncated: entry.Truncated,
		}
	}
	return &getEnvironmentLogEntriesOutput{
		CacheControl: noStore,
		Body: api.EnvironmentLogEntries{
			Entries:    entries,
			HasMore:    page.HasMore,
			NextOffset: input.Offset + len(entries),
		},
	}, nil
}

func (h *Handler) logReadError(ctx context.Context, environmentID api.EnvironmentId, err error) error {
	switch {
	case errors.Is(err, monitoring.ErrEnvironmentNotFound):
		return huma.Error404NotFound("environment not found")
	case errors.Is(err, monitoring.ErrManagerRequired):
		return huma.Error403Forbidden(errManagerRequired)
	case errors.Is(err, monitoring.ErrNotAuthorized):
		return huma.Error403Forbidden("not a member of this organization")
	case errors.Is(err, monitoring.ErrLogFileNotFound):
		return huma.Error404NotFound("log file not found")
	case errors.Is(err, monitoring.ErrLogsUnsupported):
		return huma.Error502BadGateway("the shop does not serve log files")
	}
	if _, ok := errors.AsType[*monitoring.LogPrivilegeError](err); ok {
		return huma.Error502BadGateway("the shop integration is not allowed to read logs")
	}

	slog.ErrorContext(ctx, "failed to read environment logs", "environmentID", environmentID, "error", err)
	if !errors.Is(err, monitoring.ErrRemoteOperation) {
		return huma.Error500InternalServerError("failed to read logs")
	}
	if errors.Is(err, shopware.ErrResponseTooLarge) {
		return huma.Error502BadGateway("the log lines are too large to load")
	}
	if apiErr, ok := errors.AsType[*shopware.ApiError](err); ok && apiErr.StatusCode >= 500 {
		return huma.Error502BadGateway("the shop answered with an error while reading the logs")
	}
	return huma.Error502BadGateway(shopware.ConnectionErrorMessage(err))
}
