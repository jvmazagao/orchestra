package orchestraupdate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

const (
	repoOwner = "jvmazagao"
	repoName  = "orchestra"

	userAgent = "orchestra-update"

	apiHost = "api.github.com"
)

var defaultAssetHosts = []string{"github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com"}

var (
	apiMaxBytes     int64 = 10 << 20
	sumsMaxBytes    int64 = 1 << 20
	tarballMaxBytes int64 = 256 << 20
	apiTimeout            = 30 * time.Second
	downloadTimeout       = 5 * time.Minute
	maxRedirects          = 5
)

type apiRelease struct {
	Tag        string     `json:"tag_name"`
	Draft      bool       `json:"draft"`
	Prerelease bool       `json:"prerelease"`
	Assets     []apiAsset `json:"assets"`
}

type apiAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type assetRef struct {
	Name string
	URL  string
	Size int64
}

func (o Options) extraHostSet() map[string]bool {
	set := make(map[string]bool, len(o.ExtraHosts))
	for _, h := range o.ExtraHosts {
		set[h] = true
	}
	return set
}

func (o Options) allowAPIHost(host string) bool {
	return host == apiHost || o.extraHostSet()[host]
}

func (o Options) allowAssetHost(host string) bool {
	for _, allowed := range defaultAssetHosts {
		if host == allowed {
			return true
		}
	}
	return o.extraHostSet()[host]
}

func (o Options) clientFor(timeout time.Duration, policy func(*http.Request, []*http.Request) error) *http.Client {
	base := o.HTTPClient
	if base == nil {
		base = &http.Client{}
	}
	c := *base
	c.Timeout = timeout
	c.CheckRedirect = policy
	return &c
}

func (o Options) apiRedirectPolicy() func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("too many redirects (limit %d)", maxRedirects)
		}
		if req.URL.Scheme != "https" || !o.allowAPIHost(req.URL.Host) {
			return fmt.Errorf("refusing a redirect to the non-allowlisted %s", req.URL)
		}
		return nil
	}
}

func (o Options) assetRedirectPolicy() func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("too many redirects (limit %d)", maxRedirects)
		}
		if req.URL.Scheme != "https" || !o.allowAssetHost(req.URL.Host) {
			return fmt.Errorf("refusing a redirect to the non-allowlisted %s", req.URL)
		}
		return nil
	}
}

func readBounded(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("the response exceeds the %d-byte bound", max)
	}
	return data, nil
}

func (o Options) checkAPIEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parsing the GitHub API URL %q: %v", raw, err)
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("the GitHub API URL %q is not HTTPS — refusing (this updater is anonymous public HTTPS only)", raw)
	}
	if !o.allowAPIHost(u.Host) {
		return nil, fmt.Errorf("the GitHub API URL host %q is not allowlisted (only %s is used in production)", u.Host, apiHost)
	}
	return u, nil
}

