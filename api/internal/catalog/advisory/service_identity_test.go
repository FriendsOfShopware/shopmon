package advisory_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	catalogadvisory "github.com/friendsofshopware/shopmon/api/internal/catalog/advisory"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

// A PKSA first stored under its GHSA (no CVE yet) must move onto the CVE when
// Packagist assigns one. Inserting a second package row under the new
// advisory id violates idx_composer_advisory_package_packagist_id, rolls the
// sync transaction back, and then fails the same way on every retry.
func TestSyncRekeysWhenPackagistIDGainsCanonicalCVE(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	shopID := env.SeedShop(t, "org-1", "Shop One")
	envID := int32(env.SeedEnvironment(t, "org-1", shopID, "prod", "https://example.com"))
	_, err := env.Pool.Exec(ctx, `
		INSERT INTO environment_sbom_component (environment_id, package_name, version)
		VALUES ($1, 'shopware/core', '6.7.8.0')
	`, envID)
	require.NoError(t, err)

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-iden-1", "packageName": "shopware/core",
			"title": "Identity change issue", "affectedVersions": ">=6.7.0.0,<6.7.10.1",
			"severity": "high", "reportedAt": "2026-10-01 12:00:00",
			"sources": []map[string]string{{"name": "GitHub", "remoteId": "GHSA-iden-0001"}},
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	_, err = env.Queries.GetComposerAdvisory(ctx, "GHSA-iden-0001")
	require.NoError(t, err, "first sync stores a GHSA-only advisory under the GHSA id")

	// Enrichment and shop state recorded against that id must survive the rekey.
	_, err = env.Pool.Exec(ctx, `
		UPDATE composer_advisory
		SET summary = 'preserved summary',
		    notes_public = 'preserved note',
		    severity_override = 'critical',
		    enriched_at = NOW(),
		    enriched_by = 'user-1'
		WHERE advisory_id = 'GHSA-iden-0001'
	`)
	require.NoError(t, err)
	require.NoError(t, env.Queries.MarkEnvironmentAdvisoriesNotified(ctx, queries.MarkEnvironmentAdvisoriesNotifiedParams{
		EnvironmentID: envID,
		Column2:       []string{"GHSA-iden-0001"},
	}))
	_, err = env.Queries.CreateAdvisorySuppression(ctx, queries.CreateAdvisorySuppressionParams{
		OrganizationID: "org-1",
		ShopID:         int32(shopID),
		AdvisoryID:     "GHSA-iden-0001",
		Reason:         "mitigated at the edge",
		CreatedBy:      new("user-1"),
	})
	require.NoError(t, err)

	feed = []map[string]any{
		{
			"advisoryId": "PKSA-iden-1", "packageName": "shopware/core",
			"title": "Identity change issue", "cve": "CVE-2026-9001",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-iden-0001"}},
		},
		{
			"advisoryId": "PKSA-iden-2", "packageName": "shopware/storefront",
			"title": "Newly published issue", "cve": "CVE-2026-9002",
			"affectedVersions": ">=6.7.0.0,<6.7.9.0", "severity": "medium",
			"reportedAt": "2026-11-24 08:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-iden-0002"}},
		},
	}
	require.NoError(t, svc.Sync(ctx))

	_, err = env.Queries.GetComposerAdvisory(ctx, "GHSA-iden-0001")
	assert.ErrorIs(t, err, pgx.ErrNoRows, "the GHSA-keyed row is retired once the CVE exists")

	row, err := env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9001")
	require.NoError(t, err)
	require.NotNil(t, row.Summary)
	assert.Equal(t, "preserved summary", *row.Summary)
	require.NotNil(t, row.NotesPublic)
	assert.Equal(t, "preserved note", *row.NotesPublic)
	require.NotNil(t, row.SeverityOverride)
	assert.Equal(t, "critical", *row.SeverityOverride)
	require.NotNil(t, row.Cve)
	assert.Equal(t, "CVE-2026-9001", *row.Cve)

	pkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9001")
	require.NoError(t, err)
	require.Len(t, pkgs, 1)
	assert.Equal(t, "shopware/core", pkgs[0].PackageName)
	require.NotNil(t, pkgs[0].PackagistAdvisoryID)
	assert.Equal(t, "PKSA-iden-1", *pkgs[0].PackagistAdvisoryID)

	var packagistRows int
	err = env.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM composer_advisory_package WHERE packagist_advisory_id = 'PKSA-iden-1'
	`).Scan(&packagistRows)
	require.NoError(t, err)
	assert.Equal(t, 1, packagistRows)

	_, err = env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9002")
	require.NoError(t, err, "a later advisory in the same feed is committed with the rekey")

	notified, err := env.Queries.ListNotifiedAdvisoryIDsForEnvironment(ctx, envID)
	require.NoError(t, err)
	assert.Equal(t, []string{"CVE-2026-9001"}, notified)

	var suppressed string
	err = env.Pool.QueryRow(ctx, `SELECT advisory_id FROM advisory_suppression`).Scan(&suppressed)
	require.NoError(t, err)
	assert.Equal(t, "CVE-2026-9001", suppressed)

	state, err := env.Queries.GetComposerAdvisorySyncState(ctx)
	require.NoError(t, err)
	assert.Nil(t, state.LastError)
	assert.True(t, state.LastFullSyncAt.Valid)

	// Same payload again, then a feed that drops the CVE. Neither may fork a
	// second row or fail the unique index.
	require.NoError(t, svc.Sync(ctx))
	feed[0]["cve"] = ""
	require.NoError(t, svc.Sync(ctx))

	_, err = env.Queries.GetComposerAdvisory(ctx, "GHSA-iden-0001")
	assert.ErrorIs(t, err, pgx.ErrNoRows)
	_, err = env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9001")
	require.NoError(t, err)
	err = env.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM composer_advisory_package WHERE packagist_advisory_id = 'PKSA-iden-1'
	`).Scan(&packagistRows)
	require.NoError(t, err)
	assert.Equal(t, 1, packagistRows)
}

