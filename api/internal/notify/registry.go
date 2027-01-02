package notify

import "time"

// eventMeta is the per-event-type configuration: default delivery channels, the
// email subject key, and the email dedup window. It is the single source of
// truth for how an event behaves.
type eventMeta struct {
	// destinationEnabled permits shared delivery for this registered event.
	destinationEnabled bool
	// defaultChannels are delivered when a recipient has no overriding
	// preference (Phase 1: always used).
	defaultChannels []ChannelName

	// emailSubjectKey is the catalog key for the email subject. Empty means the
	// notification title is reused as the subject.
	emailSubjectKey string

	// emailDedupTTL gates email sends behind a lock for this duration to prevent
	// spam. Zero means no email-level dedup (the in-app upsert is idempotent on
	// its own).
	emailDedupTTL time.Duration

	// optIn events are only sent where somebody switched on this very type;
	// switching a whole channel on is not enough.
	optIn bool
}

// registry maps every EventType to its behaviour. Adding an alert type is a
// matter of adding an entry here plus the matching translation keys.
var registry = map[EventType]eventMeta{
	EventStatusDegraded: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.statusDegraded.subject",
		emailDedupTTL:      time.Hour,
	},
	EventStatusRecovered: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.statusRecovered.subject",
		emailDedupTTL:      time.Hour,
	},
	EventCertificateExpiring: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.certificateExpiring.subject",
		emailDedupTTL:      24 * time.Hour,
	},
	EventAuthError: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.authError.subject",
		emailDedupTTL:      time.Hour,
	},
	EventAdvisoryDetected: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		// Only for runs that overlap or died before they recorded what they
		// sent. An advisory that comes back later has to alert again.
		emailDedupTTL: 2 * time.Hour,
	},
	EventAdvisoryRoutine: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailDedupTTL:      2 * time.Hour,
		optIn:              true,
	},
	EventAdvisorySummary: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailDedupTTL:      2 * time.Hour,
	},
	EventAccountChanged: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.accountChanged.subject",
		emailDedupTTL:      time.Hour,
	},
	EventDataFetchError: {
		// Data-fetch errors are re-recorded every scrape, so the email is gated
		// behind a one-hour dedup lock to avoid spamming while a fetch keeps
		// failing.
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.dataFetchError.subject",
		emailDedupTTL:      time.Hour,
	},
	EventScrapeIssue: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.scrapeIssue.subject",
		emailDedupTTL:      time.Hour,
	},
	EventScrapeRecovered: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.scrapeRecovered.subject",
		emailDedupTTL:      time.Hour,
	},
	EventScrapePaused: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.scrapePaused.subject",
		emailDedupTTL:      time.Hour,
	},
	// Uptime events carry one dedup key per incident and are retried until
	// every channel took them, for up to a day. The window outlasts that, so
	// a retry never resends to a channel that already got the alert.
	EventUptimeDown: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.uptimeDown.subject",
		emailDedupTTL:      48 * time.Hour,
	},
	EventUptimeRecovered: {
		destinationEnabled: true,
		defaultChannels:    []ChannelName{ChannelInApp, ChannelEmail},
		emailSubjectKey:    "email.uptimeRecovered.subject",
		emailDedupTTL:      48 * time.Hour,
	},
}

// metaFor returns the registry entry for an event type, falling back to a safe
// in-app-only default for unregistered types.
func metaFor(t EventType) eventMeta {
	if m, ok := registry[t]; ok {
		return m
	}
	return eventMeta{
		defaultChannels: []ChannelName{ChannelInApp}}
}

// orderedEventTypes is the stable display order for ListEventTypes (registry is
// a map and therefore unordered). EventAuthError and EventDataFetchError stay
// registered so historical notifications render, but scrape failures now emit
// the EventScrape* types, so the legacy ones leave the preferences list.
var orderedEventTypes = []EventType{
	EventStatusDegraded,
	EventStatusRecovered,
	EventUptimeDown,
	EventUptimeRecovered,
	EventCertificateExpiring,
	EventScrapeIssue,
	EventScrapeRecovered,
	EventScrapePaused,
	EventAdvisoryDetected,
	EventAdvisorySummary,
	EventAdvisoryRoutine,
	EventAccountChanged,
}

// EventTypeInfo describes a notifiable event type for the preferences UI.
type EventTypeInfo struct {
	Type            string
	DefaultChannels []string
	OptIn           bool
}

// ListEventTypes returns the notifiable event types and their default delivery
// channels, in a stable order. It is the single source of truth for the
// preferences UI, so new event types appear automatically.
func ListEventTypes() []EventTypeInfo {
	out := make([]EventTypeInfo, 0, len(orderedEventTypes))
	for _, t := range orderedEventTypes {
		meta := metaFor(t)
		channels := make([]string, 0, len(meta.defaultChannels))
		for _, c := range meta.defaultChannels {
			channels = append(channels, string(c))
		}
		if meta.destinationEnabled {
			channels = append(channels, string(ChannelDestination))
		}
		out = append(out, EventTypeInfo{Type: string(t), DefaultChannels: channels, OptIn: meta.optIn})
	}
	return out
}
