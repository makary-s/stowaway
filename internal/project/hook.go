package project

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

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
