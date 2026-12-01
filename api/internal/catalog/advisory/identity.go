package advisory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
)

// originUpstream is the catalog origin written by Packagist sync. Shopmon and
// GitHub rows keep their id for the life of the vulnerability; only an
// upstream row is retired when a stronger identifier arrives.
const originUpstream = "upstream"

// advisoryIDRank orders the identities one vulnerability passes through.
// Packagist publishes a PKSA immediately, often a GHSA next, and a CVE last.
// A higher rank replaces the advisory primary key. Anything else (a
// SHOPMON-… id, for example) ranks with a PKSA so it never outranks a CVE
// unless the caller already decided it is the manual survivor.
func advisoryIDRank(id string) int {
	switch {
	case strings.HasPrefix(strings.ToUpper(id), "CVE-"):
		return 3
	case strings.HasPrefix(strings.ToUpper(id), "GHSA-"):
		return 2
	default:
		return 1
	}
}

// resolveAdvisoryIdentity picks the composer_advisory id this Packagist row
// should be written under, and reports the id that currently holds its PKSA
// when that row already exists.
//
// The packagist id is unique, so a later CVE cannot be inserted beside the
// GHSA- or PKSA-keyed row from the previous sync. Upgrading moves that row.
// Downgrading (a feed entry that has lost its CVE) keeps the stronger id, or
// the same sync would fork the vulnerability and then fail the unique index.
func (s *Service) resolveAdvisoryIdentity(ctx context.Context, txq *queries.Queries, packagistID, canonicalID, cve, ghsa string, manual bool) (effectiveID, previousID string, absorb bool, err error) {
	existing, err := txq.GetComposerAdvisoryPackageByPackagistID(ctx, &packagistID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			reused, ok, lookupErr := s.matchingStoredIdentity(ctx, txq, canonicalID, cve, ghsa)
			if lookupErr != nil {
				return "", "", false, lookupErr
			}
			if ok {
				return reused, "", false, nil
			}
			return canonicalID, "", false, nil
		}
		return "", "", false, fmt.Errorf("lookup package %s: %w", packagistID, err)
	}
	previousID = existing.AdvisoryID
	if previousID == canonicalID {
		return canonicalID, previousID, false, nil
	}

	holder, err := txq.GetComposerAdvisory(ctx, previousID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return canonicalID, previousID, true, nil
		}
		return "", "", false, fmt.Errorf("load advisory %s: %w", previousID, err)
	}
	// A PKSA already on a Shopmon or GitHub row stays there. A different
	// manual match (a GHSA import found before the Shopmon row) must not
	// pull the package off that holder. An upstream holder may still be
	// absorbed into the linked manual row.
	if holder.Origin != originUpstream {
		return previousID, previousID, false, nil
	}
	// A corrected CVE is a different vulnerability. Reusing the old key would
	// write the new CVE onto it, and the next PKSA for the old CVE would join
	// the wrong parent. Move only this package. An omitted CVE is not a
	// correction: the stored identity stays.
	if cvesConflict(holder.Cve, cve) {
		return canonicalID, previousID, false, nil
	}
	if manual || advisoryIDRank(canonicalID) > advisoryIDRank(previousID) {
		return canonicalID, previousID, true, nil
	}
	return previousID, previousID, false, nil
}

// matchingStoredIdentity finds an advisory that already carries this GHSA
// under a stronger id. A later package for the same GHSA, with no CVE yet,
// must join that row instead of recreating the GHSA key the rekey just retired.
func (s *Service) matchingStoredIdentity(ctx context.Context, txq *queries.Queries, canonicalID, cve, ghsa string) (string, bool, error) {
	if strings.TrimSpace(ghsa) == "" {
		return "", false, nil
	}
	row, err := txq.GetComposerAdvisoryByGhsa(ctx, &ghsa)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("lookup ghsa %s: %w", ghsa, err)
	}
	if row.AdvisoryID == canonicalID || cvesConflict(row.Cve, cve) {
		return "", false, nil
	}
	if advisoryIDRank(row.AdvisoryID) < advisoryIDRank(canonicalID) {
		return "", false, nil
	}
	return row.AdvisoryID, true, nil
}

