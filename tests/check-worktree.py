"""Native creation events and ownership boundaries in disposable working copies."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    tools = base / "bin"
    tools.mkdir()
    (tools / "stowaway").symlink_to(binary)
    if os.environ.get("STOWAWAY_TEST_GIT"):
        (tools / "git").symlink_to(os.environ["STOWAWAY_TEST_GIT"])
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config dir"),
               XDG_DATA_HOME=str(base / "data"), PATH=f"{tools}:/usr/bin:/bin", GIT_CONFIG_NOSYSTEM="1")
    cfg = base / "config dir/stowaway/stowaway.yaml"
    repo = base / "main"
    repo.mkdir()

    def run(*args, cwd=repo, code=0, stderr_only=False, **extra):
        result = subprocess.run(args, cwd=cwd, env={**env, **extra}, capture_output=True, text=True, timeout=30)
        assert result.returncode == code, (args, result)
        if stderr_only:
            assert not result.stdout and result.stderr, result
        return result.stdout + result.stderr

    def integration(action, name="git", **options):
        return run(binary, "integrations", action, name + ".worktree", **options)

    run("git", "init", "-q")
    (repo / ".gitignore").write_text(".env\n.shared\n")
    run("git", "add", ".gitignore")
    run("git", "-c", "user.email=fixture@example.invalid", "-c", "user.name=Fixture", "commit", "-qm", "initial")
    (repo / ".env").write_text("private value")
    (repo / ".shared").mkdir()
    (repo / ".shared/key").write_text("value")
    run(binary, ".env", ".shared")
    sibling = base / "new copy"
    hook = repo / ".git/hooks/post-checkout"
    hook.parent.mkdir(exist_ok=True)
    foreign = '#!/bin/sh\necho called >> "$HOME/foreign"\n'
    hook.write_text(foreign)
    hook.chmod(0o755)
    named = subprocess.run(["git", "hook", "list", "post-checkout"], cwd=repo,
                           env=env, capture_output=True).returncode == 0
    if not named:
        assert 'worktree-hook git' in integration("install", code=2)
        assert hook.read_text() == foreign
        hook.unlink()
        run("git", "config", "core.hooksPath", ".custom")
        assert "core.hooksPath" in integration("install", code=2)
        assert not hook.exists()
        run("git", "config", "--unset", "core.hooksPath")

    integration("install")
    (repo / "sub").mkdir()
    integration("install", cwd=repo / "sub")
    assert not run("git", "worktree", "add", "-q", "-b", "feature", sibling)
    assert (sibling / ".env").samefile(repo / ".env")
    assert (sibling / ".shared").is_symlink() and (sibling / ".shared/key").read_text() == "value"
    if named:
        assert hook.read_text() == foreign and (base / "foreign").read_text() == "called\n"
    run(binary, "drop", ".env", cwd=sibling)
    run("git", "switch", "-q", "--detach", cwd=sibling)
    assert not (sibling / ".env").exists()
    event = (binary, "worktree-hook", "git", "0" * 64, "1" * 64, "1")
    run(binary, "storage", "clone", "default", "experiment")
    run(binary, "storage", "set-default", "experiment")
    fresh = base / "experiment"
    assert not run("git", "worktree", "add", "-q", "--detach", fresh)
    assert (fresh / ".env").is_symlink() and not (fresh / ".env").samefile(repo / ".env")
    # Existing links take precedence over the new default.
    assert not run(*event, cwd=sibling)
    assert (sibling / ".env").samefile(repo / ".env")
    inode = (sibling / ".env").lstat().st_ino
    assert not run(*event, cwd=sibling)
    assert (sibling / ".env").lstat().st_ino == inode
    (sibling / ".env").unlink()
    (sibling / ".env").symlink_to((fresh / ".env").resolve())
    warning = run(*event, cwd=sibling, stderr_only=True)
    assert "Several stores" in warning and warning.count("stowaway status") == 1
    assert (sibling / ".env").samefile(fresh / ".env") and (sibling / ".shared").samefile(repo / ".shared")
    run(binary, "storage", "set-default", "default")
    # A null previous HEAD is also sent to a clone. Its main checkout must be skipped.
    run(binary, "drop", ".env")
    assert not run(*event) and not (repo / ".env").exists()
    run(binary)
    (fresh / ".env").unlink()
    (fresh / ".env").write_text("tracked")
    run("git", "add", "-f", ".env", cwd=fresh)
    (fresh / ".env").unlink()
    assert not run(*event, cwd=fresh) and not (fresh / ".env").exists()
    run("git", "restore", "--staged", ".env", cwd=fresh)
    (fresh / ".gitignore").write_text(".shared\n")
    assert not run(*event, cwd=fresh) and not (fresh / ".env").exists()
    (fresh / ".gitignore").write_text(".shared\n.env\n")
    (fresh / ".env").symlink_to("missing")
    assert "broken link" in run(*event, cwd=fresh, stderr_only=True)
    assert os.readlink(fresh / ".env") == "missing"
    run("git", "worktree", "add", "-q", "--no-checkout", "--detach", base / "empty")
    assert not (base / "empty/.env").exists()
    (tools / "stowaway").unlink()
    missing = run("git", "worktree", "add", "-q", "--detach", base / "no-cli", stderr_only=True)
    assert "stowaway" in missing and not (base / "no-cli/.env").exists()
    (tools / "stowaway").symlink_to(binary)

    # A configured command may come from the new branch itself.
    cfg.write_text('ignore:\n  command: ["sh", "-c", \'touch "$HOME/unsafe"\']\n')
    warning = run("git", "worktree", "add", "-q", "--detach", base / "unsafe-branch")
    assert "ignore.command" in warning and "stowaway status" not in warning
    assert not (base / "unsafe").exists() and not (base / "unsafe-branch/.env").exists()
    cfg.write_text("enableBuiltinPlugins: false\n")
    run("git", "worktree", "add", "-q", "--detach", base / "disabled")
    assert not (base / "disabled/.env").exists()
    cfg.write_text("")

    def plugin(name, enabled=True):
        folder = base / name
        folder.mkdir()
        (folder / "plugin.yaml").write_text(json.dumps({
            "name": name, "resolver": ["sh", "-c", 'echo resolve >> "$HOME/log"; printf \'{"id":"test","root":"%s"}\' "$0"'],
            "tracked": ["sh", "-c", 'test "$0" != fail.private'], "ignore": {"files": [".ignore"]},
        }))
        if enabled:
            driver = folder / "integrations/worktree"
            driver.parent.mkdir()
            driver.write_text('''#!/bin/sh
echo "$1" >> "$HOME/log"
case "$1" in
    status) [ -f "$2.registered" ] ;;
    install) touch "$2.registered" ;;
    remove) rm -f "$2.registered" ;;
esac
''')
            driver.chmod(0o755)
        run(binary, "plugin", "add", folder)
        return folder

    source = plugin("team.vcs")
    plugin("alt")
    plugin("plain", False)
    assert not (base / "log").exists()
    listing = run(binary, "integrations", cwd=base)
    assert all(name in listing for name in ("git.worktree", "alt.worktree", "team.vcs.worktree"))
    assert "plain.worktree" not in listing and "resolve" not in (base / "log").read_text()
    assert "Open a Git repository" in listing
    assert "team.vcs.worktree" in run(binary, "integrations", "install", "--help")
    assert "team.vcs.worktree" in run(binary, "integrations", "install", "unknown", code=2)
    assert "does not match" in run("git", "worktree", "add", "-q", "--detach", base / "overlap")
    assert not (base / "overlap/.env").exists()
    integration("remove", cwd=sibling)
    integration("remove")
    if named:
        assert hook.read_text() == foreign
    else:
        assert not hook.exists()

    integration("install", "team.vcs")
    launcher = cfg.parent / "hooks/team.vcs.worktree"
    assert launcher.is_file()
    run(binary, "plugin", "add", source)
    shutil.rmtree(source / "integrations")
    assert "remove team.vcs.worktree" in run(binary, "plugin", "add", source, code=2)
    assert "remove team.vcs.worktree" in run(binary, "plugin", "remove", "team.vcs", code=2)
    (repo / ".ignore").write_text("*.private\n")
    for path in ("a.private", "b.private", "z.private"):
        (repo / path).write_text("original")
        run(binary, path)
    copy = base / "plugin worktree"
    copy.mkdir()
    (copy / ".ignore").write_text("*.private\n")
    (copy / "b.private").write_text("local")
    assert "does not match" in run(launcher, repo, cwd=copy)
    assert not (copy / "a.private").exists()
    run(binary, "plugin", "disable", "team.vcs")
    (base / "log").write_text("")
    assert "Enable" in integration("install", "team.vcs", code=2)
    run(launcher, copy, cwd=copy)
    assert not (base / "log").read_text() and not (copy / "a.private").exists()
    bad = cfg.parent / "plugins/alt/integrations/worktree"
    bad.write_text("#!/bin/sh\necho unavailable >&2\nexit 2\n")
    problem = run(binary, "integrations", cwd=base, code=1)
    assert "unavailable" in problem and "team.vcs.worktree" in problem and not (base / "log").read_text()
    run(binary, "plugin", "disable", "alt")
    run(binary, "plugin", "enable", "team.vcs")
    # Re-enabling appends to the resolver order. The first matching provider wins.
    assert "plain" in run(launcher, copy, cwd=copy)
    run(binary, "plugin", "disable", "plain")
    # Fail one tracking check without losing successful siblings.
    tracked = cfg.parent / "plugins/team.vcs/plugin.yaml"
    tracked.write_text(tracked.read_text().replace("fail.private", "a.private"))
    warning = run(launcher, copy, cwd=copy, stderr_only=True)
    assert "a.private" in warning and "stowaway status" in warning and "original" not in warning, warning
    assert not (copy / "a.private").exists() and (copy / "b.private").read_text() == "local"
    assert (copy / "z.private").samefile(repo / "z.private")
    run(binary, "plugin", "disable", "team.vcs")
    # Losing the launcher leaves a live registration, even while disabled.
    launcher.unlink()
    (base / "log").write_text("")
    run(binary, "plugin", "remove", "team.vcs", code=2)
    run(binary, "plugin", "add", source, code=2)
    assert not (base / "log").read_text()
    integration("remove", "team.vcs")
    assert not Path(str(launcher) + ".registered").exists()
    integration("remove", "team.vcs")
    assert not launcher.exists() and (copy / "z.private").samefile(repo / "z.private")
    run(binary, "plugin", "add", source)
    assert "team.vcs.worktree" not in run(binary, "integrations", cwd=base)
    run(binary, "plugin", "remove", "team.vcs")
    run(binary, "plugin", "remove", "alt")
    assert "alt.worktree" not in run(binary, "integrations", cwd=base)


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
