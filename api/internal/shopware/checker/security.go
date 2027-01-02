package checker

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/friendsofshopware/shopmon/api/internal/version"
)

// SecurityAdvisory is a catalog entry used to flag vulnerable Shopware
// installs. Populated from the local composer_advisory table (Packagist sync,
// plus advisories authored by Shopmon admins). One entry is one logical
// CVE/GHSA, which may cover multiple packages.
type SecurityAdvisory struct {
	ID       string
	Title    string
	CVE      string
	GHSA     string
	Link     string
	Severity string
	// Origin is "shopmon" for Shopmon-authored advisories and "upstream" for
	// synced ones; it selects the message keys that mark Shopmon reports.
	Origin   string
	Packages []SecurityAdvisoryPackage
}

// SecurityAdvisoryPackage is a package-specific version range for an advisory.
type SecurityAdvisoryPackage struct {
	PackageName      string
	AffectedVersions string
}

const (
	swagPlatformSecurity = "SwagPlatformSecurity"
	// shopwarePackagePrefix marks first-party Composer packages, whose version
	// is known from /_info/config even when no SBOM is available.
	shopwarePackagePrefix = "shopware/"
)

func checkSecurity(ctx context.Context, input Input, output *Output) {
	_ = ctx
	// Plugin resolution below needs the installed SwagPlatformSecurity version,
	// so without the extension list the advisories cannot be judged either way.
	// Emitting no checks would look like they were resolved, so the source is
	// marked unavailable and the caller keeps the previous findings.
	if input.Missing.Extensions {
		output.MarkUnavailable(SourceSecurity, prefixSecurity)
		return
	}

	if len(input.SecurityAdvisories) == 0 {
		return
	}

	shopwareVersion := strings.TrimSpace(input.Config.Version)
	if shopwareVersion == "" {
		return
	}

	// SwagPlatformSecurity backports individual core fixes. Each is resolved
	// against the installed plugin version rather than suppressing every
	// advisory whenever the plugin happens to be current — that older rule both
	// hid advisories the plugin does not fix and showed ones it does.
	securityPlugin := findExtension(input.Extensions, swagPlatformSecurity)
	fixes := NewPluginFixes(input.SecurityPluginFixes, input.SecurityPluginCoverage)

	for _, adv := range input.SecurityAdvisories {
		// An advisory can affect several installed packages. The check shows
		// the one that matters most.
		var worst *Check
		for _, match := range advisoryMatches(shopwareVersion, input.InstalledPackages, adv) {
			resolution := fixes.Resolve(adv.GHSA, match.PackageName, shopwareVersion, securityPlugin)
			if check := advisoryCheck(match, resolution); worst == nil || statusRank(check.Level) > statusRank(worst.Level) {
				worst = &check
			}
		}
		if worst == nil {
			continue
		}
		switch worst.Level {
		case StatusRed:
			output.Error(worst.ID, worst.MessageKey, worst.MessageParams, SourceSecurity, worst.Link)
		case StatusYellow:
			output.Warning(worst.ID, worst.MessageKey, worst.MessageParams, SourceSecurity, worst.Link)
		default:
			output.Success(worst.ID, worst.MessageKey, worst.MessageParams, SourceSecurity, worst.Link)
		}
	}
}

func statusRank(level Status) int {
	return slices.Index([]Status{StatusGreen, StatusYellow, StatusRed}, level)
}

// advisoryCheck judges an advisory for one of the packages it affects.
func advisoryCheck(adv matchedAdvisory, resolution PluginResolution) Check {
	params := map[string]any{"title": adv.Title, "cve": adv.CVE, "id": adv.ID}
	check := Check{ID: securityCheckID(adv.SecurityAdvisory), Level: StatusYellow, MessageParams: params, Link: adv.Link}
	if IsUrgentAdvisory(adv.Severity, adv.PackageName) {
		check.Level = StatusRed
	}
	key := "check.security.advisory"
	if adv.CVE != "" {
		key = "check.security.advisoryCve"
	}
	// When the hit came from a dependency rather than the core itself, name
	// the package so the check is actionable.
	if !IsShopwarePackage(adv.PackageName) {
		params["package"] = adv.PackageName
		params["installedVersion"] = adv.InstalledVersion
		key = "check.security.advisoryPackage"
	}

	switch resolution.State {
	case CoverageCovered:
		// Report the mitigation instead of dropping the row: a green check
		// naming the plugin version is auditable, a missing row is not.
		params["securityPluginVersion"] = resolution.InstalledVersion
		params["securityPluginFixVersion"] = resolution.RequiredVersion
		key, check.Level = "check.security.advisoryMitigated", StatusGreen
	case CoverageOutdated:
		// Exposed, but one plugin update away rather than a core upgrade.
		params["securityPluginVersion"] = resolution.InstalledVersion
		params["securityPluginFixVersion"] = resolution.RequiredVersion
		key, check.Level = "check.security.advisoryPluginOutdated", StatusYellow
	case CoverageNotInstalled:
		params["securityPluginFixVersion"] = resolution.RequiredVersion
		key = "check.security.advisoryInstallPlugin"
	case CoverageNotBackported:
		key = "check.security.advisoryNotBackported"
	}
	check.MessageKey = advisoryMessageKey(key, adv.Origin)
	return check
}

