package core

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

type WorktreeStatus struct {
	Root      string
	Directory string
	Current   bool
	Setting
	Rows    []Result
	Problem string
}

// A local hint uses only the cache. Discovery and probing peers require -w.
func HasOtherWorktrees(p Project) bool {
	known, _ := Known(p.ID)
	return slices.ContainsFunc(known, func(c Candidate) bool { return c.Root != "" && c.Root != p.Root })
}

func Worktrees(cwd string, q Request) ([]WorktreeStatus, error) {
	if q.Verb != "status" || q.Editor {
		return nil, errors.New("--worktrees requires status")
	}
	p, err := Discover(cwd, false)
	if err != nil {
		return nil, err
	}
	rows, err := Run(cwd, q)
	if err != nil {
		return nil, err
	}
	local := WorktreeStatus{Root: p.Root, Directory: filepath.Join(p.Root, p.Scope), Current: true, Rows: rows}
	if local.Setting, err = Effective(p); err != nil {
		local.Problem = err.Error()
	}
	out := []WorktreeStatus{local}
	known, err := Known(p.ID)
	if err != nil {
		return append(out, WorktreeStatus{Problem: "worktree cache unavailable: " + err.Error()}), nil
	}
	peers := slices.DeleteFunc(known, func(c Candidate) bool { return c.Root == p.Root })
	slices.SortFunc(peers, func(a, b Candidate) int { return strings.Compare(a.Root, b.Root) })
	// Keep display order stable without launching one resolver per cached address at once.
	out = append(out, make([]WorktreeStatus, len(peers))...)
	workers := min(4, len(peers))
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Go(func() {
			for j := i; j < len(peers); j += workers {
				out[j+1] = peerStatus(p, peers[j], q)
			}
		})
	}
	group.Wait()
	return out, nil
}

func peerStatus(current Project, c Candidate, q Request) WorktreeStatus {
	report := WorktreeStatus{Root: c.Root, Problem: c.Problem}
	if c.Root != "" {
		report.Directory = filepath.Join(c.Root, current.Scope)
	}
	if c.Problem != "" {
		return report
	}
	cwd := report.Directory
	// A stale address or symlinked subtree must not redirect a comparison.
	fd, err := openDir(cwd, false)
	if err != nil {
		report.Problem = "worktree or subtree unavailable"
		return report
	}
	defer unix.Close(fd)
	peer, err := Discover(cwd, false)
	if err != nil || peer.Root != c.Root || peer.Scope != current.Scope || peer.ID != current.ID {
		report.Problem = "unavailable or unverified project"
		return report
	}
	verified := func() bool {
		id, e := identifier(peer.State, "id", false)
		return e == nil && id == c.ID
	}
	if !verified() {
		report.Problem = "unverified worktree identity"
		return report
	}
	mode, err := Effective(peer)
	if err != nil {
		report.Problem = err.Error()
		return report
	}
	// Do not register an address, initialize state or trigger delivery on a read.
	rows, err := Run(cwd, q)
	if err != nil {
		report.Problem = err.Error()
		return report
	}
	if sameDirectory(fd, cwd) != nil || peer.Revalidate() != nil || !verified() {
		report.Problem = "worktree changed during comparison"
		return report
	}
	report.Setting = mode
	report.Rows = rows
	return report
}
