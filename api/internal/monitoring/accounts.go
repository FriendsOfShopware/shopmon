package monitoring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"unicode/utf8"
)

var (
	// ErrAccountEventNotFound is returned when the event does not belong to
	// the environment, or no longer exists.
	ErrAccountEventNotFound = errors.New("account event not found")
	// ErrAccountEventAlreadyAcknowledged keeps a double submit from looking
	// like it recorded a second review.
	ErrAccountEventAlreadyAcknowledged = errors.New("account event already acknowledged")
	// ErrAccountEventChanged means a scrape refreshed the finding with a newer
	// state after the reviewer's page was rendered. Confirming the older view
	// would close a finding nobody has read.
	ErrAccountEventChanged = errors.New("account event changed since it was read")
)

// maxAcknowledgeNoteLen bounds the reviewer's note before it is stored.
const maxAcknowledgeNoteLen = 500

// AcknowledgeAccountEvent records that a reviewer accepted an account change
// and refreshes the environment so the finding stops colouring its status.
func (s *Service) AcknowledgeAccountEvent(ctx context.Context, userID string, environmentID int32, eventID int64, revision int32, note *string) error {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return err
	}

	// The revision pins what the reviewer actually saw. A scrape can refresh an
	// open finding with a worse state between the page being rendered and the
	// click, and closing it on the strength of the older view would bury a
	// change nobody has read.
	if err := s.repository.AcknowledgeAccountEvent(ctx, environmentID, eventID, revision, userID, boundNote(note)); err != nil {
		return err
	}

	s.refreshAfterAcknowledge(ctx, environmentID)
	return nil
}

// ReviewedAccountEvent is a finding together with the revision the reviewer saw.
type ReviewedAccountEvent struct {
	ID       int64
	Revision int32
}

// AcknowledgeAccountEvents records the review of several findings at once and
// returns how many were acknowledged.
//
// A finding that changed since it was read, or that somebody else already
// handled, is skipped rather than failing the batch: one finding refreshed by
// a scrape must not cost the reviewer the rest of the selection. The whole
// batch queues a single refresh, where confirming one by one scrapes the shop
// once per finding.
func (s *Service) AcknowledgeAccountEvents(ctx context.Context, userID string, environmentID int32, events []ReviewedAccountEvent, note *string) (int, error) {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return 0, err
	}

	acknowledged, err := s.repository.AcknowledgeAccountEvents(ctx, environmentID, events, userID, boundNote(note))
	// Findings confirmed before a failure stay confirmed, so the status has to
	// follow them even then -- including when the reviewer closed the page and
	// cancelled the request. Detached from the request, the refresh needs a
	// deadline of its own: a blocked queue must not hold the handler forever.
	if acknowledged > 0 {
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), accountRefreshTimeout)
		defer cancel()
		s.refreshAfterAcknowledge(refreshCtx, environmentID)
	}
	return acknowledged, err
}

// SetAccountMonitoring turns account monitoring on or off for one environment.
func (s *Service) SetAccountMonitoring(ctx context.Context, userID string, environmentID int32, enabled bool) error {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return err
	}

	if err := s.repository.SetAccountMonitoring(ctx, environmentID, enabled, userID); err != nil {
		return fmt.Errorf("set account monitoring: %w", err)
	}

	s.refreshAfterAcknowledge(ctx, environmentID)
	return nil
}

// refreshAfterAcknowledge queues a scrape so the environment status is
// recomputed now rather than at the next hourly run.
//
// Deliberately unthrottled. A throttle looks attractive -- acknowledging
// several findings in a row then hits the shop once instead of five times --
// but it drops the later requests rather than coalescing them: a confirmation
// arriving after a scrape has already read the open findings would queue
// nothing, and the status would stay red until the next hourly run. Correct
// status beats saving a handful of requests on a rare human action.
//
// A failure here is not fatal: the scheduled scrape corrects the status either
// way, it just takes longer.
func (s *Service) refreshAfterAcknowledge(ctx context.Context, environmentID int32) {
	if s.jobs == nil {
		return
	}
	if err := s.jobs.DispatchEnvironmentScrape(ctx, environmentID); err != nil {
		slog.WarnContext(ctx, "failed to queue refresh after account acknowledgement",
			"environmentId", environmentID, "error", err)
	}
}

// boundNote caps the reviewer's note.
//
// Counted and cut in runes, not bytes: Huma validates maxLength by character
// count, so a note of 500 accented characters is well over 500 bytes. Slicing
// bytes would split the final character, and Postgres rejects the invalid
// UTF-8 that results -- losing the acknowledgement over a note.
func boundNote(note *string) *string {
	if note == nil || *note == "" {
		return nil
	}
	s := *note
	if utf8.RuneCountInString(s) > maxAcknowledgeNoteLen {
		s = string([]rune(s)[:maxAcknowledgeNoteLen])
	}
	return &s
}
