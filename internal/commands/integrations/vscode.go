package integrations

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"stowaway/editors"
	"stowaway/internal/commands/internal/output"
)

const missingCode = "VS Code's 'code' command is not on PATH. Open the Command Palette in VS Code, run Shell Command: Install 'code' command in PATH, then reopen your terminal."

func invoke(code string, args ...string) (string, error) {
	out, err := exec.Command(code, args...).CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("VS Code could not complete %s. Check that 'code --version' works.\n%s", args[0], detail)
	}
	return string(out), nil
}

func installed(code, id string) (string, error) {
	list, err := invoke(code, "--list-extensions", "--show-versions")
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(list, "\n") {
		name, version, ok := strings.Cut(strings.TrimSpace(line), "@")
		if ok && strings.EqualFold(name, id) {
			return version, nil
		}
	}
	return "", nil
}

func vscodeStatus() (string, output.GroupMarker, error) {
	code, err := exec.LookPath("code")
	if err != nil {
		return "Command 'code' not found", output.NeutralMarker, nil
	}
	ext, err := editors.VSCode()
	if err != nil {
		return "", output.IssueMarker, err
	}
	version, err := installed(code, ext.ID())
	if err != nil {
		return "", output.IssueMarker, err
	}
	if version == "" {
		return "Available · " + ext.Version, output.NeutralMarker, nil
	}
	if version != ext.Version {
		return "Installed · " + version + " · Bundled " + ext.Version, output.NeutralMarker, nil
	}
	return "Installed · " + version, output.SuccessMarker, nil
}

func changeVSCode(install bool) error {
	code, err := exec.LookPath("code")
	if err != nil {
		return errors.New(missingCode)
	}
	ext, err := editors.VSCode()
	if err != nil {
		return err
	}
	title, want := "Removed Stowaway from VS Code", ""
	if install {
		title, want = "Installed Stowaway for VS Code · "+ext.Version, ext.Version
		err = installVSIX(code, ext)
	} else {
		var version string
		version, err = installed(code, ext.ID())
		if err == nil && version == "" {
			output.Result("Stowaway is not installed in VS Code", output.NeutralMarker)
			return nil
		}
		if err == nil {
			_, err = invoke(code, "--uninstall-extension", ext.ID())
		}
	}
	if err != nil {
		return err
	}
	version, err := installed(code, ext.ID())
	if err != nil {
		return err
	}
	if version != want {
		return errors.New("VS Code did not confirm the change. Check the Extensions view and run stowaway integrations.")
	}
	output.Result(title, output.SuccessMarker)
	output.Hint("If VS Code is open, run Developer: Reload Window.")
	return nil
}

func installVSIX(code string, ext editors.Extension) error {
	f, err := os.CreateTemp("", "stowaway-*.vsix")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = ext.WriteVSIX(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	_, err = invoke(code, "--install-extension", f.Name(), "--force")
	return err
}