func fetchLatestRelease(o Options) (*apiRelease, error) {
	endpoint, err := o.checkAPIEndpoint(o.APIBaseURL)
	if err != nil {
		return nil, err
	}
	latest := endpoint.String() + "/repos/" + repoOwner + "/" + repoName + "/releases/latest"
	client := o.clientFor(apiTimeout, o.apiRedirectPolicy())
	req, err := http.NewRequest(http.MethodGet, latest, nil)
	if err != nil {
		return nil, fmt.Errorf("building the GitHub API request: %v", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the anonymous GitHub API request failed: %v (this updater is public HTTPS only; check the network or https://github.com/%s/%s)", err, repoOwner, repoName)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("GitHub returned 404 for the latest release of jvmazagao/orchestra — either the repository is private (this updater is anonymous-only by design: no gh, no tokens, no private authentication), or it has no published release yet; bootstrap or update manually instead: git clone https://github.com/jvmazagao/orchestra, then (once the repository is public) run 'go run ./cmd/agentsync update' from that checkout, or download the release assets by hand from the repository's Releases page")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("GitHub refused the anonymous request (HTTP %d) — the repository is not publicly readable or the anonymous rate limit was hit; wait and rerun, or download the release manually from the repository's Releases page (this updater never authenticates)", resp.StatusCode)
	default:
		return nil, fmt.Errorf("the GitHub API returned HTTP %d for the latest release", resp.StatusCode)
	}
	data, err := readBounded(resp.Body, apiMaxBytes)
	if err != nil {
		return nil, fmt.Errorf("reading the release JSON: %v", err)
	}
	var out apiRelease
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parsing the release JSON: %v", err)
	}
	if out.Tag == "" {
		return nil, errors.New("the release JSON has an empty tag_name — refusing")
	}
	return &out, nil
}

func findAssets(rel *apiRelease, tarballName, sumsName string) (assetRef, assetRef, error) {
	var tarballs, sums []assetRef
	var found []string
	for _, a := range rel.Assets {
		found = append(found, a.Name)
		ref := assetRef{Name: a.Name, URL: a.BrowserDownloadURL, Size: a.Size}
		switch a.Name {
		case tarballName:
			tarballs = append(tarballs, ref)
		case sumsName:
			sums = append(sums, ref)
		}
	}
	empty := assetRef{}
	if len(tarballs) == 0 || len(sums) == 0 {
		var missing []string
		if len(tarballs) == 0 {
			missing = append(missing, tarballName)
		}
		if len(sums) == 0 {
			missing = append(missing, sumsName)
		}
		return empty, empty, fmt.Errorf("the release %s does not provide the required asset(s) %s — a complete release ships both the platform tarball and the SHA256SUMS manifest; assets found: [%s]; inspect the repository's release by hand", rel.Tag, strings.Join(missing, ", "), strings.Join(found, ", "))
	}
	if len(tarballs) > 1 {
		return empty, empty, fmt.Errorf("the release %s lists the asset %q more than once — ambiguous, refusing", rel.Tag, tarballName)
	}
	if len(sums) > 1 {
		return empty, empty, fmt.Errorf("the release %s lists the asset %q more than once — ambiguous, refusing", rel.Tag, sumsName)
	}
	return tarballs[0], sums[0], nil
}

func (o Options) checkAssetURL(a assetRef) error {
	u, err := url.Parse(a.URL)
	if err != nil {
		return fmt.Errorf("the asset %q has an unparsable URL: %v", a.Name, err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("the asset %q URL is not HTTPS — refusing (public HTTPS only)", a.Name)
	}
	if !o.allowAssetHost(u.Host) {
		return fmt.Errorf("the asset %q URL host %q is not allowlisted — refusing (only the repository's GitHub release hosts are used)", a.Name, u.Host)
	}
	prefix := "/" + repoOwner + "/" + repoName + "/releases/download/"
	if !strings.HasPrefix(u.Path, prefix) {
		return fmt.Errorf("the asset %q URL is not an official release asset URL (expected a path under %s)", a.Name, prefix)
	}
	if path.Base(u.Path) != a.Name {
		return fmt.Errorf("the asset %q URL does not end in the asset name", a.Name)
	}
	return nil
}

func doFetch(o Options, a assetRef, maxBytes int64, w io.Writer) (int64, string, error) {
	if err := o.checkAssetURL(a); err != nil {
		return 0, "", err
	}
	if a.Size > 0 && a.Size > maxBytes {
		return 0, "", fmt.Errorf("the release lists the asset %s as %d bytes, over the %d-byte bound — refusing", a.Name, a.Size, maxBytes)
	}
	client := o.clientFor(downloadTimeout, o.assetRedirectPolicy())
	req, err := http.NewRequest(http.MethodGet, a.URL, nil)
	if err != nil {
		return 0, "", fmt.Errorf("building the download request for %s: %v", a.Name, err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return 0, "", fmt.Errorf("the asset %s is missing at its published URL (HTTP 404) — the release is incomplete; inspect the repository's release by hand", a.Name)
	}
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("downloading the asset %s: HTTP %d", a.Name, resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return 0, "", fmt.Errorf("the asset %s is %d bytes, over the %d-byte bound — refusing", a.Name, resp.ContentLength, maxBytes)
	}
	h := sha256.New()
	n, err := io.Copy(w, io.TeeReader(io.LimitReader(resp.Body, maxBytes+1), h))
	if err != nil {
		return n, "", fmt.Errorf("downloading the asset %s: %v", a.Name, err)
	}
	if n > maxBytes {
		return n, "", fmt.Errorf("the asset %s exceeds the %d-byte bound — refusing", a.Name, maxBytes)
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func fetchAsset(o Options, a assetRef, maxBytes int64) ([]byte, error) {
	var buf bytes.Buffer
	if _, _, err := doFetch(o, a, maxBytes, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func fetchAssetToFile(o Options, a assetRef, maxBytes int64, destPath string) (int64, string, error) {
	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, "", fmt.Errorf("creating the staging file %s: %v", destPath, err)
	}
	n, sum, err := doFetch(o, a, maxBytes, f)
	cerr := f.Close()
	if err != nil {
		return n, "", err
	}
	if cerr != nil {
		return n, "", fmt.Errorf("closing the staging file %s: %v", destPath, cerr)
	}
	return n, sum, nil
}
