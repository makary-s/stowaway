package integrations

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"stowaway/internal/commands/internal/output"
)

const extensionID = "makary-s.stowaway"

func manualInstallHint(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	url := releasesURL
	if tag, err := latestExtension(ctx); err == nil {
		url = extensionAssets(tag) + vsix
	}
	return fmt.Errorf(`Automatic installation requires 'code' on your PATH.

To install manually in VS Code or a compatible editor:
1. Download %s from the latest stable VS Code release:
   %s
2. Open the Command Palette in your editor.
3. Run "Extensions: Install from VSIX..." and select the downloaded file.`, vsix, url)
}

func invoke(ctx context.Context, code string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, code, args...).CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("VS Code could not complete %s. Check that 'code --version' works.\n%s", args[0], detail)
	}
	return string(out), nil
}

func installed(ctx context.Context, code string) (string, error) {
	list, err := invoke(ctx, code, "--list-extensions", "--show-versions")
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(list, "\n") {
		name, version, ok := strings.Cut(strings.TrimSpace(line), "@")
		if ok && strings.EqualFold(name, extensionID) {
			return version, nil
		}
	}
	return "", nil
}

func vscodeStatus(ctx context.Context) (availability, string, error) {
	code, err := exec.LookPath("code")
	if err != nil {
		return unavailable, "Manual installation available", nil
	}
	version, err := installed(ctx, code)
	if err != nil {
		return unavailable, "", err
	}
	if version == "" {
		return available, "Not installed", nil
	}
	return present, "Installed · " + version, nil
}

func changeVSCode(ctx context.Context, install bool) error {
	code, err := exec.LookPath("code")
	if err != nil {
		if install {
			return manualInstallHint(ctx)
		}
		return errors.New("VS Code's 'code' command is not on PATH. Open the Command Palette in VS Code, run Shell Command: Install 'code' command in PATH, then reopen your terminal.")
	}
	title, want := "Removed Stowaway from VS Code", ""
	if install {
		want, err = installVSIX(ctx, code)
		title = "Installed Stowaway for VS Code · " + want
	} else {
		var version string
		version, err = installed(ctx, code)
		if err == nil && version == "" {
			output.Result("Stowaway is not installed in VS Code", output.NeutralMarker)
			return nil
		}
		if err == nil {
			_, err = invoke(ctx, code, "--uninstall-extension", extensionID)
		}
	}
	if err != nil {
		return err
	}
	version, err := installed(ctx, code)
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
