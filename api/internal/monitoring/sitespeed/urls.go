package sitespeed

import (
	"net"

	"errors"
	"fmt"
	"golang.org/x/net/publicsuffix"
	"net/url"
	"strings"
)

var ErrInvalidURL = errors.New("sitespeed URLs must be non-blank HTTP or HTTPS URLs without credentials")

// NormalizeURLs validates every supplied row. An empty list uses the environment URL.
func NormalizeURLs(values []string) ([]string, error) {
	normalized := make([]string, 0, len(values))
	for i, value := range values {
		value = strings.TrimSpace(value)
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
			return nil, fmt.Errorf("%w (entry %d)", ErrInvalidURL, i+1)
		}
		normalized = append(normalized, value)
	}
	return normalized, nil
}

// ErrURLOutsideShop reports a sitespeed URL that is not on the shop's domain.
var ErrURLOutsideShop = errors.New("sitespeed URLs must be on the same domain as the shop URL")

// SameSite reports whether rawURL is on the same registrable domain as
// shopURL (for example www.shop.de and shop.de). Sitespeed requests carry the
// environment token, so they must stay on the shop's own site.
func SameSite(rawURL, shopURL string) bool {
	target, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	shop, err := url.Parse(shopURL)
	if err != nil {
		return false
	}
	return siteOf(target.Hostname()) != "" && siteOf(target.Hostname()) == siteOf(shop.Hostname())
}

func siteOf(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return ""
	}
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		// IP literals and single-label hosts (localhost, Docker names) only
		// match themselves.
		return host
	}
	site, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host
	}
	return site
}

// RestrictToShop rejects any URL that is not on the shop's domain.
func RestrictToShop(urls []string, shopURL string) error {
	for i, value := range urls {
		if !SameSite(value, shopURL) {
			return fmt.Errorf("%w (entry %d)", ErrURLOutsideShop, i+1)
		}
	}
	return nil
}
