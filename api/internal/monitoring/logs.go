package monitoring

import (
	"context"
	"errors"
	"fmt"
)

var (
	// ErrLogsUnsupported means the shop has no FroshTools log endpoint.
	ErrLogsUnsupported = errors.New("shop does not serve log files")
	ErrLogFileNotFound = errors.New("log file not found")
)

// LogPrivilegeError means the shop's integration may not read logs yet.
type LogPrivilegeError struct {
	Missing []string
}

func (e *LogPrivilegeError) Error() string {
	return fmt.Sprintf("integration is missing privileges: %v", e.Missing)
}

// LogEntry is one line of a shop log file. Date, Channel and Level are empty
// for lines outside Monolog's format, such as stack trace lines.
type LogEntry struct {
	Date      string
	Channel   string
	Level     string
	Message   string
	Context   string
	Extra     string
	Truncated bool
}

// LogPage is a run of log entries, newest first.
type LogPage struct {
	Entries []LogEntry
	HasMore bool
}

// LogFiles lists the environment's log files. Logs can hold personal data and
// secrets, so only organization owners and admins may read them.
func (s *Service) LogFiles(ctx context.Context, userID string, environmentID int32) ([]string, error) {
	environment, err := s.logEnvironment(ctx, userID, environmentID)
	if err != nil {
		return nil, err
	}
	return s.environments.LogFiles(ctx, storedCredentials(environment))
}

// LogEntries reads one page of a log file directly from the shop. Nothing is
// stored in Shopmon.
func (s *Service) LogEntries(ctx context.Context, userID string, environmentID int32, file string, offset, limit int) (LogPage, error) {
	environment, err := s.logEnvironment(ctx, userID, environmentID)
	if err != nil {
		return LogPage{}, err
	}
	return s.environments.LogEntries(ctx, storedCredentials(environment), file, offset, limit)
}

func (s *Service) logEnvironment(ctx context.Context, userID string, environmentID int32) (Environment, error) {
	environment, err := s.authorizedEnvironment(ctx, userID, environmentID)
	if err != nil {
		return Environment{}, err
	}
	if err := s.requireManager(ctx, userID, environment.OrganizationID); err != nil {
		return Environment{}, err
	}
	return environment, nil
}