// IsUrgentAdvisory reports whether an advisory can't wait for the next regular
// update: a critical one in any package, or a high one in Shopware itself.
// Only these turn a shop red and alert right away; libraries are rated for
// their worst case and published by the dozen. A Shopware advisory without a
// rating yet counts as urgent, because waiting for one could hide a bad hole.
func IsUrgentAdvisory(severity, packageName string) bool {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical":
		return true
	case "high", "":
		return IsShopwarePackage(packageName)
	default:
		return false
	}
}

// IsShopwarePackage reports whether a Composer package is part of Shopware
// itself. An empty name stands for the core.
func IsShopwarePackage(packageName string) bool {
	return packageName == "" || strings.HasPrefix(packageName, shopwarePackagePrefix)
}

// IsAdvisoryCheck reports whether a check was created for an advisory.
func IsAdvisoryCheck(checkID string) bool {
	return strings.HasPrefix(checkID, prefixSecurity)
}

// matchedAdvisory pairs an advisory with the specific package that triggered it,
// so the rendered check can name the vulnerable dependency.
type matchedAdvisory struct {
	SecurityAdvisory
	PackageName      string
	InstalledVersion string
}

// advisoryMatches returns the installed packages that adv affects.
//
// When an SBOM is available (FroshTools exposes the Composer package
// inventory), every installed package is checked against its constraints, which
// catches vulnerabilities in dependencies like symfony/* or twig/*. Without an
// SBOM it degrades to the previous behaviour: shopware/* constraints evaluated
// against the Shopware core version only.
func advisoryMatches(shopwareVersion string, installed map[string]string, adv SecurityAdvisory) []matchedAdvisory {
	var out []matchedAdvisory
	for _, pkg := range adv.Packages {
		constraint := strings.TrimSpace(pkg.AffectedVersions)
		// Both empty and "*" mean "everything" to version.Satisfies, and "*" is
		// what ingest stores when Packagist omits the range. Treating it as a
		// real constraint would report every shop as vulnerable on the strength
		// of an incomplete advisory row. sbom.affects rejects it for the same
		// reason; the two matchers must agree.
		if constraint == "" || constraint == "*" {
			continue
		}

		// Prefer the version the SBOM reports for this exact package; fall back
		// to the core version for shopware/* so shops without an SBOM keep
		// getting core advisories.
		installedVersion, known := lookupInstalledVersion(installed, pkg.PackageName)
		if !known {
			if !strings.HasPrefix(pkg.PackageName, shopwarePackagePrefix) {
				continue
			}
			installedVersion = shopwareVersion
		}
		if installedVersion == "" {
			continue
		}

		ok, err := version.Satisfies(installedVersion, constraint)
		if err != nil {
			slog.Debug("skip advisory package with unparseable constraint",
				"advisoryId", adv.ID, "package", pkg.PackageName,
				"constraint", constraint, "error", err)
			continue
		}
		if ok {
			out = append(out, matchedAdvisory{SecurityAdvisory: adv, PackageName: pkg.PackageName, InstalledVersion: installedVersion})
		}
	}
	return out
}

// lookupInstalledVersion resolves a package name against the SBOM inventory.
// Composer package names are case-insensitive, and the inventory is stored
// lowercased.
func lookupInstalledVersion(installed map[string]string, packageName string) (string, bool) {
	if len(installed) == 0 {
		return "", false
	}
	if v, ok := installed[packageName]; ok {
		return v, true
	}
	v, ok := installed[strings.ToLower(strings.TrimSpace(packageName))]
	return v, ok
}

// advisoryMessageKey picks the message key variant that marks a
// Shopmon-authored advisory as a Shopmon report — users must be able to tell
// a Shopmon early warning apart from an official CVE at a glance. Every
// advisory* locale key has a *Shopmon twin carrying that marker.
func advisoryMessageKey(base, origin string) string {
	if origin == "shopmon" {
		return base + "Shopmon"
	}
	return base
}

// SecurityCheckID is the stable check id for an advisory. It is exported so
// callers that suppress by advisory (rather than by check) can derive the same
// id without duplicating the CVE > GHSA > advisory-id precedence rule.
func SecurityCheckID(cve, ghsa, advisoryID string) string {
	return securityCheckID(SecurityAdvisory{ID: advisoryID, CVE: cve, GHSA: ghsa})
}

func securityCheckID(adv SecurityAdvisory) string {
	if cve := strings.TrimSpace(adv.CVE); cve != "" {
		return fmt.Sprintf("security.%s", strings.ToUpper(cve))
	}
	if ghsa := strings.TrimSpace(adv.GHSA); ghsa != "" {
		return fmt.Sprintf("security.%s", ghsa)
	}
	return fmt.Sprintf("security.%s", adv.ID)
}