// survivorLineageMatches reports whether retired's shop state belongs on survivor.
func (s *Service) survivorLineageMatches(ctx context.Context, txq *queries.Queries, survivorID, retiredID string) (bool, error) {
	survivor, err := txq.GetComposerAdvisory(ctx, survivorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil
		}
		return false, fmt.Errorf("load advisory %s: %w", survivorID, err)
	}
	retired, err := txq.GetComposerAdvisory(ctx, retiredID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil
		}
		return false, fmt.Errorf("load advisory %s: %w", retiredID, err)
	}
	n, err := txq.CountComposerAdvisoryPackagesForAdvisory(ctx, survivorID)
	if err != nil {
		return false, fmt.Errorf("count packages for %s: %w", survivorID, err)
	}
	return sameAdvisoryLineage(survivor, retired, n), nil
}

func sameAdvisoryLineage(survivor, retired queries.ComposerAdvisory, survivorPackages int32) bool {
	// A Shopmon or GitHub survivor was selected by an explicit CVE or GHSA
	// link. An empty upstream row was created for this rekey. An existing
	// upstream advisory is the same vulnerability only when the GHSAs agree.
	if survivor.Origin != originUpstream || survivorPackages == 0 {
		return true
	}
	return ghsasEqual(survivor.GhsaID, retired.GhsaID)
}

func ghsasEqual(a, b *string) bool {
	if a == nil || b == nil {
		return false
	}
	left := strings.TrimSpace(*a)
	right := strings.TrimSpace(*b)
	return left != "" && strings.EqualFold(left, right)
}

func cvesConflict(stored *string, incoming string) bool {
	incoming = strings.TrimSpace(incoming)
	if stored == nil || strings.TrimSpace(*stored) == "" || incoming == "" {
		return false
	}
	return !strings.EqualFold(strings.TrimSpace(*stored), incoming)
}

// absorbAdvisory folds an upstream advisory into the id the sync is keeping.
// Matches, notification markers, and suppressions move with it so a shop that
// was already told, or has already acknowledged the vulnerability, is not
// alerted again under the new id. The whole upsert runs in one transaction;
// a failure here rolls the run back instead of leaving both ids behind.
func (s *Service) absorbAdvisory(ctx context.Context, txq *queries.Queries, fromID, toID string) error {
	if fromID == "" || fromID == toID {
		return nil
	}
	from, err := txq.GetComposerAdvisory(ctx, fromID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("load advisory %s: %w", fromID, err)
	}
	if from.Origin != originUpstream {
		return nil
	}

	survivor, err := txq.GetComposerAdvisory(ctx, toID)
	if err != nil {
		return fmt.Errorf("load advisory %s: %w", toID, err)
	}
	survivorPackages, err := txq.CountComposerAdvisoryPackagesForAdvisory(ctx, toID)
	if err != nil {
		return fmt.Errorf("count packages for %s: %w", toID, err)
	}
	// A feed-claimed CVE can name an advisory that already exists. Moving this
	// row's suppressions and notification markers onto it would let one
	// package's acknowledgement hide a different vulnerability. Follow state
	// only for a brand-new id, or when both rows already share a GHSA.
	transferState := sameAdvisoryLineage(survivor, from, survivorPackages)

	if transferState {
		if err := txq.FillComposerAdvisoryFromRetired(ctx, queries.FillComposerAdvisoryFromRetiredParams{
			SurvivorID: toID,
			RetiredID:  fromID,
		}); err != nil {
			return fmt.Errorf("keep details from %s: %w", fromID, err)
		}
	}
	if err := txq.MoveComposerAdvisoryPackagesNoConflict(ctx, queries.MoveComposerAdvisoryPackagesNoConflictParams{
		NewID: toID,
		OldID: fromID,
	}); err != nil {
		return fmt.Errorf("move packages from %s: %w", fromID, err)
	}
	if err := txq.DeleteCollidingComposerAdvisoryPackages(ctx, queries.DeleteCollidingComposerAdvisoryPackagesParams{
		OldID: fromID,
		NewID: toID,
	}); err != nil {
		return fmt.Errorf("drop colliding packages from %s: %w", fromID, err)
	}
	if transferState {
		if err := transferAdvisoryReferences(ctx, txq, toID, fromID); err != nil {
			return err
		}
	}

	remaining, err := txq.CountComposerAdvisoryPackagesForAdvisory(ctx, fromID)
	if err != nil {
		return fmt.Errorf("count packages for %s: %w", fromID, err)
	}
	if remaining > 0 {
		slog.WarnContext(ctx, "advisory identity change left packages behind",
			"from", fromID, "to", toID, "remaining", remaining)
		return nil
	}
	if err := txq.DeleteComposerAdvisory(ctx, fromID); err != nil {
		return fmt.Errorf("delete retired advisory %s: %w", fromID, err)
	}
	slog.InfoContext(ctx, "rekeyed composer advisory", "from", fromID, "to", toID)
	return nil
}

