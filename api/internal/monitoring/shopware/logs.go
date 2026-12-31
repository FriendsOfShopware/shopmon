package shopware

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/friendsofshopware/shopmon/api/internal/monitoring"
	shopwareclient "github.com/friendsofshopware/shopmon/api/internal/shopware"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/logs"
)

func (g *Gateway) LogFiles(ctx context.Context, credentials monitoring.StoredCredentials) ([]string, error) {
	client, err := g.client(credentials)
	if err != nil {
		return nil, err
	}
	files, err := logs.Files(ctx, client)
	if err != nil {
		return nil, logError(err)
	}
	return files, nil
}

func (g *Gateway) LogEntries(ctx context.Context, credentials monitoring.StoredCredentials, file string, offset, limit int) (monitoring.LogPage, error) {
	client, err := g.client(credentials)
	if err != nil {
		return monitoring.LogPage{}, err
	}
	page, err := logs.Read(ctx, client, file, offset, limit)
	if err != nil {
		// FroshTools answers 400 for a file that is not in its list, which is
		// what a rotated or deleted file looks like.
		if apiErr, ok := errors.AsType[*shopwareclient.ApiError](err); ok && apiErr.StatusCode == http.StatusBadRequest && apiErr.OAuthCode == "" {
			return monitoring.LogPage{}, monitoring.ErrLogFileNotFound
		}
		return monitoring.LogPage{}, logError(err)
	}
	entries := make([]monitoring.LogEntry, len(page.Entries))
	for i, entry := range page.Entries {
		entries[i] = monitoring.LogEntry(entry)
	}
	return monitoring.LogPage{Entries: entries, HasMore: page.HasMore}, nil
}

func logError(err error) error {
	if missing := shopwareclient.MissingPrivileges(err); len(missing) > 0 {
		return &monitoring.LogPrivilegeError{Missing: missing}
	}
	if shopwareclient.ClassifyFailure(err).Class == shopwareclient.FailureNotFound {
		return monitoring.ErrLogsUnsupported
	}
	return fmt.Errorf("%w: read shop logs: %w", monitoring.ErrRemoteOperation, err)
}
