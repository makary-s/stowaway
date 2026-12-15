package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ResolveWorktree returns nil for a disabled source. Verify the event before
// loading ignore rules, which can run commands in the new working copy.
func ResolveWorktree(source, path string) (*Config, error) {
	if source == "" || !filepath.IsAbs(path) {
		return nil, errors.New("expected a worktree provider and absolute root")
	}
	// A relative config directory could load plugins from the checkout.
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME"} {
		if value := os.Getenv(name); value != "" && !filepath.IsAbs(value) {
			return nil, fmt.Errorf("automatic restore requires an absolute %s", name)
		}
	}
	cfg, err := resolve(nil, source)
	if err != nil {
		return nil, fmt.Errorf("check the worktree and enabled plugins with stowaway plugin: %w", err)
	}
	if cfg == nil {
		return nil, nil
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if cfg.provider.Name != source || cfg.Scope != "" || cfg.Root != root {
		return nil, fmt.Errorf("worktree source %q or root does not match the detected project (%s at %s). Check the order with stowaway plugin", source, cfg.provider.Name, cfg.Root)
	}
	if err := cfg.loadRules(true); err != nil {
		return nil, err
	}
	return cfg, nil
}

// A marker identifies a stable project root. With no marker, always resolve.
type Hook struct {
	Marker     string
	Paths      func(root string) HookPaths
	CacheStamp func(root string, paths HookPaths, stamp string) string
}

type HookPaths struct {
	Watch  string
	Common string
}

func MarkerIdentity(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}

func externalHook(marker, watch string) Hook {
	return Hook{
		Marker: marker,
		Paths: func(root string) HookPaths {
			if !filepath.IsLocal(watch) {
				return HookPaths{}
			}
			return HookPaths{Watch: filepath.Join(root, watch)}
		},
		CacheStamp: func(_ string, _ HookPaths, stamp string) string { return stamp },
	}
}
