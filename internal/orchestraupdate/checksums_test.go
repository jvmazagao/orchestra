package orchestraupdate

// Strict parsing tests for the two SHA256SUMS consumers: the
// release-level aggregate (exactly one entry for the platform tarball)
// and the in-bundle stage manifest. Everything here is pure data — no
// filesystem, no network.

import (
	"strings"
	"testing"
)

const fakeSum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseSums(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    []sumsEntry
		wantErr string
	}{
		{
			name: "two strict entries parse",
			data: fakeSum + "  orchestra-v1.0.0-darwin-arm64.tar.gz\n" + strings.Repeat("a", 64) + "  orchestra-v1.0.0-linux-amd64.tar.gz\n",
			want: []sumsEntry{
				{Sum: fakeSum, Name: "orchestra-v1.0.0-darwin-arm64.tar.gz"},
				{Sum: strings.Repeat("a", 64), Name: "orchestra-v1.0.0-linux-amd64.tar.gz"},
			},
		},
		{
			name:    "empty file is refused",
			data:    "",
			wantErr: "empty",
		},
		{
			name:    "only a newline is refused",
			data:    "\n",
			wantErr: "empty",
		},
		{
			name:    "blank line between entries is refused",
			data:    fakeSum + "  a.tar.gz\n\n" + fakeSum + "  b.tar.gz\n",
			wantErr: "line 2 is empty",
		},
		{
			name:    "one space separator is refused",
			data:    fakeSum + " a.tar.gz\n",
			wantErr: "two spaces",
		},
		{
			name:    "uppercase hex is refused",
			data:    strings.ToUpper(fakeSum) + "  a.tar.gz\n",
			wantErr: "lowercase",
		},
		{
			name:    "short digest is refused",
			data:    strings.Repeat("a", 63) + "  a.tar.gz\n",
			wantErr: "not 64 lowercase hexadecimal",
		},
		{
			// 64 hex characters plus two spaces make a 66-character
			// line, so a missing name is rejected as too short before
			// the name is ever examined — strict refusal, never repair.
			name:    "missing name is refused",
			data:    fakeSum + "  \n",
			wantErr: "too short",
		},
		{
			name:    "trailing space in name is refused",
			data:    fakeSum + "  a.tar.gz \n",
			wantErr: "surrounding whitespace",
		},
		{
			name:    "CR line ending is refused",
			data:    fakeSum + "  a.tar.gz\r\n",
			wantErr: "surrounding whitespace",
		},
		{
			name:    "duplicate names are refused",
			data:    fakeSum + "  a.tar.gz\n" + fakeSum + "  a.tar.gz\n",
			wantErr: "duplicate",
		},
		{
			name:    "binary-mode star marker is refused",
			data:    fakeSum + " *a.tar.gz\n",
			wantErr: "two spaces",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseSums([]byte(tt.data), "SHA256SUMS")
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("parseSums succeeded with %v, want error containing %q", got, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("parseSums error = %q, want containing %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseSums: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("parseSums returned %d entries, want %d", len(got), len(tt.want))
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("entry %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestTarballHashFromSums(t *testing.T) {
	other := strings.Repeat("b", 64)
	valid := []sumsEntry{
		{Sum: fakeSum, Name: "orchestra-v1.0.0-darwin-arm64.tar.gz"},
		{Sum: other, Name: "orchestra-v1.0.0-linux-amd64.tar.gz"},
	}
	tests := []struct {
		name    string
		entries []sumsEntry
		tarball string
		tag     string
		want    string
		wantErr string
	}{
		{
			name:    "exactly one entry for the platform tarball",
			entries: valid,
			tarball: "orchestra-v1.0.0-darwin-arm64.tar.gz",
			tag:     "v1.0.0",
			want:    fakeSum,
		},
		{
			name:    "no entry for the platform tarball",
			entries: valid,
			tarball: "orchestra-v1.0.0-linux-arm64.tar.gz",
			tag:     "v1.0.0",
			wantErr: "found 0",
		},
		{
			name: "a foreign-family entry is refused",
			entries: []sumsEntry{
				{Sum: fakeSum, Name: "some-other-project.tar.gz"},
			},
			tarball: "orchestra-v1.0.0-darwin-arm64.tar.gz",
			tag:     "v1.0.0",
			wantErr: "tarball family",
		},
		{
			name: "a same-prefix non-tarball entry is refused",
			entries: []sumsEntry{
				{Sum: fakeSum, Name: "orchestra-v1.0.0-SHA256SUMS"},
			},
			tarball: "orchestra-v1.0.0-darwin-arm64.tar.gz",
			tag:     "v1.0.0",
			wantErr: "tarball family",
		},
		{
			name: "an empty platform field is refused",
			entries: []sumsEntry{
				{Sum: fakeSum, Name: "orchestra-v1.0.0-.tar.gz"},
			},
			tarball: "orchestra-v1.0.0-darwin-arm64.tar.gz",
			tag:     "v1.0.0",
			wantErr: "unexpected platform field",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tarballHashFromSums(tt.entries, tt.tarball, tt.tag)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("tarballHashFromSums = %q, want error containing %q", got, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("tarballHashFromSums error = %q, want containing %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("tarballHashFromSums: %v", err)
			}
			if got != tt.want {
				t.Fatalf("tarballHashFromSums = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStageManifest(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantLen int
		wantErr string
	}{
		{
			name:    "bundle-relative names parse",
			data:    fakeSum + "  orchestra\n" + fakeSum + "  kit/agentsync.yaml\n",
			wantLen: 2,
		},
		{
			name:    "absolute name is refused",
			data:    fakeSum + "  /etc/passwd\n",
			wantErr: "safe relative path",
		},
		{
			name:    "dotdot name is refused",
			data:    fakeSum + "  kit/../evil\n",
			wantErr: "safe relative path",
		},
		{
			name:    "backslash name is refused",
			data:    fakeSum + "  kit\\agentsync.yaml\n",
			wantErr: "safe relative path",
		},
		{
			name:    "empty component is refused",
			data:    fakeSum + "  kit//roles\n",
			wantErr: "safe relative path",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := stageManifest([]byte(tt.data), "SHA256SUMS")
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("stageManifest succeeded with %v, want error containing %q", got, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("stageManifest error = %q, want containing %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("stageManifest: %v", err)
			}
			if len(got) != tt.wantLen {
				t.Fatalf("stageManifest returned %d entries, want %d", len(got), tt.wantLen)
			}
		})
	}
}

func TestValidTag(t *testing.T) {
	valid := []string{"v0.1.0", "v1.0.0", "v10.2.3-alpha+build", "v1" + strings.Repeat(".9", 30)}
	for _, tag := range valid {
		if !validTag(tag) {
			t.Errorf("validTag(%q) = false, want true", tag)
		}
	}
	invalid := []string{
		"", "1.2.3", "v", "vx1", "V1.2.3", "v1.2.3/", "v1.2.3 ", "v 1",
		"v1.2.3;", "orchestra", "v" + strings.Repeat("1", 64),
	}
	for _, tag := range invalid {
		if validTag(tag) {
			t.Errorf("validTag(%q) = true, want false", tag)
		}
	}
}
