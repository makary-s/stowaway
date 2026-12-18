package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// Complete reads only local bindings and store metadata. In particular, do not
// run status here: even a single managed directory can contain a large tree.
func Complete(cwd, verb, store, prefix string) []string {
	p, err := Discover(cwd, false)
	if err != nil {
		return nil
	}
	if verb == "add" {
		return localNames(p, prefix)
	}
	home, err := dataHome()
	if err != nil {
		return nil
	}
	project := filepath.Join(home, p.ID)
	entries, err := os.ReadDir(project)
	if err != nil {
		return nil
	}
	var names []string
	stores := map[string]string{}
	for _, d := range entries {
		if !d.IsDir() || !storeName.MatchString(d.Name()) {
			continue
		}
		id, e := identifier(filepath.Join(project, d.Name()), "id", false)
		if e != nil || id == "" {
			continue
		}
		stores[id] = d.Name()
		names = append(names, d.Name())
	}
	if verb == "store" {
		return names
	}
	selected := store
	if selected == "" {
		selected = "default"
		def, e := Read(project, ".default")
		if e != nil {
			return nil
		}
		if def.Hash != "" {
			selected = string(def.Data)
		}
	}
	if !storeName.MatchString(selected) {
		return nil
	}
	wt, err := identifier(p.State, "id", false)
	if err != nil {
		return nil
	}
	s := session{Project: p, data: filepath.Join(project, selected)}
	var keys []string
	if slices.Contains(names, selected) {
		keys, err = s.inventory()
	}
	if err != nil {
		return nil
	}
	s.data = p.State
	bound, err := s.inventory()
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, key := range append(keys, bound...) {
		name := strings.TrimPrefix(key, p.Scope+"/")
		if seen[key] || !strings.HasPrefix(name, prefix) {
			continue
		}
		seen[key] = true
		if _, e := p.Key(name); e != nil {
			continue
		}
		meta := filepath.Join("files", key, ".stowaway")
		raw, e := Read(p.State, filepath.Join(meta, "state.json"))
		if e != nil {
			continue
		}
		var b binding
		connected := wt != "" && json.Unmarshal(raw.Data, &b) == nil && b.WT == wt && b.Project == p.ID && stores[b.Store] != ""
		owner := selected
		if connected && store == "" {
			owner = stores[b.Store]
		}
		dir := filepath.Join(project, owner, meta)
		gen, e := identifier(dir, "generation", false)
		if e != nil || gen == "" {
			continue
		}
		connected = connected && stores[b.Store] == owner && b.Generation == gen
		paused := connected && strings.HasPrefix(b.Base, "paused:")
		switch verb {
		case "resume":
			if !paused {
				continue
			}
		case "pause", "push", "on", "off", "pull", "restore":
			if paused || !suggestOperation(p, verb, key, dir, connected) {
				continue
			}
		}
		out = append(out, name)
	}
	return out
}

func suggestOperation(p Project, verb, key, dir string, connected bool) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	live := ""
	for _, d := range entries {
		if d.IsDir() && strings.HasPrefix(d.Name(), "live-") && validID(d.Name()[5:]) {
			live = filepath.Join(dir, d.Name(), "data")
		}
	}
	if verb == "off" {
		return live != ""
	}
	fd, e := parentDir(p.Root, key, false)
	if e != nil {
		return os.IsNotExist(e) && (verb == "pull" || verb == "restore")
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	leaf := filepath.Base(key)
	if e = unix.Fstatat(fd, leaf, &st, unix.AT_SYMLINK_NOFOLLOW); e != nil {
		return os.IsNotExist(e) && (verb == "pull" || verb == "restore")
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		buf := make([]byte, len(live)+1)
		n, e := unix.Readlinkat(fd, leaf, buf)
		linked := e == nil && n == len(live) && string(buf[:n]) == live
		return verb == "pause" && connected && linked || verb == "pull" && !linked
	}
	switch verb {
	case "on", "push":
		return connected && live == ""
	case "restore":
		return live == ""
	case "pull":
		return true
	}
	return false
}

// Only list the directory being typed, never recurse into the working copy.
func localNames(p Project, prefix string) []string {
	dir, _ := filepath.Split(prefix)
	key := p.Scope
	if dir != "" {
		var err error
		key, err = p.Key(strings.TrimSuffix(dir, "/"))
		if err != nil {
			return nil
		}
	}
	fd, err := openDir(filepath.Join(p.Root, key), false)
	if err != nil {
		return nil
	}
	f := os.NewFile(uintptr(fd), key)
	defer f.Close()
	entries, _ := f.ReadDir(4096)
	var names []string
	for _, d := range entries {
		name := dir + d.Name()
		if !strings.HasPrefix(name, prefix) || d.Type()&os.ModeSymlink != 0 {
			continue
		}
		if _, err := p.Key(name); err != nil {
			continue
		}
		if d.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	return names
}
