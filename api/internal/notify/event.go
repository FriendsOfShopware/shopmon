// Package notify is the notification domain: it turns typed Events into
// delivered messages across pluggable Channels, honouring per-recipient
// preferences and rendering text from a shared i18n catalog.
//
// The design separates four concerns that were previously tangled together in
// the scrape job:
//
//   - Event       — what happened (typed, with structured params)
//   - Preferences — who is told and on which channels (PreferenceResolver)
//   - Channel     — how it is delivered (in-app, email, external destinations)
//   - Translator  — what it says, rendered per recipient locale
//
// Adding a new alert is "register an EventType + add translation keys". Adding a
// new delivery method is "implement one Channel". Job code does not change.
package notify

// Level is the severity of a notification, matching the persisted user
// notification levels and the frontend alert styling.
type Level string

const (
	LevelInfo    Level = "info"
	LevelWarning Level = "warning"
	LevelError   Level = "error"
)

// ScopeType identifies what a notification is about, so preferences can be
// resolved with an override chain (global -> organization -> environment).
type ScopeType string

const (
	ScopeGlobal       ScopeType = "global"
	ScopeOrganization ScopeType = "organization"
	ScopeEnvironment  ScopeType = "environment"
)

// EventType is the stable identifier for a kind of notification. It keys the
// registry (default level, channels, translation keys) and is the extension
// point for future alerts.
type EventType string

const (
	EventStatusDegraded      EventType = "status_degraded"
	EventStatusRecovered     EventType = "status_recovered"
	EventAuthError           EventType = "auth_error"
	EventDataFetchError      EventType = "data_fetch_error"
	EventCertificateExpiring EventType = "certificate_expiring"
	// EventAdvisoryDetected fires when newly published urgent advisories match
	// an environment's Composer inventory. One message covers all environments
	// of an organization: matches arrive in bursts (Shopware publishes several
	// advisories at once), and every shop gets them in the same minute.
	EventAdvisoryDetected EventType = "advisory_detected"
	// EventAdvisoryRoutine is the same for advisories that are not urgent. Off
	// unless switched on, because there are several a week.
	EventAdvisoryRoutine EventType = "advisory_routine"
	// EventAdvisorySummary lists the advisories of the week that were not
	// urgent, as the updates that close them.
	EventAdvisorySummary EventType = "advisory_summary"
	// EventAccountChanged fires when a shop's admin users, integrations or
	// permission roles changed in a way that warrants review. Batched per
	// environment: one password reset and three new roles in the same hour are
	// one message, not four. It exists alongside the status notification
	// because a shop that is already degraded produces no status transition —
	// and a new administrator on an already-red shop is precisely the case
	// that must not stay silent.
	EventAccountChanged EventType = "account_changed"
	// EventScrapeIssue fires when an environment's background refresh fails
	// fully or partially for an owner-fixable or persistent reason (missing
	// integration privileges, rejected credentials, unreachable shop, …).
	// Batched per scrape: one event carries every newly notifiable issue as
	// Reasons, mirroring EventAdvisoryDetected.
	EventScrapeIssue EventType = "scrape_issue"
	// EventScrapeRecovered fires when a previously notified scrape issue
	// resolves on a later successful refresh.
	EventScrapeRecovered EventType = "scrape_recovered"
	// EventScrapePaused fires when repeated total refresh failures demote an
	// environment from hourly to daily retries.
	EventScrapePaused EventType = "scrape_paused"
	// EventUptimeDown fires when an environment's API health check failed
	// several times in a row. One per incident.
	EventUptimeDown EventType = "uptime_down"
	// EventUptimeRecovered fires when that incident ends.
	EventUptimeRecovered EventType = "uptime_recovered"
)

// Link is a frontend route reference attached to a notification.
type Link struct {
	Name   string            `json:"name"`
	Params map[string]string `json:"params"`
}

// StatusReason is a single check that drove a status transition (e.g. a newly
// failing or newly recovered check). It is rendered the same way as a check:
// translate Key with Params. It travels into notification params (for the UI) and
// into the status-event timeline.
type StatusReason struct {
	Level  string         `json:"level"`
	Key    string         `json:"messageKey"`
	Params map[string]any `json:"params,omitempty"`
	Source string         `json:"source"`
}

// Event is a single thing that happened and may warrant notifying users. It
// carries only facts (keys + params); rendering into language happens per
// recipient at delivery time.
type Event struct {
	Type      EventType
	Level     Level
	ScopeType ScopeType
	ScopeID   string

	// OrgID is the organization the scope belongs to, used to resolve
	// organization-level preference overrides. Empty when not applicable.
	OrgID string

	// DedupKey uniquely identifies this notification instance. It is the
	// user_notification upsert key (idempotent re-recording) and the basis for
	// the per-event email dedup lock.
	DedupKey string

	// DestinationDedupKey identifies a delivery batch without changing the in-app upsert key.
	DestinationDedupKey string

	// DeliveryDedupKey, when set, replaces DedupKey for the limit on emails
	// and destinations, without changing the in-app upsert key.
	DeliveryDedupKey string

	// OnlyChannel, when set, limits recipient delivery to that one channel
	// (still subject to the recipient's preferences). Callers that retry
	// and track delivery per channel use it.
	OnlyChannel ChannelName

	// TitleKey and MessageKey are catalog keys rendered with Params.
	TitleKey   string
	MessageKey string
	// EmailSubjectKey overrides the registry subject when the wording depends
	// on the event (e.g. singular vs plural advisory counts). Empty means the
	// registry key is used.
	EmailSubjectKey string
	// EmailIntroKey replaces the default intro, which names one environment.
	EmailIntroKey string
	Params        map[string]any

	// Reasons are the checks that caused this event (status transitions). They
	// are surfaced in the UI and email body, and stored on the timeline.
	Reasons []StatusReason

	Link Link
}
