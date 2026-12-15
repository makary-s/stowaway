package execution

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"stowaway/internal/project"
)

var ErrStale = errors.New("A file changed. Compare the versions again before replacing either one.")

// Previewing an external import must not read its contents. Bind consent
// to the exact link text and its resolved destination instead.
func ImportVersion(link, source string) string {
	return fmt.Sprintf("import:%x", sha256.Sum256([]byte(link+"\x00"+source)))
}

func DirectoryVersion(work, source, link, snap, localVersion, sharedVersion string) string {
	return fmt.Sprintf("tree:%x", sha256.Sum256([]byte(work+"\x00"+source+"\x00"+link+"\x00"+snap+"\x00"+localVersion+"\x00"+sharedVersion)))
}

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p Problem) Error() string { return p.Message }

func ProblemFor(err error) *Problem {
	if err == nil {
		return nil
	}
	var problem Problem
	if errors.As(err, &problem) {
		return &problem
	}
	code := "operation_failed"
	switch {
	case errors.Is(err, project.ErrDirectoryNotIgnored), errors.Is(err, project.ErrLinkNotIgnored):
		code = "not_ignored"
	case project.IsTracked(err):
		code = "tracked"
	case errors.Is(err, project.ErrOutside):
		code = "outside_project"
	case errors.Is(err, ErrStale):
		code = "stale_version"
	case errors.Is(err, os.ErrPermission):
		code = "permission_denied"
	case errors.Is(err, os.ErrNotExist):
		code = "not_found"
	case errors.Is(err, os.ErrExist):
		code = "path_occupied"
	}
	return &Problem{code, err.Error()}
}

type Result struct {
	IgnoreBypassed bool     `json:"ignoreBypassed,omitempty"`
	Path           string   `json:"path"`
	Result         string   `json:"result"`
	Action         string   `json:"action,omitempty"`
	Error          *Problem `json:"error,omitempty"`
}

type IntegrationResult struct {
	Name   string   `json:"name"`
	Result string   `json:"result"`
	Error  *Problem `json:"error,omitempty"`
}

type Report struct {
	ProjectMerge  bool                `json:"projectMerge,omitempty"`
	Integrations  []IntegrationResult `json:"integrations,omitempty"`
	SchemaVersion int                 `json:"schemaVersion"`
	DryRun        bool                `json:"dryRun"`
	Results       []Result            `json:"results"`
	Error         *Problem            `json:"error,omitempty"`
}

func (r *Report) Failure(path string, err error) {
	r.Results = append(r.Results, Result{Path: path, Result: "failed", Error: ProblemFor(err)})
}

func (r *Report) Success(path, action string, unchanged, ignoreBypassed bool) {
	outcome := "changed"
	if unchanged {
		outcome = "unchanged"
	} else if r.DryRun {
		outcome = "planned"
	}
	r.Results = append(r.Results, Result{Path: path, Result: outcome, Action: action, IgnoreBypassed: ignoreBypassed})
}

func WriteJSON(value any) error { return json.NewEncoder(os.Stdout).Encode(value) }
