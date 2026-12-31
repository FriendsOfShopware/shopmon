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
	prefixWebInstaller  = "installer."
	webInstallerCheckID = prefixWebInstaller + "web_installer"

	// webInstallerFile is the single-file Shopware web installer and updater.
	// It is uploaded into the public directory and must be removed once the
	// installation or update finished: anyone who can reach it can run it.
	webInstallerFile = "shopware-installer.phar.php"
	webInstallerLink = "https://docs.shopware.com/en/shopware-6-en/update-guides/updating-shopware"
)

// checkWebInstaller reports an error while the Shopware web installer can still
// be opened on the shop's public URL. Shopmon's status-change notification
// emails the organization when this check turns red.
func checkWebInstaller(ctx context.Context, input Input, output *Output) {
	if input.URL == "" || input.WebClient == nil {
		return
	}
	target, err := url.Parse(strings.TrimRight(input.URL, "/") + "/" + webInstallerFile)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return
	}

	ctx, span := otel.Tracer("shopmon/checker").Start(ctx, "installer.check")
	defer span.End()

	exposed, err := webInstallerReachable(ctx, input.WebClient, target)
	if err != nil {
		// Unknown is not the same as removed: keep the last known result.
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		output.MarkUnavailable(SourceSecurity, prefixWebInstaller)
		return
	}
	if exposed {
		output.Error(webInstallerCheckID, "check.installer.exposed", map[string]any{"file": webInstallerFile}, SourceSecurity, webInstallerLink)
		return
	}
	output.Success(webInstallerCheckID, "check.installer.notFound", nil, SourceSecurity, "")
}

func webInstallerReachable(ctx context.Context, client *http.Client, target *url.URL) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return false, fmt.Errorf("build web installer request: %w", err)
	}
	req.Header.Set("Accept", "text/html")
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("request web installer: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	if resp.StatusCode >= 500 {
		return false, fmt.Errorf("web installer request returned HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return false, nil
	}
	// The installer may redirect into its own routes. A redirect elsewhere,
	// such as to the storefront home page, means the file is gone.
	final := resp.Request.URL
	return final.Host == target.Host && strings.Contains(final.Path, webInstallerFile), nil
}
