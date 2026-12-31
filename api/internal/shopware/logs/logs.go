// Package logs reads a shop's log files through the FroshTools log endpoints.
//
// Log lines routinely contain personal data and sometimes secrets, so nothing
// here is stored: every read goes to the shop and the result is handed
// straight to the caller.
package logs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	filesPath = "/_action/frosh-tools/logs/files"
	filePath  = "/_action/frosh-tools/logs/file"

	// maxResponseBytes caps one page. A single log line can be arbitrarily
	// long, and the response is held in memory.
	maxResponseBytes = 16 << 20
	// maxFieldBytes caps each message, context and extra. A longer value is
	// cut and marked as truncated.
	maxFieldBytes = 64 << 10
	// maxContextScans bounds how many candidate positions are tried when
	// looking for the JSON at the end of a line.
	maxContextScans = 64

	unknown = "unknown"
)

// Fetcher is the subset of the Shopware admin client this package needs.
type Fetcher interface {
	GetLimited(ctx context.Context, path string, maxBytes int64) ([]byte, error)
}

// Entry is one line of a log file. Date, Channel and Level are empty when the
// line is not in Monolog's format, for example a stack trace line.
type Entry struct {
	Date      string
	Channel   string
	Level     string
	Message   string
	Context   string
	Extra     string
	Truncated bool
}

// Page is a run of entries, newest first.
type Page struct {
	Entries []Entry
	HasMore bool
}

type wireFile struct {
	Name string `json:"name"`
}

type wireEntry struct {
	Date    string `json:"date"`
	Channel string `json:"channel"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

// Files lists the shop's log files, most recently changed first.
func Files(ctx context.Context, client Fetcher) ([]string, error) {
	raw, err := client.GetLimited(ctx, filesPath, maxResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("fetch log files: %w", err)
	}
	var files []wireFile
	if err := json.Unmarshal(raw, &files); err != nil {
		return nil, fmt.Errorf("decode log files: %w", err)
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		if f.Name != "" {
			names = append(names, f.Name)
		}
	}
	return names, nil
}

// Read returns up to limit entries of a file, skipping the newest offset lines.
func Read(ctx context.Context, client Fetcher, file string, offset, limit int) (Page, error) {
	query := url.Values{
		"file":   {file},
		"offset": {strconv.Itoa(offset)},
		// One extra line tells whether there is another page.
		"limit": {strconv.Itoa(limit + 1)},
	}
	raw, err := client.GetLimited(ctx, filePath+"?"+query.Encode(), maxResponseBytes)
	if err != nil {
		return Page{}, fmt.Errorf("fetch log file: %w", err)
	}
	var lines []wireEntry
	if err := json.Unmarshal(raw, &lines); err != nil {
		return Page{}, fmt.Errorf("decode log file: %w", err)
	}

	page := Page{HasMore: len(lines) > limit}
	if page.HasMore {
		lines = lines[:limit]
	}
	page.Entries = make([]Entry, 0, len(lines))
	for _, line := range lines {
		page.Entries = append(page.Entries, parse(line))
	}
	return page, nil
}

// headPattern is the start of a Monolog line. FroshTools matches it greedily,
// so a message that itself contains something like "] app.ERROR:" ends up
// partly in the date field. parse puts the line back together and splits it at
// the first match instead.
var headPattern = regexp.MustCompile(`(?s)^\[([^\]]*)\] (\S+?)\.(DEBUG|INFO|NOTICE|WARNING|ERROR|CRITICAL|ALERT|EMERGENCY):(.*)$`)

func parse(line wireEntry) Entry {
	if line.Level == unknown && line.Channel == unknown && line.Date == unknown {
		entry := Entry{}
		entry.Message, entry.Truncated = truncate(line.Message)
		return entry
	}

	entry := Entry{Date: line.Date, Channel: line.Channel, Level: line.Level}
	message := line.Message
	joined := "[" + line.Date + "] " + line.Channel + "." + line.Level + ":" + line.Message
	if m := headPattern.FindStringSubmatch(joined); m != nil {
		entry.Date, entry.Channel, entry.Level, message = m[1], m[2], m[3], m[4]
	}

	message, logContext, extra := splitContext(strings.TrimSpace(message))
	var cut [3]bool
	entry.Message, cut[0] = truncate(message)
	entry.Context, cut[1] = truncate(logContext)
	entry.Extra, cut[2] = truncate(extra)
	entry.Truncated = cut[0] || cut[1] || cut[2]
	return entry
}

// splitContext separates the "context" and "extra" JSON values that Monolog's
// line formatter appends to a message. Empty values are dropped. A message
// without them is returned unchanged.
func splitContext(message string) (text, logContext, extra string) {
	scans := 0
	for i := 0; i < len(message) && scans < maxContextScans; i++ {
		if message[i] != '{' && message[i] != '[' {
			continue
		}
		if i > 0 && message[i-1] != ' ' {
			continue
		}
		scans++

		decoder := json.NewDecoder(strings.NewReader(message[i:]))
		var first, second json.RawMessage
		if decoder.Decode(&first) != nil || decoder.Decode(&second) != nil || !isContainer(second) {
			continue
		}
		if _, err := decoder.Token(); err != io.EOF {
			continue
		}
		return strings.TrimSpace(message[:i]), dropEmpty(first), dropEmpty(second)
	}
	return message, "", ""
}

func isContainer(value json.RawMessage) bool {
	return len(value) > 0 && (value[0] == '{' || value[0] == '[')
}

func dropEmpty(value json.RawMessage) string {
	if s := string(value); s != "[]" && s != "{}" {
		return s
	}
	return ""
}

func truncate(s string) (string, bool) {
	if len(s) <= maxFieldBytes {
		return s, false
	}
	cut := maxFieldBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…", true
}