// An upstream CVE row that already holds the PKSA must be absorbed into a
// Shopmon advisory linked to that CVE. Leaving the package on the CVE row
// makes the next sync insert the same PKSA under the Shopmon id and hit the
// unique index.
func TestSyncAbsorbsUpstreamRowIntoLinkedShopmonAdvisory(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	shopID := env.SeedShop(t, "org-1", "Shop One")
	envID := int32(env.SeedEnvironment(t, "org-1", shopID, "prod", "https://example.com"))

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-link-1", "packageName": "shopware/core",
			"title": "Official title", "cve": "CVE-2026-9020",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-link-0001"}},
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	_, err := env.Queries.InsertManualAdvisory(ctx, queries.InsertManualAdvisoryParams{
		AdvisoryID:         "SHOPMON-2026-0090",
		Title:              "Shopmon early warning",
		Cve:                new("CVE-2026-9020"),
		Severity:           new("high"),
		Sources:            []byte(`[]`),
		Cwes:               []byte("[]"),
		ExternalReferences: []byte("[]"),
		IsVisible:          true,
		AffectedComponents: []string{},
		Tags:               []string{},
		Origin:             "shopmon",
		CreatedBy:          new("user-1"),
	})
	require.NoError(t, err)
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID:       "SHOPMON-2026-0090",
		PackageName:      "shopware/core",
		AffectedVersions: ">=6.7.0.0,<6.7.10.1",
	}))
	require.NoError(t, env.Queries.MarkEnvironmentAdvisoriesNotified(ctx, queries.MarkEnvironmentAdvisoriesNotifiedParams{
		EnvironmentID: envID,
		Column2:       []string{"CVE-2026-9020"},
	}))

	require.NoError(t, svc.Sync(ctx))
	require.NoError(t, svc.Sync(ctx))

	_, err = env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9020")
	assert.ErrorIs(t, err, pgx.ErrNoRows)

	row, err := env.Queries.GetComposerAdvisory(ctx, "SHOPMON-2026-0090")
	require.NoError(t, err)
	assert.Equal(t, "shopmon", row.Origin)
	assert.Equal(t, "Official title", row.Title)

	pkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "SHOPMON-2026-0090")
	require.NoError(t, err)
	require.Len(t, pkgs, 1)
	require.NotNil(t, pkgs[0].PackagistAdvisoryID)
	assert.Equal(t, "PKSA-link-1", *pkgs[0].PackagistAdvisoryID)

	notified, err := env.Queries.ListNotifiedAdvisoryIDsForEnvironment(ctx, envID)
	require.NoError(t, err)
	assert.Equal(t, []string{"SHOPMON-2026-0090"}, notified)
}

