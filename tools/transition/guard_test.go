package main

import (
	"crypto/sha256"
	"fmt"
	"stowaway/internal/core"
	"testing"
)

func TestRequireMatchingArcRepository(t *testing.T) {
	for _, name := range []string{"arcadia", "other"} {
		p := core.Project{MountID: "mount", ID: fmt.Sprintf("arc-%x", sha256.Sum256([]byte(name)))}
		if (verifyProject(p, "", "arcadia") == nil) != (name == "arcadia") {
			t.Fatal(name)
		}
	}
}
