package checker

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
)

const (
	// SourceHosting groups findings about how the shop's web server or hoster
	// answers requests, as opposed to the Shopware installation itself.
	SourceHosting = "Hosting"

	prefixAIBots  = "aibots."
	aiBotsCheckID = prefixAIBots + "blocked"
	aiBotsLink    = "https://developers.openai.com/api/docs/bots"

	browserUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// aiBot is a crawler or assistant fetcher whose user agent hosters commonly
// block. Hosters match on the product token, so the exact version is not
// important; the strings follow the ones the vendors document.
type aiBot struct {
	Name      string
	UserAgent string
}

var aiBots = []aiBot{
	{"GPTBot", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; GPTBot/1.4; +https://openai.com/gptbot"},
	{"ChatGPT-User", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot"},
	{"OAI-SearchBot", browserUserAgent + "; compatible; OAI-SearchBot/1.4; +https://openai.com/searchbot"},
	{"ClaudeBot", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)"},
	{"Claude-User", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; Claude-User/1.0; +Claude-User@anthropic.com)"},
	{"PerplexityBot", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)"},
}

// checkAIBots warns when the shop answers a normal browser but refuses AI
// crawlers and assistants. Many hosters block them by user agent without the
// shop owner knowing, which keeps the shop out of AI search and shopping
// answers. Blocking can be intended, so this is a warning the owner can ignore.
func checkAIBots(ctx context.Context, input Input, output *Output) {
	if input.URL == "" || input.WebClient == nil {
		return
	}
	if input.SkipAIBots {
		output.MarkUnavailable(SourceHosting, prefixAIBots)
		return
	}
	target, err := url.Parse(strings.TrimRight(input.URL, "/") + "/")
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return
	}

	ctx, span := otel.Tracer("shopmon/checker").Start(ctx, "aibots.check")
	defer span.End()

	baseline, err := fetchStatus(ctx, input.WebClient, target, browserUserAgent)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		output.MarkUnavailable(SourceHosting, prefixAIBots)
		return
	}
	if baseline < 200 || baseline >= 300 {
		// A shop that refuses browsers too (maintenance, password-protected
		// staging) says nothing about bot blocking.
		output.MarkUnavailable(SourceHosting, prefixAIBots)
		return
	}

	var blocked []string
	for _, bot := range aiBots {
		status, err := fetchStatus(ctx, input.WebClient, target, bot.UserAgent)
		if err != nil {
			// A connection error could be anything: keep the last result.
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			output.MarkUnavailable(SourceHosting, prefixAIBots)
			return
		}
		if status >= 500 {
			// Server errors are not a deliberate block; try again next run.
			output.MarkUnavailable(SourceHosting, prefixAIBots)
			return
		}
		if status >= 400 {
			blocked = append(blocked, fmt.Sprintf("%s (HTTP %d)", bot.Name, status))
		}
	}

	if len(blocked) > 0 {
		output.Warning(aiBotsCheckID, "check.aibots.blocked", map[string]any{"bots": strings.Join(blocked, ", ")}, SourceHosting, aiBotsLink)
		return
	}
	output.Success(aiBotsCheckID, "check.aibots.allowed", nil, SourceHosting, "")
}

func fetchStatus(ctx context.Context, client *http.Client, target *url.URL, userAgent string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("request shop as %q: %w", userAgent, err)
	}
	// Only the status matters; don't download the whole storefront page.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}
