package execution

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func Path(root, arg string) (string, error) {
	if arg == "" {
		return "", errors.New("Expected a file path.")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", err
	}
	path := filepath.Clean(arg)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	local, err := filepath.Rel(cwd, path)
	if err != nil || local == "." || !filepath.IsLocal(local) {
		return "", errors.New("Choose a file under the current directory or retry from the file’s directory.")
	}
	key, err := filepath.Rel(root, path)
	if err != nil || key == "." || !filepath.IsLocal(key) {
		return "", errors.New("Expected a file inside the project.")
	}
	return key, nil
}

// A bare word in the first position is reserved for commands.
func ExplicitPath(value string) bool {
	return strings.ContainsAny(value, "./*?[")
}
