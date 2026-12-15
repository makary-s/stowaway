package integrations

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const repository = "makary-s/stowaway"
const releasesURL = "https://github.com/" + repository + "/releases"
const vsix = "stowaway.vsix"

var extensionTag = regexp.MustCompile(`^vscode-v[0-9]+\.[0-9]+\.[0-9]+$`)

func githubGet(ctx context.Context, url string) (*http.Response, error) {
	client := http.Client{Timeout: time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

func latestExtension(ctx context.Context) (string, error) {
	// GitHub's "latest" is reserved for the CLI. Compare publication times
	// across pages, including when a release targets an older commit.
	var latest string
	var published time.Time
	for page := 1; ; page++ {
		url := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=100&page=%d", repository, page)
		resp, err := githubGet(ctx, url)
		if err != nil {
			return "", fmt.Errorf("Could not list VS Code releases: %w", err)
		}
		var releases []struct {
			Tag        string    `json:"tag_name"`
			Published  time.Time `json:"published_at"`
			Draft      bool      `json:"draft"`
			Prerelease bool      `json:"prerelease"`
		}
		err = json.NewDecoder(resp.Body).Decode(&releases)
		resp.Body.Close()
		if err != nil {
			return "", fmt.Errorf("Could not read GitHub releases: %w", err)
		}
		for _, r := range releases {
			if !r.Draft && !r.Prerelease && r.Published.After(published) && extensionTag.MatchString(r.Tag) {
				latest, published = r.Tag, r.Published
			}
		}
		if !strings.Contains(resp.Header.Get("Link"), `rel="next"`) {
			break
		}
	}
	if latest == "" {
		return "", errors.New("No stable VS Code extension release found. From a Stowaway checkout, run ./editors/vscode/install-dev.sh.")
	}
	return latest, nil
}

func extensionAssets(tag string) string {
	return releasesURL + "/download/" + tag + "/"
}

func downloadVSIX(ctx context.Context, tag, file string) error {
	base := extensionAssets(tag)
	sums, err := githubGet(ctx, base+"checksums.txt")
	if err != nil {
		return err
	}
	expected, err := io.ReadAll(io.LimitReader(sums.Body, 4096))
	sums.Body.Close()
	if err != nil {
		return err
	}
	resp, err := githubGet(ctx, base+vsix)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), resp.Body)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if strings.TrimSpace(string(expected)) != fmt.Sprintf("%x  %s", hash.Sum(nil), vsix) {
		return fmt.Errorf("SHA-256 verification failed for %s. Installation cancelled. Check checksums.txt in %s.", vsix, tag)
	}
	return nil
}

func installVSIX(ctx context.Context, code string) (string, error) {
	tag, err := latestExtension(ctx)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "stowaway-vscode-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, vsix)
	if err := downloadVSIX(ctx, tag, file); err != nil {
		return "", fmt.Errorf("Could not install %s: %w", tag, err)
	}
	_, err = invoke(ctx, code, "--install-extension", file, "--force")
	return strings.TrimPrefix(tag, "vscode-v"), err
}
