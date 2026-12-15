package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
	"stowaway/internal/filesystem"
)

type Plugin struct {
	Name, Path                string
	Enabled, Builtin, Missing bool
}

func (c *config) enabled(name string) bool {
	if name == "git" {
		return c.EnableBuiltinPlugins == nil || *c.EnableBuiltinPlugins
	}
	return slices.Contains(c.Plugins, name)
}

func (p Plugin) WorktreeCommand() (string, error) {
	dir := filepath.Join(p.Path, "integrations")
	if err := filesystem.CheckDirectories(p.Path, dir); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "worktree")
	if err := filesystem.RequireFile(path); os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if err := checkExecutable(p.Path, path); err != nil {
		return "", err
	}
	return path, nil
}

// Keep the launcher outside the directory exchanged during plugin updates.
func (p Plugin) WorktreeLauncher() string {
	return filepath.Join(filepath.Dir(filepath.Dir(p.Path)), "hooks", p.Name+".worktree")
}

// Keep a removal guard separate from the launcher. Losing the script does
// not unregister it, and checking a disabled plugin must not run its code.
func (p Plugin) worktreeGuard() string {
	return filepath.Join(filepath.Dir(p.Path), ".worktree-"+p.Name)
}

func (p Plugin) GuardWorktree() error {
	err := os.Mkdir(p.worktreeGuard(), 0700)
	if os.IsExist(err) {
		return filesystem.CheckDirectories(filepath.Dir(p.Path), p.worktreeGuard())
	}
	return err
}

func (p Plugin) UnguardWorktree() error {
	err := unix.Rmdir(p.worktreeGuard())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (p Plugin) requireUnregistered() error {
	for _, path := range []string{p.WorktreeLauncher(), p.worktreeGuard()} {
		entry, err := filesystem.Entry(path)
		if err != nil {
			return err
		}
		if entry != nil {
			return fmt.Errorf("Remove the worktree integration first. Run\nstowaway integrations remove %s.worktree", p.Name)
		}
	}
	return nil
}

type catalog struct {
	dir, path string
	raw       []byte
	config
}

func loadCatalog() (*catalog, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	cfg, err := parseConfig(raw)
	if err != nil {
		return nil, err
	}
	return &catalog{filepath.Join(filepath.Dir(path), "plugins"), path, raw, cfg}, nil
}

// Listing never executes a resolver, even when the current project is broken.
func Plugins() ([]Plugin, error) {
	c, err := loadCatalog()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var list []Plugin
	for _, name := range c.Plugins {
		path := filepath.Join(c.dir, name)
		list = append(list, Plugin{Name: name, Path: path, Enabled: true, Missing: filesystem.RequireFile(filepath.Join(path, "plugin.yaml")) != nil})
	}
	list = append(list, Plugin{Name: "git", Builtin: true, Enabled: c.enabled("git")})
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !validPluginName(name) || slices.Contains(c.Plugins, name) {
			continue
		}
		path := filepath.Join(c.dir, name)
		if filesystem.RequireFile(filepath.Join(path, "plugin.yaml")) == nil {
			list = append(list, Plugin{Name: name, Path: path})
		}
	}
	return list, nil
}

func copyPlugin(source, dest string) error {
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == source {
			return nil
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if d.IsDir() {
			return os.Mkdir(target, 0700)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("expected a regular plugin file: %s", path)
		}
		return filesystem.CopyNew(path, target)
	})
}

func LockPlugins() (*os.File, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(path), "plugins")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("cannot lock plugin directory. Retry after other changes finish: %w", err)
	}
	return lock, nil
}

