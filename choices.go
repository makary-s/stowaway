package main

import (
	"fmt"
	"stowaway/internal/core"
)

// Keep the two choices equally prominent, including after a rejected write.
func versionChoice(q core.Request, r core.Result) bool {
	option := func(verb, why string) {
		fmt.Println("  " + style(command(q, verb, display(r)), "36"))
		fmt.Println("    " + why)
	}
	compare := func() {
		fmt.Println("\nCompare versions")
		option("diff", "Review differences privately. Output can include secrets.")
	}
	switch {
	case r.Status == "obsolete":
		fmt.Println("This link points into a previous or different store. Verify its origin before replacing it.")
	case r.External:
		switch r.LinkContent {
		case "":
			option("status", "Inspect this exact path before reconnecting.")
		case "not compared":
			fmt.Println("Only active links to regular files can reconnect this way. The external link was kept.")
		case "identical":
			option("pull", "Reconnect here. Content and permissions already match.")
		case "different":
			compare()
			fmt.Println("\nChoose a version")
			option("push --use-local", "Publish the external file and its permissions to every active link.")
			option("restore", "Use the shared version in this worktree.")
			fmt.Println("\nBoth reconnect this link and leave the external file untouched.")
		default:
			option("restore", "Reconnect to the shared version without reading the external file.")
		}
	case r.Status == "conflict" && !r.IsLive():
		compare()
		fmt.Println("\nChoose a version")
		option("push --use-local", "Replace the shared version with your local edits and try delivery.")
		option("restore", "Discard local edits and use the shared version.")
	case r.Status == "paused" && r.IsLive() && r.ContentState != "" && r.ContentState != "clean" && r.ContentState != "missing":
		compare()
		fmt.Println("\nChoose a version")
		option("link resume --use-local", "Replace live content for everyone and reconnect.")
		option("link resume --use-shared", "Discard your edits and reconnect to the live version.")
	default:
		return false
	}
	return true
}
