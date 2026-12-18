package core

// Actions lists operations for a reviewed item. Writes still validate the
// current state, including the review token when invoked by the editor.
func (r Result) Actions() []string {
	if r.Error != "" {
		return nil
	}
	switch r.Status {
	case "unmanaged":
		if r.LocalExists {
			return []string{"add"}
		}
	case "clean":
		if r.IsLive() {
			return []string{"pull"}
		}
		return []string{"push", "on", "forget"}
	case "modified":
		if r.IsLive() {
			return []string{"compare", "restore"}
		}
		return []string{"compare", "push", "restore"}
	case "outdated":
		return []string{"compare", "pull"}
	case "conflict", "private":
		return []string{"compare", "restore"}
	case "missing", "broken":
		return []string{"pull"}
	case "linked":
		return []string{"pause", "off", "forget"}
	case "paused":
		return []string{"compare", "resume"}
	}
	return nil
}
