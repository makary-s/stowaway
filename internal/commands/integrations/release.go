package integrations

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const repository = "makary-s/stowaway"
const vsix = "stowaway.vsix"

var extensionTag = regexp.MustCompile(`^vscode-v[0-9]+\.[0-9]+\.[0-9]+$`)

func latestExtension(gh string) (string, error) {
	// GitHub's "latest" is reserved for the CLI. Compare publication times
	// across pages, including when a release targets an older commit.
	const query = `.[] | select(.draft == false and .prerelease == false) | [.published_at, .tag_name] | @tsv`
	out, err := exec.Command(gh, "api", "--hostname", "github.com", "--paginate",
		"repos/"+repository+"/releases?per_page=100", "--jq", query).Output()
	if err != nil {
		return "", errors.New("Could not list VS Code releases. Check your connection and repository access with gh release list -R github.com/" + repository + ".")
	}
	var latest, published string
	for line := range strings.SplitSeq(string(out), "\n") {
		date, tag, ok := strings.Cut(line, "\t")
		if ok && date > published && extensionTag.MatchString(tag) {
			latest, published = tag, date
		}
	}
	if latest == "" {
		return "", errors.New("No stable VS Code extension release found. From a Stowaway checkout, run ./editors/vscode/install-dev.sh.")
	}
	return latest, nil
}

func installVSIX(code string) (string, error) {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return "", errors.New("Install GitHub CLI (gh), run gh auth login and retry.")
	}
	tag, err := latestExtension(gh)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "stowaway-vscode-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	download := exec.Command(gh, "release", "download", tag, "--repo", "github.com/"+repository,
		"--dir", dir, "--pattern", vsix, "--pattern", "checksums.txt")
	if err := download.Run(); err != nil {
		return "", fmt.Errorf("Could not download %s. Check access and assets with gh release view %s -R github.com/%s.", tag, tag, repository)
	}
	file := filepath.Join(dir, vsix)
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("Could not read %s from %s: %w", vsix, tag, err)
	}
	sums, err := os.ReadFile(filepath.Join(dir, "checksums.txt"))
	if err != nil || strings.TrimSpace(string(sums)) != fmt.Sprintf("%x  %s", sha256.Sum256(data), vsix) {
		return "", fmt.Errorf("SHA-256 verification failed for %s. Installation cancelled. Check checksums.txt in %s.", vsix, tag)
	}
	_, err = invoke(code, "--install-extension", file, "--force")
	return strings.TrimPrefix(tag, "vscode-v"), err
}