func ChangePlugin(action, arg string, disabled bool) (Plugin, bool, error) {
	var p Plugin
	var source string
	if action == "add" {
		abs, err := filepath.Abs(arg)
		if err != nil {
			return p, false, err
		}
		source, err = filepath.EvalSymlinks(abs)
		if err != nil {
			return p, false, err
		}
		m, _, err := readManifest(source, "")
		if err != nil {
			return p, false, err
		}
		arg = m.Name
	}
	if strings.EqualFold(arg, "git") {
		return p, false, errors.New("Git is built in. Use enableBuiltinPlugins in stowaway.yaml to control it.")
	}
	if !validPluginName(arg) {
		return p, false, fmt.Errorf("invalid plugin name %q. Run stowaway plugin to see installed names.", arg)
	}
	lock, err := LockPlugins()
	if err != nil {
		return p, false, err
	}
	defer lock.Close()
	c, err := loadCatalog()
	if err != nil {
		return p, false, err
	}
	p = Plugin{Name: arg, Path: filepath.Join(c.dir, arg)}
	info, err := filesystem.Entry(p.Path)
	if err != nil {
		return p, false, err
	}
	installed := info != nil
	active := slices.Index(c.Plugins, arg)
	if installed {
		if !info.IsDir() {
			return p, false, fmt.Errorf("another entry occupies %s", p.Path)
		}
		if action == "add" || action == "remove" {
			if _, _, err = readManifest(p.Path, arg); err != nil {
				return p, false, err
			}
		}
	} else if action != "add" && !(action == "disable" && active >= 0) {
		return p, false, fmt.Errorf("plugin %q is not installed. Run stowaway plugin to see installed names.", arg)
	}
	p.Enabled = active >= 0
	switch action {
	case "add":
		if installed && disabled {
			return p, false, fmt.Errorf("--disabled is for new installs. Run stowaway plugin disable %s instead.", arg)
		}
		if !installed {
			p.Enabled = !disabled
		}
	case "enable":
		if err = validatePlugin(p.Path, arg); err != nil {
			return p, false, err
		}
		p.Enabled = true
	case "disable", "remove":
		p.Enabled = false
	default:
		return p, false, errors.New("unknown plugin operation")
	}
	names := slices.Clone(c.Plugins)
	if p.Enabled && active < 0 {
		names = append(names, arg)
	}
	if !p.Enabled && active >= 0 {
		names = slices.Delete(names, active, active+1)
	}
	data := c.raw
	if data == nil && p.Enabled {
		data = []byte(defaultConfig)
	}
	updated, err := editPlugins(data, c.Plugins, names)
	if err != nil {
		return p, false, err
	}
	switch action {
	case "add":
		err = c.install(source, p, installed, updated)
	case "remove":
		if err = p.requireUnregistered(); err != nil {
			return p, false, err
		}
		if err = savePlugins(c.path, c.raw, updated); err == nil {
			err = os.RemoveAll(p.Path)
		}
	default:
		err = savePlugins(c.path, c.raw, updated)
	}
	return p, installed, err
}

func (c *catalog) install(source string, p Plugin, installed bool, updated []byte) error {
	dir, err := filepath.EvalSymlinks(c.dir)
	if err != nil {
		return err
	}
	dest := filepath.Join(dir, p.Name)
	if strings.HasPrefix(dest+"/", source+"/") || strings.HasPrefix(source+"/", dest+"/") || source == "/" {
		return errors.New("choose a plugin source separate from the installed copy")
	}
	stage, err := os.MkdirTemp(dir, ".install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = copyPlugin(source, stage); err != nil {
		return err
	}
	if err = validatePlugin(stage, p.Name); err != nil {
		return err
	}
	command, err := (Plugin{Path: stage}).WorktreeCommand()
	if err != nil {
		return err
	}
	if installed {
		if command == "" {
			if err = p.requireUnregistered(); err != nil {
				return err
			}
		}
		// Updating never changes the enabled list or the plugin's position.
		return filesystem.Exchange(stage, dest)
	}
	if err = os.Rename(stage, dest); err != nil {
		return err
	}
	if err = savePlugins(c.path, c.raw, updated); err != nil {
		return errors.Join(err, os.Rename(dest, stage))
	}
	return nil
}
