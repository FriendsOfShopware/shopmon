package scrape

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"slices"
	"strings"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
)

// maxSalesChannelDomains bounds what one shop can store.
const maxSalesChannelDomains = 500

type shopwareSalesChannelDomain struct {
	URL string `json:"url"`
}

// storeSalesChannelDomains saves the shop's storefront URLs so sitespeed can be
// pointed at any of them. It is best effort: when the shop cannot be read
// (for example the integration lacks sales_channel_domain:read), the last
// stored list stays and the scrape carries on.
func (h *Service) storeSalesChannelDomains(ctx context.Context, environmentID int32, data []byte, fetchErr error) {
	if fetchErr != nil {
		slog.DebugContext(ctx, "could not read sales channel domains", "environmentId", environmentID, "error", fetchErr)
		return
	}
	domains, err := parseSalesChannelDomains(data)
	if err != nil {
		slog.WarnContext(ctx, "failed to parse sales channel domains", "environmentId", environmentID, "error", err)
		return
	}
	encoded, err := json.Marshal(domains)
	if err != nil {
		return
	}
	if err := h.queries.UpdateEnvironmentSalesChannelDomains(ctx, queries.UpdateEnvironmentSalesChannelDomainsParams{
		ID: environmentID, SalesChannelDomains: encoded,
	}); err != nil {
		slog.ErrorContext(ctx, "failed to store sales channel domains", "environmentId", environmentID, "error", err)
	}
}

// parseSalesChannelDomains keeps the distinct absolute http(s) URLs, sorted.
func parseSalesChannelDomains(data []byte) ([]string, error) {
	var response shopwareSearchResponse[shopwareSalesChannelDomain]
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, err
	}
	domains := []string{}
	for _, entry := range response.Data {
		value := strings.TrimSpace(entry.URL)
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
			continue
		}
		domains = append(domains, value)
	}
	slices.Sort(domains)
	domains = slices.Compact(domains)
	if len(domains) > maxSalesChannelDomains {
		domains = domains[:maxSalesChannelDomains]
	}
	return domains, nil
}