// A manual advisory and an upstream advisory can cover the same packages.
// Placeholders must not collide with the upstream rows: a package this fetch
// does not mention has to keep the PKSA and range already stored for it.
func TestSyncKeepsUpstreamPackagesOutsideTheFetch(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	_, err := env.Queries.InsertManualAdvisory(ctx, queries.InsertManualAdvisoryParams{
		AdvisoryID:         "GHSA-keep-0001",
		Title:              "Imported early",
		GhsaID:             new("GHSA-keep-0001"),
		Severity:           new("high"),
		Sources:            []byte(`[]`),
		Cwes:               []byte("[]"),
		ExternalReferences: []byte("[]"),
		IsVisible:          true,
		AffectedComponents: []string{},
		Tags:               []string{},
		Origin:             "github",
		CreatedBy:          new("user-1"),
	})
	require.NoError(t, err)
	for _, pkg := range []string{"shopware/core", "shopware/storefront"} {
		require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
			AdvisoryID:       "GHSA-keep-0001",
			PackageName:      pkg,
			AffectedVersions: ">=6.7.0.0,<6.7.10.1",
		}))
	}

	require.NoError(t, env.Queries.UpsertComposerAdvisory(ctx, queries.UpsertComposerAdvisoryParams{
		AdvisoryID: "CVE-2026-9030",
		Title:      "Upstream title",
		Cve:        new("CVE-2026-9030"),
		GhsaID:     new("GHSA-keep-0001"),
		Sources:    []byte(`[]`),
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID:          "CVE-2026-9030",
		PackageName:         "shopware/core",
		PackagistAdvisoryID: new("PKSA-keep-a"),
		AffectedVersions:    ">=6.7.0.0,<6.7.10.1",
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID:          "CVE-2026-9030",
		PackageName:         "shopware/storefront",
		PackagistAdvisoryID: new("PKSA-keep-b"),
		AffectedVersions:    ">=6.7.0.0,<6.7.9.0",
	}))

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-keep-a", "packageName": "shopware/core",
			"title": "Upstream title", "cve": "CVE-2026-9030",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-keep-0001"}},
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	_, err = env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9030")
	assert.ErrorIs(t, err, pgx.ErrNoRows)

	pkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "GHSA-keep-0001")
	require.NoError(t, err)
	got := map[string]string{}
	for _, pkg := range pkgs {
		require.NotNil(t, pkg.PackagistAdvisoryID)
		got[pkg.PackageName] = *pkg.PackagistAdvisoryID
	}
	assert.Equal(t, map[string]string{
		"shopware/core":       "PKSA-keep-a",
		"shopware/storefront": "PKSA-keep-b",
	}, got)
}

// GitHub details copied onto a newly assigned CVE are a fallback. The CVE must
// stay in the NVD queue; copying details_synced_at would exclude it forever.
func TestSyncLeavesRekeyedCVEPendingNVD(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	_, err := env.Pool.Exec(ctx, `
		INSERT INTO composer_advisory (
			advisory_id, title, ghsa_id, summary, details_source,
			details_synced_at, github_synced_at, origin
		) VALUES (
			'GHSA-nvd-0001', 'GitHub first', 'GHSA-nvd-0001', 'github summary', 'github',
			NOW(), NOW(), 'upstream'
		)
	`)
	require.NoError(t, err)
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID:          "GHSA-nvd-0001",
		PackageName:         "shopware/core",
		PackagistAdvisoryID: new("PKSA-nvd-1"),
		AffectedVersions:    ">=6.7.0.0,<6.7.10.1",
	}))

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-nvd-1", "packageName": "shopware/core",
			"title": "GitHub first", "cve": "CVE-2026-9100",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-nvd-0001"}},
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	row, err := env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9100")
	require.NoError(t, err)
	require.NotNil(t, row.Summary)
	assert.Equal(t, "github summary", *row.Summary)
	require.NotNil(t, row.DetailsSource)
	assert.Equal(t, "github", *row.DetailsSource)
	assert.True(t, row.DetailsSyncedAt.Valid, "copied GitHub details stay in place until NVD replaces them")
	assert.True(t, row.GithubSyncedAt.Valid)

	pending, err := env.Queries.ListComposerAdvisoryCvePendingDetails(ctx, 10)
	require.NoError(t, err)
	var ids []string
	for _, id := range pending {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	assert.Contains(t, ids, "CVE-2026-9100")
}