// transferAdvisoryReferences moves shop state from retired onto survivor.
// Same order as linking a Shopmon advisory to an already-synced official row:
// expired suppressions are retired first so the partial unique indexes can
// accept the rows that are still in force.
func transferAdvisoryReferences(ctx context.Context, txq *queries.Queries, survivor, retired string) error {
	if err := txq.MergeEnvironmentAdvisoryMatches(ctx, queries.MergeEnvironmentAdvisoryMatchesParams{
		AdvisoryID:   survivor,
		AdvisoryID_2: retired,
	}); err != nil {
		return fmt.Errorf("move advisory matches from %s to %s: %w", retired, survivor, err)
	}
	if err := txq.MergeEnvironmentAdvisoryNotifications(ctx, queries.MergeEnvironmentAdvisoryNotificationsParams{
		AdvisoryID:   survivor,
		AdvisoryID_2: retired,
	}); err != nil {
		return fmt.Errorf("move advisory notifications from %s to %s: %w", retired, survivor, err)
	}
	if err := txq.RevokeExpiredSuppressionsForAdvisoryMerge(ctx, []string{survivor, retired}); err != nil {
		return fmt.Errorf("retire expired suppressions for %s: %w", retired, err)
	}
	if err := txq.MergeRevokedAdvisorySuppressions(ctx, queries.MergeRevokedAdvisorySuppressionsParams{
		AdvisoryID:   survivor,
		AdvisoryID_2: retired,
	}); err != nil {
		return fmt.Errorf("move revoked suppressions from %s to %s: %w", retired, survivor, err)
	}
	if err := txq.MergeActiveAdvisorySuppressions(ctx, queries.MergeActiveAdvisorySuppressionsParams{
		AdvisoryID:   survivor,
		AdvisoryID_2: retired,
	}); err != nil {
		return fmt.Errorf("move active suppressions from %s to %s: %w", retired, survivor, err)
	}
	return nil
}

// placePackagistPackage sits the PKSA on (advisoryID, packageName) before the
// primary-key upsert. A package rename keeps the same advisory id and the
// same packagist id, which the primary key does not treat as a conflict, so
// the unique index would reject the insert. When the destination slot is
// already taken, the old row is removed and the upsert writes the slot.
func (s *Service) placePackagistPackage(ctx context.Context, txq *queries.Queries, packagistID, advisoryID, packageName string) error {
	row, err := txq.GetComposerAdvisoryPackageByPackagistID(ctx, &packagistID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("lookup package %s: %w", packagistID, err)
	}
	if row.AdvisoryID == advisoryID && row.PackageName == packageName {
		return nil
	}
	if row.AdvisoryID != advisoryID {
		if err := txq.DeleteComposerAdvisoryPackageByPackagistID(ctx, &packagistID); err != nil {
			return fmt.Errorf("free packagist id %s: %w", packagistID, err)
		}
		return nil
	}

	_, err = txq.GetComposerAdvisoryPackage(ctx, queries.GetComposerAdvisoryPackageParams{
		AdvisoryID:  advisoryID,
		PackageName: packageName,
	})
	if err == nil {
		if err := txq.DeleteComposerAdvisoryPackageByPackagistID(ctx, &packagistID); err != nil {
			return fmt.Errorf("free packagist id %s: %w", packagistID, err)
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("lookup package slot %s/%s: %w", advisoryID, packageName, err)
	}
	if err := txq.RenameComposerAdvisoryPackageByPackagistID(ctx, queries.RenameComposerAdvisoryPackageByPackagistIDParams{
		PackageName:         packageName,
		PackagistAdvisoryID: &packagistID,
	}); err != nil {
		return fmt.Errorf("rename package for %s: %w", packagistID, err)
	}
	return nil
}
