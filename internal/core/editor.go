package core

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"unicode/utf8"
)

type EditorResult struct {
	Available  []string `json:"actions"`
	Different  bool     `json:"different,omitempty"`
	SharedMode string   `json:"sharedMode,omitempty"`
	LocalMode  string   `json:"localMode,omitempty"`
	Relative   string   `json:"relative"`
	Token      string   `json:"token,omitempty"`
	Live       bool     `json:"live"`
	Directory  bool     `json:"directory"`
	SharedText *string  `json:"sharedText,omitempty"`
	LocalText  *string  `json:"localText,omitempty"`
}

// Use the snapshots that drive the operation. A separate status call could
// validate a different version from the one selected for replacement.
func (s session) review(r *Result, gen, live string, state, local, shared Snapshot) error {
	if !s.Editor && s.Expect == "" {
		return nil
	}
	fields := []string{s.ID, s.Root, s.MountID, s.wt, s.data, s.store, r.Path, gen, live, state.Hash, local.Hash, shared.Hash}
	if gen == "" {
		// First add can create both a Git project ID and a store UUID. Bind
		// to the identity seen before initialization and the selected store name.
		fields = []string{s.initialID, s.Root, s.State, s.MountID, s.wt, r.Store, r.Path, state.Hash, local.Hash}
	}
	token := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q", fields))))
	if s.Expect != "" && s.Expect != token {
		return errors.New("selection changed since review; refresh and compare again")
	}
	if !s.Editor {
		return nil
	}
	r.EditorResult = &EditorResult{Available: r.Actions(), Token: token, Live: live != "", Directory: shared.Tree != nil || local.Tree != nil}
	if s.Verb != "diff" {
		return nil
	}
	if r.Status == "linked" {
		local = shared
	}
	r.Different = shared.Hash != local.Hash
	if r.Directory {
		r.Diff = TreeDiff(shared, local)
	} else if utf8.Valid(shared.Data) && utf8.Valid(local.Data) && bytes.IndexByte(shared.Data, 0) < 0 && bytes.IndexByte(local.Data, 0) < 0 {
		a, b := string(shared.Data), string(local.Data)
		r.SharedText, r.LocalText = &a, &b
		if shared.Hash != "" && local.Hash != "" && local.Link == "" && shared.Mode != local.Mode {
			r.SharedMode = fmt.Sprintf("%04o", shared.Mode.Perm())
			r.LocalMode = fmt.Sprintf("%04o", local.Mode.Perm())
		}
	}
	return nil
}
