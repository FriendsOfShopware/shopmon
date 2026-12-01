package sitespeed

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	goqueue "github.com/shyim/go-queue"

	"github.com/friendsofshopware/shopmon/api/internal/httputil"
)

const (
	// upstreamMaxAttempts is the whole budget for one measurement, including
	// the first call. Each attempt checks GET /healthz before POST /api/result/{id}.
	// sitespeed.io-api returns HTTP 500 when the analysis pod is killed, times
	// out, or cannot be scheduled. HTTP 503 is the proxy response when that
	// service's own pods are down. The health check is cheap; the POST starts
	// a pod. A failed health check does not start a measurement.
	//
	// The queue's 5s/10s/20s retries are not stacked on top: once this budget
	// is spent the measurement is terminal and logged as such.
	upstreamMaxAttempts = 4
	upstreamBaseDelay   = 15 * time.Second
	upstreamMaxDelay    = 60 * time.Second
	preflightTimeout    = 5 * time.Second
)

// errUpstreamExhausted is a transient sitespeed HTTP failure whose retry
// budget is spent. It is distinct from ErrInvalidURL: bad configuration never
// reaches the service, and an upstream outage is not treated as bad config.
var errUpstreamExhausted = errors.New("sitespeed upstream retries exhausted")

func (s *Service) callSitespeed(ctx context.Context, log *slog.Logger, environmentID int32, recordID string, reqBody []byte) (*http.Response, error) {
	endpoint := fmt.Sprintf("%s/api/result/%s", s.cfg.SitespeedEndpoint, recordID)
	preflightClient := newSitespeedClient(preflightTimeout)
	analysisClient := newSitespeedClient(300 * time.Second)

	var lastStatus int
	var lastDuration time.Duration
	failedPreflight := false
	for attempt := 1; attempt <= upstreamMaxAttempts; attempt++ {
		proceed, status, duration, err := s.preflightSitespeed(ctx, preflightClient, log, attempt)
		if err != nil {
			if status != 0 {
				annotateUpstream(ctx, recordID, status, attempt, true)
			}
			return nil, err
		}
		if !proceed {
			lastStatus, lastDuration, failedPreflight = status, duration, true
			if attempt == upstreamMaxAttempts {
				break
			}
			if err := s.pause(ctx, log, status, attempt); err != nil {
				annotateUpstream(ctx, recordID, status, attempt, true)
				return nil, fmt.Errorf("wait before sitespeed retry: %w", err)
			}
			continue
		}

		resp, status, duration, err := s.postAnalysis(ctx, analysisClient, log, environmentID, endpoint, reqBody, attempt)
		if err != nil {
			if status != 0 {
				annotateUpstream(ctx, recordID, status, attempt, false)
			}
			return nil, err
		}
		if resp != nil {
			annotateUpstream(ctx, recordID, status, attempt, false)
			return resp, nil
		}

		lastStatus, lastDuration, failedPreflight = status, duration, false
		if attempt == upstreamMaxAttempts {
			break
		}
		if err := s.pause(ctx, log, status, attempt); err != nil {
			annotateUpstream(ctx, recordID, status, attempt, false)
			return nil, fmt.Errorf("wait before sitespeed retry: %w", err)
		}
	}

	annotateUpstream(ctx, recordID, lastStatus, upstreamMaxAttempts, failedPreflight)
	log.ErrorContext(ctx, "sitespeed measurement failed",
		"status", lastStatus,
		"durationMs", lastDuration.Milliseconds(),
		"attempts", upstreamMaxAttempts,
		"preflight", failedPreflight,
	)
	return nil, goqueue.Unrecoverable(fmt.Errorf("%w: sitespeed service returned HTTP %d after %d attempts", errUpstreamExhausted, lastStatus, upstreamMaxAttempts))
}

