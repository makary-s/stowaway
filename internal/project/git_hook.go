package project

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func gitHook() Hook {
	hook := Hook{Paths: gitPaths, CacheStamp: gitStamp}
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" {
		return hook
	}
	hook.Marker = ".git"
	return hook
}

func gitPaths(root string) HookPaths {
	cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-path", "HEAD", "--git-common-dir")
	cmd.Dir = root
	data, err := cmd.Output()
	paths := strings.Split(strings.TrimRight(string(data), "\n\r"), "\n")
	if err == nil && len(paths) == 2 && filepath.IsAbs(paths[0]) && filepath.IsAbs(paths[1]) {
		return HookPaths{Watch: paths[0], Common: paths[1]}
	}
	return HookPaths{}
}

// The common config supplies origin even in linked worktrees. Never put
// remote URLs or config contents in session data.
func gitStamp(root string, c HookPaths, stamp string) string {
	if c.Watch == "" || c.Common == "" || stamp == "" || os.Getenv("GIT_CONFIG_COUNT") != "" {
		return ""
	}
	home, _ := os.UserHomeDir()
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	paths := []string{
		filepath.Join(root, ".git"),
		filepath.Join(c.Common, "config"),
		filepath.Join(filepath.Dir(c.Watch), "config.worktree"),
		filepath.Join(home, ".gitconfig"),
		filepath.Join(xdg, "git/config"),
		"/etc/gitconfig",
		os.Getenv("GIT_CONFIG_GLOBAL"), os.Getenv("GIT_CONFIG_SYSTEM"),
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return ""
		}
		if !info.IsDir() {
			stamp += fmt.Sprintf(":%s:%d:%d", MarkerIdentity(path), info.ModTime().UnixNano(), info.Size())
		}
	}
	// Older sessions cached only the origin or directory hash.
	return stamp + ":uuid"
}
