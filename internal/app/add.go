package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

type addPlan struct{ key, display, work, snap, source, link, action string }

func (p *project) inspectAdd(store, key string) (addPlan, error) {
	plan := addPlan{key: key, display: scopedPath(p.scope, key), action: "create"}
	ok, err := p.ignored(key)
	if err != nil {
		return plan, err
	}
	if !ok {
		return plan, errors.New("outside the ignore rules")
	}
	plan.work, err = checkedPath(p.root, key, false)
	if err != nil {
		return plan, err
	}
	plan.snap, err = snapshotPath(p, store, key, false)
	if err != nil {
		return plan, err
	}
	plan.source = plan.work
	local, err := os.Lstat(plan.work)
	if err != nil {
		return plan, err
	}
	if local.Mode()&os.ModeSymlink != 0 {
		owner, err := p.linkedStore(key)
		if err != nil {
			return plan, err
		}
		if owner == store {
			plan.action = "linked"
			return plan, requireFile(plan.snap)
		}
		plan.link, err = os.Readlink(plan.work)
		if err != nil {
			return plan, err
		}
		plan.source, err = filepath.EvalSymlinks(plan.work)
		if err != nil {
			return plan, fmt.Errorf("cannot resolve link to %s: %w", plan.link, err)
		}
	}
	if err = requireFile(plan.source); err != nil {
		return plan, err
	}
	if err = unix.Access(plan.source, unix.R_OK); err != nil {
		return plan, err
	}
	if info, err := entry(plan.snap); err != nil {
		return plan, err
	} else if info != nil {
		same, err := identical(plan.source, plan.snap)
		if err != nil {
			return plan, err
		}
		plan.action = "overwrite"
		if same {
			plan.action = "preserve"
		}
	}
	return plan, nil
}

