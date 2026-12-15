package integrations

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type githubTransport func(*http.Request) (*http.Response, error)

func (f githubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestInstallVSCode(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "installed")
	t.Setenv("MARKER", marker)
	t.Setenv("PATH", dir)
	const code = `#!/bin/sh
case "$1" in
    --install-extension) [ -s "$2" ] && [ "$3" = --force ] && printf '%s' "$2" > "$MARKER" ;;
    --list-extensions) echo "$INSTALLED" ;;
    *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "code"), []byte(code), 0755); err != nil {
		t.Fatal(err)
	}

	const first = `[{"tag_name":"v1.2.3","published_at":"2026-04-04T00:00:00Z"},
		{"tag_name":"vscode-v0.4.0","draft":true,"published_at":"2026-04-04T00:00:00Z"},
		{"tag_name":"vscode-v0.3.0","prerelease":true,"published_at":"2026-04-03T00:00:00Z"}]`
	const second = `[{"tag_name":"vscode-v0.2.0","published_at":"2026-03-03T00:00:00Z"},
		{"tag_name":"vscode-v0.1.0","published_at":"2026-01-01T00:00:00Z"}]`
	const api = "https://api.github.com/repos/makary-s/stowaway/releases?per_page=100&page="
	const base = "https://github.com/makary-s/stowaway/releases/download/vscode-v0.2.0/"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	for _, tc := range []struct {
		name, installed                              string
		noRelease, corrupt, invoked, success, manual bool
	}{
		{name: "manual download without code", manual: true},
		{name: "no stable release", noRelease: true},
		{name: "bad checksum", corrupt: true},
		{name: "unconfirmed installation", installed: "another.stowaway@1.2.3", invoked: true},
		{name: "confirmed installation", installed: "makary-s.stowaway@0.2.0", invoked: true, success: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("INSTALLED", tc.installed)
			responses := map[string]string{
				api + "1":              first,
				api + "2":              second,
				base + "checksums.txt": fmt.Sprintf("%x  stowaway.vsix\n", sha256.Sum256([]byte("vsix"))),
				base + "stowaway.vsix": "vsix",
			}
			if tc.corrupt {
				responses[base+"stowaway.vsix"] += "corrupt"
			}
			http.DefaultTransport = githubTransport(func(req *http.Request) (*http.Response, error) {
				url := req.URL.String()
				body, ok := responses[url]
				if !ok {
					return nil, fmt.Errorf("unexpected request: %s", url)
				}
				header := make(http.Header)
				if url == api+"1" && !tc.noRelease {
					header.Set("Link", "<"+api+`2>; rel="next"`)
				}
				return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			if tc.manual {
				t.Setenv("PATH", t.TempDir())
				err := changeVSCode(t.Context(), true)
				if err == nil || !strings.Contains(err.Error(), base+"stowaway.vsix") {
					t.Fatalf("Missing direct download for the stable extension: %v", err)
				}
				return
			}
			if err := changeVSCode(t.Context(), true); (err == nil) != tc.success {
				t.Fatalf("Unexpected installation result: %v", err)
			}
			path, err := os.ReadFile(marker)
			if !tc.invoked {
				if !os.IsNotExist(err) {
					t.Fatalf("Unexpected installation: %s, %v", path, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(string(path)); !os.IsNotExist(err) {
				t.Fatalf("Expected temporary VSIX to be removed: %v", err)
			}
			if err := os.Remove(marker); err != nil {
				t.Fatal(err)
			}
		})
	}
}