// Packagist can rename the package on an existing PKSA. The primary key is
// (advisory_id, package_name), so the upsert does not see the old row and the
// packagist id unique index rejects the new one.
func TestSyncRelocatesPackageWhenPackagistIDChangesName(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-rename-1", "packageName": "shopware/core",
			"title": "Renamed package issue", "cve": "CVE-2026-9010",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "medium",
			"reportedAt": "2026-09-01 00:00:00",
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	feed = []map[string]any{
		{
			"advisoryId": "PKSA-rename-1", "packageName": "shopware/shopware",
			"title": "Renamed package issue", "cve": "CVE-2026-9010",
			"affectedVersions": ">=6.7.0.0,<6.7.11.0", "severity": "medium",
			"reportedAt": "2026-09-01 00:00:00",
		},
		{
			"advisoryId": "PKSA-rename-2", "packageName": "shopware/storefront",
			"title": "Unrelated issue", "cve": "CVE-2026-9011",
			"affectedVersions": ">=6.7.0.0,<6.7.8.0", "severity": "low",
			"reportedAt": "2026-11-20 00:00:00",
		},
	}
	require.NoError(t, svc.Sync(ctx))
	require.NoError(t, svc.Sync(ctx))

	pkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9010")
	require.NoError(t, err)
	require.Len(t, pkgs, 1)
	assert.Equal(t, "shopware/shopware", pkgs[0].PackageName)
	assert.Equal(t, ">=6.7.0.0,<6.7.11.0", pkgs[0].AffectedVersions)
	require.NotNil(t, pkgs[0].PackagistAdvisoryID)
	assert.Equal(t, "PKSA-rename-1", *pkgs[0].PackagistAdvisoryID)

	_, err = env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9011")
	require.NoError(t, err)

	var n int
	err = env.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM composer_advisory_package WHERE packagist_advisory_id = 'PKSA-rename-1'
	`).Scan(&n)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

// A GHSA stored on the old row must survive a CVE rekey even when the feed no
// longer repeats it, and a later package that only knows the GHSA must join
// the CVE row instead of recreating the retired key.
func TestSyncKeepsGHSAAndJoinsSiblingPackage(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	_, err := env.Pool.Exec(ctx, `
		INSERT INTO composer_advisory (advisory_id, title, ghsa_id, origin)
		VALUES ('GHSA-sib-0001', 'Sibling issue', 'GHSA-sib-0001', 'upstream')
	`)
	require.NoError(t, err)
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID:          "GHSA-sib-0001",
		PackageName:         "shopware/core",
		PackagistAdvisoryID: new("PKSA-sib-a"),
		AffectedVersions:    ">=6.7.0.0,<6.7.10.1",
	}))

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-sib-a", "packageName": "shopware/core",
			"title": "Sibling issue", "cve": "CVE-2026-9500",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	row, err := env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9500")
	require.NoError(t, err)
	require.NotNil(t, row.GhsaID)
	assert.Equal(t, "GHSA-sib-0001", *row.GhsaID)

	feed = []map[string]any{
		{
			"advisoryId": "PKSA-sib-b", "packageName": "shopware/storefront",
			"title": "Sibling issue", "affectedVersions": ">=6.7.0.0,<6.7.9.0",
			"severity": "high", "reportedAt": "2026-10-01 12:00:00",
			"sources": []map[string]string{{"name": "GitHub", "remoteId": "GHSA-sib-0001"}},
		},
	}
	require.NoError(t, svc.Sync(ctx))

	_, err = env.Queries.GetComposerAdvisory(ctx, "GHSA-sib-0001")
	assert.ErrorIs(t, err, pgx.ErrNoRows)
	pkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9500")
	require.NoError(t, err)
	got := map[string]string{}
	for _, pkg := range pkgs {
		require.NotNil(t, pkg.PackagistAdvisoryID)
		got[pkg.PackageName] = *pkg.PackagistAdvisoryID
	}
	assert.Equal(t, map[string]string{
		"shopware/core":       "PKSA-sib-a",
		"shopware/storefront": "PKSA-sib-b",
	}, got)
}

// A PKSA whose CVE is corrected must not overwrite the old CVE row. The other
// packages of that CVE stay where they are.
func TestSyncDoesNotMergeConflictingCVEs(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	require.NoError(t, env.Queries.UpsertComposerAdvisory(ctx, queries.UpsertComposerAdvisoryParams{
		AdvisoryID: "CVE-2026-9601",
		Title:      "First CVE",
		Cve:        new("CVE-2026-9601"),
		Sources:    []byte(`[]`),
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "CVE-2026-9601", PackageName: "shopware/core",
		PackagistAdvisoryID: new("PKSA-conf-a"), AffectedVersions: ">=6.7.0.0,<6.7.10.1",
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "CVE-2026-9601", PackageName: "shopware/storefront",
		PackagistAdvisoryID: new("PKSA-conf-b"), AffectedVersions: ">=6.7.0.0,<6.7.9.0",
	}))

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-conf-a", "packageName": "shopware/core",
			"title": "Corrected CVE", "cve": "CVE-2026-9602",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	old, err := env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9601")
	require.NoError(t, err)
	require.NotNil(t, old.Cve)
	assert.Equal(t, "CVE-2026-9601", *old.Cve)
	oldPkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9601")
	require.NoError(t, err)
	require.Len(t, oldPkgs, 1)
	assert.Equal(t, "shopware/storefront", oldPkgs[0].PackageName)

	newPkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9602")
	require.NoError(t, err)
	require.Len(t, newPkgs, 1)
	assert.Equal(t, "shopware/core", newPkgs[0].PackageName)
	require.NotNil(t, newPkgs[0].PackagistAdvisoryID)
	assert.Equal(t, "PKSA-conf-a", *newPkgs[0].PackagistAdvisoryID)
}

// Relabeling a PKSA onto a CVE that already exists under a different GHSA must
// not attach the package to that advisory. A shop that acknowledged the
// destination CVE would otherwise stop hearing about this package.
func TestSyncKeepsPackageWhenRelabeledCVEDiffers(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	shopID := env.SeedShop(t, "org-1", "Shop One")

	require.NoError(t, env.Queries.UpsertComposerAdvisory(ctx, queries.UpsertComposerAdvisoryParams{
		AdvisoryID: "CVE-2026-9610", Title: "Original", Cve: new("CVE-2026-9610"),
		GhsaID: new("GHSA-orig-0001"), Sources: []byte(`[]`),
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "CVE-2026-9610", PackageName: "shopware/core",
		PackagistAdvisoryID: new("PKSA-relabel"), AffectedVersions: ">=6.7.0.0,<6.7.10.1",
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisory(ctx, queries.UpsertComposerAdvisoryParams{
		AdvisoryID: "CVE-2026-9611", Title: "Already acknowledged", Cve: new("CVE-2026-9611"),
		GhsaID: new("GHSA-other-0001"), Sources: []byte(`[]`),
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "CVE-2026-9611", PackageName: "shopware/storefront",
		PackagistAdvisoryID: new("PKSA-other"), AffectedVersions: "<1.0.0",
	}))
	_, err := env.Queries.CreateAdvisorySuppression(ctx, queries.CreateAdvisorySuppressionParams{
		OrganizationID: "org-1", ShopID: int32(shopID), AdvisoryID: "CVE-2026-9611",
		Reason: "accepted the other advisory", CreatedBy: new("user-1"),
	})
	require.NoError(t, err)

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-relabel", "packageName": "shopware/core",
			"title": "Relabeled", "cve": "CVE-2026-9611",
			"affectedVersions": ">=6.7.0.0,<6.7.11.0", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-orig-0001"}},
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	kept, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9610")
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, "shopware/core", kept[0].PackageName)
	assert.Equal(t, ">=6.7.0.0,<6.7.11.0", kept[0].AffectedVersions)

	other, err := env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9611")
	require.NoError(t, err)
	assert.Equal(t, "Already acknowledged", other.Title)
	otherPkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9611")
	require.NoError(t, err)
	require.Len(t, otherPkgs, 1)
	assert.Equal(t, "shopware/storefront", otherPkgs[0].PackageName)
}

// A hidden Shopmon advisory has no enriched_at. Absorbing a visible upstream
// row must not publish it. A permanent acknowledgement on the upstream row
// must also outlive a shorter one already stored on the Shopmon row.
func TestSyncKeepsHiddenAdvisoryAndLongerSuppression(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	shopID := env.SeedShop(t, "org-1", "Shop One")

	_, err := env.Queries.InsertManualAdvisory(ctx, queries.InsertManualAdvisoryParams{
		AdvisoryID:         "SHOPMON-2026-0091",
		Title:              "Hidden early warning",
		Cve:                new("CVE-2026-9700"),
		Severity:           new("high"),
		Sources:            []byte(`[]`),
		Cwes:               []byte("[]"),
		ExternalReferences: []byte("[]"),
		IsVisible:          false,
		AffectedComponents: []string{},
		Tags:               []string{},
		Origin:             "shopmon",
		CreatedBy:          new("user-1"),
	})
	require.NoError(t, err)
	require.NoError(t, env.Queries.UpsertComposerAdvisory(ctx, queries.UpsertComposerAdvisoryParams{
		AdvisoryID: "CVE-2026-9700",
		Title:      "Upstream title",
		Cve:        new("CVE-2026-9700"),
		Sources:    []byte(`[]`),
	}))
	_, err = env.Pool.Exec(ctx, `
		UPDATE composer_advisory
		SET enriched_at = NOW(), summary = 'upstream summary', is_visible = true
		WHERE advisory_id = 'CVE-2026-9700'
	`)
	require.NoError(t, err)
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "CVE-2026-9700", PackageName: "shopware/core",
		PackagistAdvisoryID: new("PKSA-hide-1"), AffectedVersions: ">=6.7.0.0,<6.7.10.1",
	}))
	_, err = env.Pool.Exec(ctx, `
		INSERT INTO advisory_suppression (organization_id, shop_id, advisory_id, reason, expires_at, created_by)
		VALUES
			('org-1', $1, 'SHOPMON-2026-0091', 'short', NOW() + INTERVAL '1 day', 'user-1'),
			('org-1', $1, 'CVE-2026-9700', 'permanent', NULL, 'user-1')
	`, shopID)
	require.NoError(t, err)

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-hide-1", "packageName": "shopware/core",
			"title": "Upstream title", "cve": "CVE-2026-9700",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	row, err := env.Queries.GetComposerAdvisory(ctx, "SHOPMON-2026-0091")
	require.NoError(t, err)
	assert.False(t, row.IsVisible)

	var expiresNull bool
	err = env.Pool.QueryRow(ctx, `
		SELECT expires_at IS NULL
		FROM advisory_suppression
		WHERE advisory_id = 'SHOPMON-2026-0091' AND revoked_at IS NULL
	`).Scan(&expiresNull)
	require.NoError(t, err)
	assert.True(t, expiresNull, "the permanent acknowledgement replaces the shorter one")
}

// A PKSA already on a Shopmon row must stay there when the feed also matches
// a different GitHub import. The manual lookup orders by advisory id, so the
// GHSA row would otherwise win.
func TestSyncKeepsExistingManualHolder(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	_, err := env.Queries.InsertManualAdvisory(ctx, queries.InsertManualAdvisoryParams{
		AdvisoryID:         "SHOPMON-2026-0092",
		Title:              "Shopmon holder",
		Cve:                new("CVE-2026-9800"),
		Severity:           new("high"),
		Sources:            []byte(`[]`),
		Cwes:               []byte("[]"),
		ExternalReferences: []byte("[]"),
		IsVisible:          true,
		AffectedComponents: []string{},
		Tags:               []string{},
		Origin:             "shopmon",
		CreatedBy:          new("user-1"),
	})
	require.NoError(t, err)
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "SHOPMON-2026-0092", PackageName: "shopware/core",
		PackagistAdvisoryID: new("PKSA-hold-1"), AffectedVersions: ">=6.7.0.0,<6.7.10.1",
	}))
	_, err = env.Queries.InsertManualAdvisory(ctx, queries.InsertManualAdvisoryParams{
		AdvisoryID:         "GHSA-hold-0001",
		Title:              "GitHub import",
		GhsaID:             new("GHSA-hold-0001"),
		Severity:           new("high"),
		Sources:            []byte(`[]`),
		Cwes:               []byte("[]"),
		ExternalReferences: []byte("[]"),
		IsVisible:          true,
		AffectedComponents: []string{},
		Tags:               []string{},
		Origin:             "github",
		CreatedBy:          new("user-1"),
	})
	require.NoError(t, err)

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-hold-1", "packageName": "shopware/core",
			"title": "Upstream title", "cve": "CVE-2026-9800",
			"affectedVersions": ">=6.7.0.0,<6.7.10.1", "severity": "high",
			"reportedAt": "2026-10-01 12:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-hold-0001"}},
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	pkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "SHOPMON-2026-0092")
	require.NoError(t, err)
	require.Len(t, pkgs, 1)
	require.NotNil(t, pkgs[0].PackagistAdvisoryID)
	assert.Equal(t, "PKSA-hold-1", *pkgs[0].PackagistAdvisoryID)
	githubPkgs, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "GHSA-hold-0001")
	require.NoError(t, err)
	assert.Empty(t, githubPkgs)
}

// upsertAll writes every advisory in one transaction. A failure on a later
// row must not leave the earlier rows of that run committed, including a
// rekey of a row that was already stored.
func TestSyncRollsBackWhenPackageUpsertFails(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	_, err := env.Pool.Exec(ctx, `
		INSERT INTO composer_advisory (advisory_id, title)
		VALUES ('PKSA-keep-old', 'already stored');
		INSERT INTO composer_advisory_package (advisory_id, package_name, packagist_advisory_id, affected_versions)
		VALUES ('PKSA-keep-old', 'shopware/core', 'PKSA-keep-old', '>=1.0.0,<2.0.0')
	`)
	require.NoError(t, err)
	_, err = env.Pool.Exec(ctx, `
		CREATE OR REPLACE FUNCTION composer_advisory_sync_fail_fixture() RETURNS trigger
		LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.packagist_advisory_id = 'PKSA-boom' THEN
				RAISE EXCEPTION 'forced advisory sync failure';
			END IF;
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER composer_advisory_sync_fail_fixture
		BEFORE INSERT ON composer_advisory_package
		FOR EACH ROW EXECUTE FUNCTION composer_advisory_sync_fail_fixture()
	`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = env.Pool.Exec(context.Background(), `
			DROP TRIGGER IF EXISTS composer_advisory_sync_fail_fixture ON composer_advisory_package;
			DROP FUNCTION IF EXISTS composer_advisory_sync_fail_fixture()
		`)
	})

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-keep-old", "packageName": "shopware/core",
			"title": "already stored", "cve": "CVE-2026-7777",
			"affectedVersions": ">=1.0.0,<2.0.0", "severity": "low",
			"reportedAt": "2026-10-02 00:00:00",
		},
		{
			"advisoryId": "PKSA-boom", "packageName": "shopware/core",
			"title": "boom", "affectedVersions": ">=1.0.0,<2.0.0",
			"severity": "low", "reportedAt": "2026-10-03 00:00:00",
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	err = svc.Sync(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "forced advisory sync failure")

	_, err = env.Queries.GetComposerAdvisory(ctx, "PKSA-keep-old")
	require.NoError(t, err)
	kept, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "PKSA-keep-old")
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, "shopware/core", kept[0].PackageName)
	_, err = env.Queries.GetComposerAdvisory(ctx, "CVE-2026-7777")
	assert.ErrorIs(t, err, pgx.ErrNoRows, "a rekey started in the failed run is not committed")
	_, err = env.Queries.GetComposerAdvisory(ctx, "PKSA-boom")
	assert.ErrorIs(t, err, pgx.ErrNoRows)

	state, err := env.Queries.GetComposerAdvisorySyncState(ctx)
	require.NoError(t, err)
	require.NotNil(t, state.LastError)
	assert.Contains(t, *state.LastError, "forced advisory sync failure")
}

// NVD can publish a CVE before it has a CVSS score. Replacing a GitHub score
// with NULL would also mark the row NVD-sourced and drop it from the queue.
func TestNVDKeepsGitHubCVSSWhenScoreMissing(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	_, err := env.Pool.Exec(ctx, `
		INSERT INTO composer_advisory (
			advisory_id, title, cve, summary, cvss_score, cvss_vector,
			details_source, details_synced_at, origin
		) VALUES (
			'CVE-2026-9910', 'GitHub scored', 'CVE-2026-9910', 'github summary',
			7.5, 'CVSS:3.1/AV:N', 'github', NOW(), 'upstream'
		)
	`)
	require.NoError(t, err)

	require.NoError(t, env.Queries.UpdateComposerAdvisoryDetailsByCve(ctx, queries.UpdateComposerAdvisoryDetailsByCveParams{
		Cve:                new("CVE-2026-9910"),
		Summary:            new("nvd summary without a score"),
		Description:        new("nvd description"),
		Cwes:               []byte("[]"),
		ExternalReferences: []byte("[]"),
		DetailsSource:      new("nvd"),
	}))

	row, err := env.Queries.GetComposerAdvisory(ctx, "CVE-2026-9910")
	require.NoError(t, err)
	require.NotNil(t, row.CvssScore)
	assert.Equal(t, 7.5, *row.CvssScore)
	require.NotNil(t, row.CvssVector)
	assert.Equal(t, "CVSS:3.1/AV:N", *row.CvssVector)
	require.NotNil(t, row.DetailsSource)
	assert.Equal(t, "github", *row.DetailsSource)
	require.NotNil(t, row.Summary)
	assert.Equal(t, "nvd summary without a score", *row.Summary)

	pending, err := env.Queries.ListComposerAdvisoryCvePendingDetails(ctx, 10)
	require.NoError(t, err)
	var ids []string
	for _, id := range pending {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	assert.Contains(t, ids, "CVE-2026-9910")
}

// A package advisory that later claims an existing CVE must not carry a shop's
// acknowledgement of that package onto the real vulnerability.
func TestSyncDoesNotMoveSuppressionOntoUnrelatedCVE(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()

	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	shopID := env.SeedShop(t, "org-1", "Shop One")

	require.NoError(t, env.Queries.UpsertComposerAdvisory(ctx, queries.UpsertComposerAdvisoryParams{
		AdvisoryID: "CVE-2026-9920",
		Title:      "Real Shopware issue",
		Cve:        new("CVE-2026-9920"),
		GhsaID:     new("GHSA-real-0001"),
		Sources:    []byte(`[]`),
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "CVE-2026-9920", PackageName: "shopware/core",
		PackagistAdvisoryID: new("PKSA-real"), AffectedVersions: ">=6.7.0.0,<6.7.10.1",
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisory(ctx, queries.UpsertComposerAdvisoryParams{
		AdvisoryID: "GHSA-evil-0001",
		Title:      "Unrelated package issue",
		GhsaID:     new("GHSA-evil-0001"),
		Sources:    []byte(`[]`),
	}))
	require.NoError(t, env.Queries.UpsertComposerAdvisoryPackage(ctx, queries.UpsertComposerAdvisoryPackageParams{
		AdvisoryID: "GHSA-evil-0001", PackageName: "shopware/storefront",
		PackagistAdvisoryID: new("PKSA-evil"), AffectedVersions: "<1.0.0",
	}))
	_, err := env.Queries.CreateAdvisorySuppression(ctx, queries.CreateAdvisorySuppressionParams{
		OrganizationID: "org-1",
		ShopID:         int32(shopID),
		AdvisoryID:     "GHSA-evil-0001",
		Reason:         "accepted the unrelated package",
		CreatedBy:      new("user-1"),
	})
	require.NoError(t, err)

	feed := []map[string]any{
		{
			"advisoryId": "PKSA-evil", "packageName": "shopware/storefront",
			"title": "Unrelated package issue", "cve": "CVE-2026-9920",
			"affectedVersions": "<1.0.0", "severity": "low",
			"reportedAt": "2026-11-01 00:00:00",
			"sources":    []map[string]string{{"name": "GitHub", "remoteId": "GHSA-evil-0001"}},
		},
	}
	server := advisoryFeedServer(t, &feed)
	svc := catalogadvisory.NewServiceWithClient(env.Pool, env.Queries, server.URL, server.Client())
	require.NoError(t, svc.Sync(ctx))

	var n int
	err = env.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM advisory_suppression WHERE advisory_id = 'CVE-2026-9920'
	`).Scan(&n)
	require.NoError(t, err)
	assert.Equal(t, 0, n, "the unrelated acknowledgement must not hide the real CVE")

	_, err = env.Queries.GetComposerAdvisory(ctx, "GHSA-evil-0001")
	require.NoError(t, err, "an unproven link must not delete the advisory the shop acknowledged")
	err = env.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM advisory_suppression WHERE advisory_id = 'GHSA-evil-0001' AND revoked_at IS NULL
	`).Scan(&n)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	core, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "CVE-2026-9920")
	require.NoError(t, err)
	var names []string
	for _, pkg := range core {
		names = append(names, pkg.PackageName)
	}
	assert.Contains(t, names, "shopware/core")
	assert.NotContains(t, names, "shopware/storefront")

	kept, err := env.Queries.ListComposerAdvisoryPackagesForAdvisory(ctx, "GHSA-evil-0001")
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, "shopware/storefront", kept[0].PackageName)
	require.NotNil(t, kept[0].PackagistAdvisoryID)
	assert.Equal(t, "PKSA-evil", *kept[0].PackagistAdvisoryID)
}

// advisoryFeedServer serves the Packagist endpoints the sync calls.
// feed is read on each request so a test can advance the payload between runs.
func advisoryFeedServer(t *testing.T, feed *[]map[string]any) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/packages.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata-url":        "/p2/%package%.json",
			"security-advisories": map[string]any{"api-url": "/api/security-advisories/"},
		})
	})
	mux.HandleFunc("/packages/list.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"packageNames": []string{"shopware/core", "shopware/storefront", "shopware/shopware"},
		})
	})
	mux.HandleFunc("/api/security-advisories/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			require.NoError(t, r.ParseForm())
		}
		grouped := map[string][]map[string]any{}
		for _, adv := range *feed {
			pkg, _ := adv["packageName"].(string)
			grouped[pkg] = append(grouped[pkg], adv)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"advisories": grouped})
	})
	mux.HandleFunc("/rest/json/cves/2.0", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"vulnerabilities": []any{}})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, "{}")
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}
