package scrape

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSalesChannelDomains(t *testing.T) {
	domains, err := parseSalesChannelDomains([]byte(`{"data":[
		{"url":"https://www.shop.de"},
		{"url":" https://www.shop.at/de "},
		{"url":"https://www.shop.de"},
		{"url":"ftp://files.shop.de"},
		{"url":"https://user:pw@shop.ch"},
		{"url":"/relative"},
		{"url":""}
	]}`))

	require.NoError(t, err)
	assert.Equal(t, []string{"https://www.shop.at/de", "https://www.shop.de"}, domains)

	_, err = parseSalesChannelDomains([]byte(`not json`))
	require.Error(t, err)

	domains, err = parseSalesChannelDomains([]byte(`{"data":[]}`))
	require.NoError(t, err)
	assert.Equal(t, []string{}, domains)
}

func TestStoreSalesChannelDomainsKeepsLastListOnFailure(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := context.Background()
	stored := func() string {
		var value string
		require.NoError(t, pool.QueryRow(ctx, `SELECT sales_channel_domains::text FROM environment WHERE id = $1`, env.ID).Scan(&value))
		return value
	}
	assert.Equal(t, "[]", stored())

	h.storeSalesChannelDomains(ctx, env.ID, []byte(`{"data":[{"url":"https://www.shop.at"}]}`), nil)
	assert.Equal(t, `["https://www.shop.at"]`, stored())

	// A failed or unreadable fetch must not wipe the list.
	h.storeSalesChannelDomains(ctx, env.ID, nil, errors.New("missing privilege"))
	h.storeSalesChannelDomains(ctx, env.ID, []byte(`broken`), nil)
	assert.Equal(t, `["https://www.shop.at"]`, stored())
}