// preflightSitespeed calls GET /healthz. proceed is true when the analysis
// may start: the service is healthy, or it has no health route (404/405).
// A transient 5xx returns proceed=false and a nil error so the caller waits
// and does not POST. Other outcomes are returned as terminal or queue-retryable
// errors and do not start a measurement.
func (s *Service) preflightSitespeed(ctx context.Context, client *http.Client, log *slog.Logger, attempt int) (proceed bool, status int, duration time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.SitespeedEndpoint+"/healthz", nil)
	if err != nil {
		return false, 0, 0, goqueue.Unrecoverable(fmt.Errorf("invalid sitespeed service request"))
	}

	start := time.Now()
	resp, err := client.Do(req)
	duration = time.Since(start)
	if err != nil {
		// Transport failures stay retryable for the queue and must not burn
		// the upstream budget or start an analysis.
		return false, 0, duration, fmt.Errorf("call sitespeed: %w", err)
	}
	defer discardBody(resp.Body)

	log.InfoContext(ctx, "sitespeed service preflight",
		"status", resp.StatusCode,
		"durationMs", duration.Milliseconds(),
		"attempt", attempt,
	)
	status = resp.StatusCode
	switch {
	case status >= 200 && status < 300:
		return true, status, duration, nil
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
		return true, status, duration, nil
	case transientUpstreamStatus(status):
		return false, status, duration, nil
	case permanentUpstreamStatus(status):
		return false, status, duration, goqueue.Unrecoverable(fmt.Errorf("sitespeed service returned HTTP %d", status))
	default:
		return false, status, duration, fmt.Errorf("sitespeed service returned HTTP %d", status)
	}
}

// postAnalysis performs one measurement request.
// A 2xx response is returned open for the caller to read.
// A transient 5xx returns a nil response and a nil error so the caller can retry.
// Any other outcome is a non-nil error and does not retry inside this budget.
func (s *Service) postAnalysis(ctx context.Context, client *http.Client, log *slog.Logger, environmentID int32, endpoint string, reqBody []byte, attempt int) (*http.Response, int, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return nil, 0, 0, goqueue.Unrecoverable(fmt.Errorf("invalid sitespeed service request for environment %d", environmentID))
	}
	req.Header.Set("Authorization", "Bearer "+s.cfg.SitespeedAPIKey)
	req.Header.Set("Content-Type", "application/json")

	start := time.Now()
	resp, err := client.Do(req)
	duration := time.Since(start)
	if err != nil {
		return nil, 0, duration, fmt.Errorf("call sitespeed: %w", err)
	}

	log.InfoContext(ctx, "sitespeed service response",
		"status", resp.StatusCode,
		"durationMs", duration.Milliseconds(),
		"attempt", attempt,
	)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, resp.StatusCode, duration, nil
	}

	status := resp.StatusCode
	discardBody(resp.Body)
	if transientUpstreamStatus(status) {
		return nil, status, duration, nil
	}
	statusErr := fmt.Errorf("sitespeed service returned HTTP %d", status)
	if permanentUpstreamStatus(status) {
		return nil, status, duration, goqueue.Unrecoverable(statusErr)
	}
	return nil, status, duration, statusErr
}

func (s *Service) pause(ctx context.Context, log *slog.Logger, status, attempt int) error {
	delay := upstreamBackoff(attempt)
	log.InfoContext(ctx, "retrying sitespeed service",
		"status", status,
		"attempt", attempt,
		"delayMs", delay.Milliseconds(),
	)
	return s.wait(ctx, delay)
}

func newSitespeedClient(timeout time.Duration) *http.Client {
	client := httputil.NewHTTPClient(httputil.WithTimeout(timeout))
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func discardBody(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 4<<20))
	_ = body.Close()
}

// transientUpstreamStatus reports HTTP responses caused by the sitespeed
// service being down or failing a run. 408 and 429 stay on the queue retry
// path; they are not the 500/503 pod failures this budget is for.
func transientUpstreamStatus(status int) bool {
	return status >= 500
}

// permanentUpstreamStatus reports a response that will not succeed on retry:
// redirects and client errors other than timeout and rate limiting.
func permanentUpstreamStatus(status int) bool {
	return status >= 300 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests
}

func upstreamBackoff(failedAttempt int) time.Duration {
	if failedAttempt < 1 {
		failedAttempt = 1
	}
	delay := upstreamBaseDelay
	for i := 1; i < failedAttempt; i++ {
		if delay >= upstreamMaxDelay/2 {
			return upstreamMaxDelay
		}
		delay *= 2
	}
	if delay > upstreamMaxDelay {
		return upstreamMaxDelay
	}
	return delay
}

func (s *Service) wait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	if s.sleep != nil {
		return s.sleep(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func annotateUpstream(ctx context.Context, recordID string, status, attempts int, preflight bool) {
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.String("sitespeed.record_id", recordID),
		attribute.Int("sitespeed.upstream.status", status),
		attribute.Int("sitespeed.attempts", attempts),
		attribute.Bool("sitespeed.preflight", preflight),
	)
}

func messageID(ctx context.Context) string {
	envelope := goqueue.EnvelopeFromContext(ctx)
	if envelope == nil {
		return ""
	}
	return envelope.ID
}
