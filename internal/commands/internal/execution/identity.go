package execution

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"stowaway/internal/commands/internal/answers"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/storage"
	"stowaway/internal/worktree"
)

// Inspect may register a new clone or origin, but never merge user data.
// Read-only checkouts and busy stores can still serve unambiguous reads.
func Inspect(rules bool) (*worktree.Tree, error) {
	p, err := worktree.Load(rules, worktree.Inspect)
	if err != nil {
		return nil, err
	}
	uuid, origin, common, err := p.GitIdentity(false)
	if err != nil {
		return nil, err
	}
	if common == "" {
		return p, nil
	}
	if p.Storage.MergeNeeded() {
		return nil, mergeRequired
	}
	if p.Storage.KnownGit(uuid, origin) {
		return p, nil
	}
	lock, err := p.Storage.Lock()
	if err == nil {
		defer lock.Close()
		err = commitIdentity(p, false)
	}
	if err != nil && !errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EROFS) && !errors.Is(err, storage.ErrBusy) {
		return nil, err
	}
	return p, nil
}

var mergeRequired = errors.New("Project merge required. Preview with stowaway --dry-run, then run stowaway")

func commitIdentity(p *worktree.Tree, merge bool) error {
	if err := p.Storage.Reload(); err != nil {
		return err
	}
	uuid, origin, common, err := p.GitIdentity(false)
	if err != nil || common == "" {
		return err
	}
	if !p.Storage.KnownGit(uuid, origin) {
		if err := p.RefreshGitIdentity(); err != nil {
			return err
		}
		uuid, origin, common, err = p.GitIdentity(false)
		if err != nil {
			return err
		}
	}
	if err = p.Storage.ResolveGit(uuid, origin, common); err != nil {
		return err
	}
	if !merge && p.Storage.MergeNeeded() {
		return mergeRequired
	}
	if uuid == "" {
		uuid, _, _, err = p.GitIdentity(true)
		if err != nil {
			if !merge {
				return nil
			}
			return err
		}
		if err = p.Storage.ResolveGit(uuid, origin, common); err != nil {
			return err
		}
		if !merge && p.Storage.MergeNeeded() {
			return mergeRequired
		}
	}
	p.Project = p.Storage.ProjectID()
	if err := answers.MigrateGitAnswer(p.GitCommonDir(), uuid); err != nil {
		return fmt.Errorf("migrate Git integration answer: %w", err)
	}
	err = p.Storage.CommitGit(uuid, origin)
	p.Project = p.Storage.ProjectID()
	return err
}

func PreviewMerge(p *worktree.Tree, opts Options) {
	if !opts.DryRun || !p.Storage.MergeNeeded() {
		return
	}
	if opts.JSON {
		opts.Report.ProjectMerge = true
	} else {
		output.Detail("Would merge Git projects across all stores")
	}
}
