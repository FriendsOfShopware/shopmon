package uptime

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/httputil"
)

// Canaries tell a broken shop from a broken Shopmon network. When a shop check
// fails, a few well-known outside sites are requested; if most of them do not
// answer either, the failure says nothing about the shop and is not counted.
type Canaries interface {
	Healthy(ctx context.Context) bool
}

// HTTPCanaries checks fixed outside URLs. Any HTTP response counts as healthy:
// the question is whether Shopmon can reach the internet, not whether those
// sites are well. Results are cached so a wave of failing shops causes one
// round of canary requests, not one per shop.
type HTTPCanaries struct {
	urls     []string
	client   *http.Client
	cacheTTL time.Duration
	now      func() time.Time

	mu        sync.Mutex
	checkedAt time.Time
	healthy   bool
}

func NewHTTPCanaries(urls []string, client *http.Client, cacheTTL time.Duration) *HTTPCanaries {
	return &HTTPCanaries{urls: urls, client: client, cacheTTL: cacheTTL, now: time.Now}
}

func (c *HTTPCanaries) Healthy(ctx context.Context) bool {
	if len(c.urls) == 0 {
		return true
	}
	// Holding the lock while checking makes concurrent callers wait for one
	// fresh answer instead of all sending their own requests.
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.checkedAt.IsZero() && c.now().Sub(c.checkedAt) < c.cacheTTL {
		return c.healthy
	}

	var wg sync.WaitGroup
	answered := make([]bool, len(c.urls))
	for i, url := range c.urls {
		wg.Go(func() {
			answered[i] = c.reachable(ctx, url)
		})
	}
	wg.Wait()

	ok := 0
	for _, a := range answered {
		if a {
			ok++
		}
	}
	c.healthy = ok*2 > len(c.urls)
	c.checkedAt = c.now()
	return c.healthy
}

func (c *HTTPCanaries) reachable(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", httputil.UserAgentString())
	resp, err := c.client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyRead))
	_ = resp.Body.Close()
	return true
}

// CanaryURLs cleans the configured canary list. "off" disables the canaries,
// since an empty environment variable falls back to the default list.
func CanaryURLs(values []string) []string {
	urls := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if strings.EqualFold(v, "off") {
			return nil
		}
		if v != "" {
			urls = append(urls, v)
		}
	}
	return urls
}
