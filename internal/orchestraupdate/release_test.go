package orchestraupdate

// URL-policy tests for release asset downloads, all offline: these only
// parse URLs — no network, no filesystem. They pin the exact production
// allowlist (github.com, objects.githubusercontent.com, and
// release-assets.githubusercontent.com — exact hosts, never wildcards,
// and a port-bearing host never matches) plus the HTTPS-only scheme, the
// official /<owner>/<repo>/releases/download/ path prefix, and the
// asset-name tail.

import (
	"strings"
	"testing"
)

func TestDefaultAssetHostsAreExact(t *testing.T) {
	want := []string{"github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com"}
	if strings.Join(defaultAssetHosts, ",") != strings.Join(want, ",") {
		t.Fatalf("defaultAssetHosts = %v, want exactly %v (no wildcards, no extras)", defaultAssetHosts, want)
	}
}

func TestCheckAssetURL(t *testing.T) {
	const name = "orchestra-v0.9.1-darwin-arm64.tar.gz"
	const prefix = "/" + repoOwner + "/" + repoName + "/releases/download/"
	tests := []struct {
		name    string
		url     string
		wantErr string
	}{
		{
			name: "github.com asset URL is allowed",
			url:  "https://github.com" + prefix + name,
		},
		{
			name: "objects.githubusercontent.com redirect target is allowed",
			url:  "https://objects.githubusercontent.com" + prefix + name,
		},
		{
			name: "release-assets.githubusercontent.com redirect target is allowed",
			url:  "https://release-assets.githubusercontent.com" + prefix + name,
		},
		{
			name:    "a foreign host is refused",
			url:     "https://evil.example" + prefix + name,
			wantErr: "not allowlisted",
		},
		{
			name:    "a port-bearing host never matches the allowlist",
			url:     "https://github.com:443" + prefix + name,
			wantErr: "not allowlisted",
		},
		{
			name:    "plain HTTP is refused",
			url:     "http://github.com" + prefix + name,
			wantErr: "not HTTPS",
		},
		{
			name:    "a path outside the official release prefix is refused",
			url:     "https://github.com/evil/repo/releases/download/" + name,
			wantErr: "not an official release asset URL",
		},
		{
			name:    "a URL not ending in the asset name is refused",
			url:     "https://github.com" + prefix + "other-name.tar.gz",
			wantErr: "does not end in the asset name",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Options{}.checkAssetURL(assetRef{Name: name, URL: tt.url})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("checkAssetURL(%s) = %v, want accepted", tt.url, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("checkAssetURL(%s) error = %v, want containing %q", tt.url, err, tt.wantErr)
			}
		})
	}
}
