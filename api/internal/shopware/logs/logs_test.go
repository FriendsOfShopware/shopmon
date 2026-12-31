package logs

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubFetcher struct {
	path string
	body string
	err  error
}

func (f *stubFetcher) GetLimited(_ context.Context, path string, _ int64) ([]byte, error) {
	f.path = path
	return []byte(f.body), f.err
}

func TestFiles(t *testing.T) {
	files, err := Files(t.Context(), &stubFetcher{body: `[{"name":"prod-2026-12-31.log"},{"name":"sub/other.log"},{"name":""}]`})
	require.NoError(t, err)
	assert.Equal(t, []string{"prod-2026-12-31.log", "sub/other.log"}, files)
}

func TestReadPagesWithOneExtraLine(t *testing.T) {
	line := `{"date":"unknown","channel":"unknown","level":"unknown","message":"x"}`
	fetcher := &stubFetcher{body: "[" + strings.Join([]string{line, line, line}, ",") + "]"}

	page, err := Read(t.Context(), fetcher, "a&b=c.log", 40, 2)
	require.NoError(t, err)
	assert.Len(t, page.Entries, 2)
	assert.True(t, page.HasMore)

	parsed, err := url.Parse(fetcher.path)
	require.NoError(t, err)
	assert.Equal(t, "a&b=c.log", parsed.Query().Get("file"))
	assert.Equal(t, "40", parsed.Query().Get("offset"))
	assert.Equal(t, "3", parsed.Query().Get("limit"))

	page, err = Read(t.Context(), fetcher, "a.log", 0, 3)
	require.NoError(t, err)
	assert.Len(t, page.Entries, 3)
	assert.False(t, page.HasMore)
}

func TestReadRejectsNonJSON(t *testing.T) {
	_, err := Read(t.Context(), &stubFetcher{body: "<html>"}, "a.log", 0, 2)
	var syntaxErr *json.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
}

func TestParse(t *testing.T) {
	const date = "2026-12-31T10:00:00.123456+00:00"
	tests := []struct {
		name string
		line wireEntry
		want Entry
	}{
		{
			name: "empty context and extra are dropped",
			line: wireEntry{date, "app", "INFO", " Cache cleared [] []"},
			want: Entry{Date: date, Channel: "app", Level: "INFO", Message: "Cache cleared"},
		},
		{
			name: "context and extra are split off",
			line: wireEntry{date, "app", "ERROR", ` Failed {"code":42,"nested":{"a":[1]}} {"url":"/x"}`},
			want: Entry{Date: date, Channel: "app", Level: "ERROR", Message: "Failed",
				Context: `{"code":42,"nested":{"a":[1]}}`, Extra: `{"url":"/x"}`},
		},
		{
			name: "braces in the message stay in the message",
			line: wireEntry{date, "app", "ERROR", ` Bad value {foo} in [bar] {"code":1} []`},
			want: Entry{Date: date, Channel: "app", Level: "ERROR", Message: "Bad value {foo} in [bar]", Context: `{"code":1}`},
		},
		{
			name: "no trailing JSON",
			line: wireEntry{date, "app", "ERROR", ` Uncaught {"half": `},
			want: Entry{Date: date, Channel: "app", Level: "ERROR", Message: `Uncaught {"half":`},
		},
		{
			name: "greedy upstream match is undone",
			line: wireEntry{date + "] app.INFO: got [2026] x", "inner", "ERROR", " boom [] []"},
			want: Entry{Date: date, Channel: "app", Level: "INFO", Message: "got [2026] x] inner.ERROR: boom"},
		},
		{
			name: "line outside the Monolog format",
			line: wireEntry{unknown, unknown, unknown, "#0 /var/www/index.php(12) []  []"},
			want: Entry{Message: "#0 /var/www/index.php(12) []  []"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, parse(tt.line))
		})
	}
}

func TestParseTruncatesLongMessages(t *testing.T) {
	entry := parse(wireEntry{unknown, unknown, unknown, strings.Repeat("ä", maxFieldBytes)})
	assert.True(t, entry.Truncated)
	assert.LessOrEqual(t, len(entry.Message), maxFieldBytes+len("…"))
	assert.True(t, strings.HasSuffix(entry.Message, "ä…"))
}