// An import must not replace its own source, even via another selected link.
func (a addPlan) checkChain(replaced map[string]bool) error {
	path, link := a.work, a.link
	for depth := 0; link != ""; depth++ {
		if depth >= 64 {
			return fmt.Errorf("too many links: %s", path)
		}
		if !filepath.IsAbs(link) {
			link = filepath.Dir(path) + "/" + link
		}
		dir, base := filepath.Split(link)
		parent, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		path = filepath.Join(parent, base)
		if replaced[path] {
			return fmt.Errorf("symlink source would also be replaced: %s", path)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			break
		}
		link, err = os.Readlink(path)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a addPlan) matches(candidate, snap string) bool {
	if a.link != "" {
		if !pointsTo(candidate, a.link) {
			return false
		}
		// A displaced relative link still belongs to the original parent.
		target := a.link
		if !filepath.IsAbs(target) {
			target = filepath.Dir(a.work) + "/" + target
		}
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil || resolved != a.source {
			return false
		}
		candidate = resolved
	}
	same, err := identical(candidate, snap)
	return err == nil && same
}

func (a addPlan) connect() error {
	if !a.matches(a.work, a.snap) {
		return fmt.Errorf("working file changed: %s", a.work)
	}
	return installLink(a.work, a.snap, func(path string) bool { return a.matches(path, a.snap) })
}

func (a addPlan) publish(p *project, store string) error {
	if _, err := snapshotPath(p, store, a.key, true); err != nil {
		return err
	}
	root, err := p.storeDir(store)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, ".stowaway-copy-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	staged := filepath.Join(dir, "snapshot")
	defer os.Remove(staged)
	if err = copyNew(a.source, staged); err != nil {
		return err
	}
	if !a.matches(a.work, staged) {
		return fmt.Errorf("working path changed: %s", a.work)
	}
	published, err := os.Lstat(staged)
	if err != nil {
		return err
	}
	backup := filepath.Join(dir, "previous")
	overwrite := a.action == "overwrite"
	if overwrite {
		if err = requireFile(a.snap); err != nil {
			return err
		}
		if err = os.Link(a.snap, backup); err != nil {
			return err
		}
		if err = os.Rename(staged, a.snap); err != nil {
			os.Remove(backup)
			return err
		}
	} else if err = os.Link(staged, a.snap); err != nil {
		return err
	}
	if err = a.connect(); err != nil && !pointsTo(a.work, a.snap) {
		// A different working copy may have edited the new snapshot during installation.
		current, e := os.Lstat(a.snap)
		if e != nil || !os.SameFile(current, published) || current.Size() != published.Size() || !current.ModTime().Equal(published.ModTime()) {
			if overwrite {
				return fmt.Errorf("%w, previous snapshot retained at %s", err, backup)
			}
			return err
		}
		if overwrite {
			return errors.Join(err, os.Rename(backup, a.snap))
		}
		return errors.Join(err, os.Remove(a.snap))
	}
	if overwrite {
		err = errors.Join(err, os.Remove(backup))
	}
	return err
}

func (a addPlan) apply(p *project, store string, replaced map[string]bool) error {
	current, err := p.inspectAdd(store, a.key)
	if err != nil {
		return err
	}
	if current != a {
		return fmt.Errorf("add plan changed during execution: %s, run add again", a.work)
	}
	if err = current.checkChain(replaced); err != nil {
		return err
	}
	switch a.action {
	case "linked":
	case "preserve":
		err = a.connect()
	default:
		err = a.publish(p, store)
	}
	if err != nil {
		return err
	}
	if err = p.markRemoved(store, a.key, false); err != nil {
		return err
	}
	return p.markDetached(a.key, false, "")
}

func addFiles(p *project, keys []string, selected string, force bool, problems []string, stop func() bool) (int, error) {
	store, err := fileStore(p, "add", selected)
	if err != nil {
		return 2, err
	}
	var plans, conflicts []addPlan
	replaced := map[string]bool{}
	for _, key := range keys {
		if stop() {
			break
		}
		a, err := p.inspectAdd(store, key)
		if err != nil {
			problems = append(problems, a.display+": "+err.Error())
			continue
		}
		plans = append(plans, a)
		if a.action != "linked" {
			replaced[a.work] = true
		}
		if a.action == "overwrite" {
			replaced[a.snap] = true
		}
	}
	for _, a := range plans {
		if stop() {
			break
		}
		if err := a.checkChain(replaced); err != nil {
			problems = append(problems, a.display+": "+err.Error())
			continue
		}
		if a.link != "" || a.action == "overwrite" {
			conflicts = append(conflicts, a)
		}
	}
	if !stop() && (len(problems) > 0 || (!force && len(conflicts) > 0)) {
		return reportAdd(problems, conflicts)
	}
	var added, linked []string
	for _, a := range plans {
		if stop() {
			break
		}
		changed := a.action != "linked" || p.removed(store, a.key) || p.detached(a.key)
		if err = a.apply(p, store, replaced); err != nil {
			break
		}
		if changed {
			added = append(added, a.display)
		} else {
			linked = append(linked, a.display)
		}
	}
	if terminal(os.Stdout) {
		if len(added) == 0 {
			say("Added: 0")
		} else {
			printGroup("Added to "+store, added, false)
		}
		writeGroup(os.Stdout, "Already linked", linked, neutralMarker)
	} else {
		say(fmt.Sprintf("Added: %d", len(added)))
		for _, s := range added {
			say("  " + s)
		}
		if len(linked) > 0 {
			say(fmt.Sprintf("Already linked: %d", len(linked)))
		}
		for _, s := range linked {
			say("  " + s)
		}
	}
	if stop() {
		warn("Interrupted. Run add again to continue.")
	}
	if err != nil {
		return 2, err
	}
	return 0, nil
}

func reportAdd(problems []string, conflicts []addPlan) (int, error) {
	fail("Nothing added.")
	if len(problems) > 0 {
		warn("\nBlocked even with --force:")
		for _, msg := range problems {
			warn("  " + msg)
		}
	}
	if len(conflicts) == 0 {
		return 2, nil
	}
	if len(problems) > 0 {
		warn("\nAfter resolving the blockers, --force would:")
	} else {
		warn("\nWith --force:")
	}
	hasLinks, overwrite := false, false
	for _, group := range []struct{ action, title string }{{"overwrite", "Overwrite existing snapshots"}, {"create", "Create snapshots"}, {"preserve", "Reuse identical snapshots"}} {
		var items []addPlan
		for _, a := range conflicts {
			if a.action == group.action {
				items = append(items, a)
			}
		}
		if len(items) == 0 {
			continue
		}
		warn(fmt.Sprintf("\n%s (%d)", group.title, len(items)))
		if group.action == "overwrite" {
			overwrite = true
			warn("  Other linked working copies will see the new contents.")
		}
		base := strings.TrimSuffix(items[0].link, items[0].display)
		shared := filepath.IsAbs(base) && strings.HasSuffix(base, "/")
		for _, a := range items {
			shared = shared && a.link == base+a.display
		}
		for _, a := range items {
			warn("  " + a.display)
			if a.link != "" {
				hasLinks = true
				if !shared {
					warn("    From  " + shortPath(a.link))
				}
			}
		}
		if shared {
			warn("  From  " + shortPath(base))
		}
	}
	first := conflicts[0]
	warn("  To    " + shortPath(strings.TrimSuffix(first.snap, first.display)))
	if hasLinks {
		warn("\nWorking links will point to the snapshots. External source files stay in place.")
	}
	if !overwrite && len(problems) == 0 {
		warn("No snapshots will be overwritten.")
	}
	return 2, nil
}
