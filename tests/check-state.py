"""Check shared state across two disposable working copies."""
import json
import os
import shlex
from pathlib import Path
import subprocess
import tempfile

from fixture import environment

ROOT = Path(__file__).resolve().parents[1]
BINARY = Path(os.environ.get("STOWAWAY_BINARY", ROOT / "dist/stowaway")).resolve()


def exercise(base):
    a, b = base / "a", base / "b"
    for work in (a, b):
        work.mkdir(parents=True)
        (work / ".gitignore").write_text("*.local\n")
    # A plugin project ID resembling a temporary directory must survive storage clone.
    env = dict(environment(base, ".stowaway-copy-Case/тест 100%"), HOME=str(base), PATH="/usr/bin:/bin")

    def cli(work, *args, code=0):
        result = subprocess.run([BINARY, *args], cwd=work, capture_output=True,
                                env=env, timeout=20)
        assert result.returncode == code, (args, result)
        assert b"\x1b" not in result.stdout + result.stderr
        if "--quiet" in args and code != 2:
            assert not result.stdout and not result.stderr
        return result.stdout

    # Mixed states share one tree. Only broken or missing files need attention.
    for work in (a, b):
        (work / "services/api").mkdir(parents=True)
    names = ["services/api/" + name + ".local" for name in ("config", "key", "secret")]
    for name in names:
        (a / name).write_text("shared")
    cli(a, *names)
    cli(b, names[0])
    target = base / "external"
    target.write_text("local")
    (b / names[1]).symlink_to(target)
    report = cli(b, "status").decode()
    assert "Files 3 · Need attention 1" in report, report
    issues = cli(b, "status", "--issues")
    assert issues.startswith(b"Issues 1") and b"stowaway services/api/secret.local" in issues
    assert b"key.local" not in issues and b"config.local" not in issues
    assert cli(b, "status", "--issues", names[1]).decode() == "No issues found\n"
    cli(b, "status", "--quiet", code=2)
    cli(b, "status", "--needs-attention", code=2)
    assert report.index("✓ Linked 1   ○ Local 1   ! Missing 1") < report.index("── services/api")
    assert "├── ○ key.local → ~/external" in report and "└── ! secret.local · Missing" in report
    assert b"secret.local" in cli(b, "status", "services/**/*.local", "--type", "missing")
    assert b"Target: ~/external" in cli(b, "status", names[1])
    local = cli(b, "status", "services/", "--type=local")
    assert b"services/api/key.local" in local and b"secret.local" not in local
    assert b"Need attention 0" in local and b"--replace-symlinks" in local and b"stowaway diff services/api/key.local" in local
    cli(b, "status", "--type", "local", "--issues", "--quiet", code=1)
    assert b"No files match" in cli(b, "status", "--type", "broken")
    cli(b, "status", "--type", "typo", code=2)
    preview = cli(b, "init", "--dry-run")
    assert b"--replace-symlinks" in preview
    assert b"+local" in cli(b, "diff", "services/*/key.local")
    assert b"+local" in cli(b, "diff")
    target.unlink()
    cli(b, "status", "--type", "broken", "--issues", "--quiet")
    issues = cli(b, "status", "--type", "missing,broken")
    filtered = cli(b, "status", "services/", "--issues")
    assert filtered.startswith(b"Issues 2") and b"Broken" in filtered and b"Missing" in filtered
    assert b"config.local" not in filtered
    assert cli(b, "status", "--issues", "--type", "missing").startswith(b"Issues 1")
    assert b"Need attention 2" in issues and b"config.local" not in issues
    assert issues == cli(b, "status", "--type", "missing", "--type", "broken")
    cli(b, "--prune")
    assert (b / names[1]).is_symlink()
    target.write_text("external")
    cli(b, "drop", names[2])
    unknown = b / "new.local"
    unknown.write_text("private")
    cli(b, names[1], "--use-local", "--replace-symlinks", "--dry-run")
    assert (a / names[1]).read_text() == "shared" and not (b / names[2]).exists()
    cli(b, "--use-local", code=2)
    assert (b / names[1]).resolve() == target and (a / names[1]).read_text() == "shared"
    cli(b, names[1], "--use-local", "--replace-symlinks")
    assert not (b / names[2]).exists()
    cli(b)
    assert (a / names[1]).read_text() == "external" and (b / names[2]).is_symlink()
    assert not unknown.is_symlink() and b"new.local" not in cli(a, "status")
    cli(b, "drop", names[1], names[2])
    (b / names[1]).symlink_to(target)
    target.write_text("different")
    cli(b, "--use-shared", "services/**/secret.local")
    assert (b / names[2]).is_symlink() and (b / names[1]).resolve() == target
    cli(b, names[1], "--use-shared", "--replace-symlinks", "--dry-run")
    assert (b / names[1]).resolve() == target
    cli(b, "--use-shared", code=2)
    assert (b / names[1]).resolve() == target
    cli(b, names[1], "--use-shared", "--replace-symlinks")
    assert (b / names[1]).resolve() == (a / names[1]).resolve()
    assert target.read_text() == "different" and unknown.read_text() == "private"
    cli(b, "drop", *names)
    cli(a, "drop", "--forget", *names)

    # An unrelated directory is never a store. Renaming the initial store
    # preserves its physical path and frees the name for a new store.
    unrelated = base / "data/stowaway/unregistered"
    unrelated.mkdir(parents=True)
    cli(a, "-s", "unregistered", code=2)
    x, y = a / "a.local", b / "a.local"
    x.write_bytes(b"one\x00two")
    x.chmod(0o600)
    cli(a, x.name)
    cli(b, "status", "--issues", "--quiet")
    cli(b, "init")
    assert x.resolve() == y.resolve() and y.read_bytes() == b"one\x00two"
    cli(b, "status", "--issues", "--quiet", code=1)
    y.write_bytes(b"both")
    cli(b, "drop", "--keep", y.name)
    assert not y.is_symlink() and x.read_bytes() == y.read_bytes() == b"both"
    assert y.stat().st_mode & 0o777 == 0o600
    cli(b, "init")
    assert not y.is_symlink()
    assert b"Local" in cli(b, "status")
    cli(b, "status", "--issues", "--quiet", code=1)
    cli(b, y.name)
    assert y.is_symlink()

    # Choosing the local file publishes a chmod even when the bytes match.
    cli(b, "drop", "--keep", y.name)
    before = json.loads(cli(b, "show", "--shared", "--json", y.name))
    y.chmod(0o700)
    diff = cli(b, "diff", y.name)
    assert b"a.local" in diff and diff.index(b"0600") < diff.index(b"0700")
    assert b"No differences" not in diff
    assert b"stowaway diff" in cli(b, "status", y.name)
    conflict = json.loads(cli(b, "--json", y.name, code=2))
    assert conflict["results"][0]["error"]["code"] == "conflict"
    assert not y.is_symlink() and y.stat().st_mode & 0o777 == 0o700
    cli(b, "--use-local", "--expect", before["version"], y.name, code=2)
    assert not y.is_symlink() and x.stat().st_mode & 0o777 == 0o600
    current = json.loads(cli(b, "show", "--shared", "--json", y.name))
    assert current["sharedMode"] == "0600" and current["localMode"] == "0700"
    cli(b, "--use-local", "--expect", current["version"], y.name)
    assert y.is_symlink() and x.stat().st_mode & 0o777 == 0o700
    cli(b, "drop", "--keep", y.name)
    y.chmod(0o600)
    cli(b, "--use-shared", y.name)
    assert y.is_symlink() and y.stat().st_mode & 0o777 == 0o700

    target = x.resolve()
    cli(a, "storage", "rename", "default", "initial")
    cli(a, "storage", "create", "default")
    listing = cli(a, "storage")
    assert listing == cli(a, "storage", "list")
    assert b"initial (default)" in listing and b"unregistered" not in listing
    assert x.resolve() == target and "Linked · initial".encode() in cli(a, "status", x.name)
    cli(a, "storage", "clone", "initial", "dev")
    cli(b, "storage", "rename", "dev", "renamed")
    cli(b, "storage", "switch", "renamed")
    assert x.resolve() != y.resolve()
    y.write_bytes(b"independent")
    assert x.read_bytes() == b"both"
    assert "Linked · renamed".encode() in cli(b, "status", y.name)
    dev_target = y.resolve()
    cli(b, "drop", "--keep", "--forget", y.name)
    assert not dev_target.exists() and x.read_bytes() == b"both"
    assert not y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "-s", "renamed")
    assert not y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, y.name, "-s", "renamed")
    assert y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "status", "--issues", "--quiet", code=1)

    # A missing store must never be treated as a collection of obsolete links.
    directory = dev_target.parent
    offline = directory.with_name("offline")
    directory.rename(offline)
    try:
        cli(b, "--prune", "-s", "renamed", y.name, code=2)
        assert y.is_symlink()
    finally:
        offline.rename(directory)
    assert y.read_bytes() == b"independent"

    # Forgetting with no local link leaves another worktree's symlink intact.
    # Recreating the same shared path makes that link live again.
    cli(b, "drop", y.name)
    other = b / "again.local"
    other.write_bytes(b"first")
    cli(b, other.name)
    cli(a, "drop", "--forget", other.name)
    assert other.is_symlink() and not other.exists()
    cli(b, "status", "--issues", "--quiet")
    fresh = a / other.name
    fresh.write_bytes(b"next")
    cli(a, fresh.name)
    assert other.is_symlink() and other.read_bytes() == b"next"

    # Conflict suggestions must preserve the store and the complete path,
    # even with quotes, a leading dash, or literal glob characters.
    name = "-it's [1].local"
    path = a / name
    path.write_text("first\n")
    cli(a, "--", name)
    (b / "-it's 1.local").write_text("unrelated")
    cli(b, "--", name)
    assert (b / name).is_symlink() and not (b / "-it's 1.local").is_symlink()
    cli(a, "drop", "--keep", "--", name)
    path.write_text("second\n")
    out = cli(a, "status", "--", name).decode()
    choices = [shlex.split(line.strip())[1:] for line in out.splitlines()
               if line.strip().startswith("stowaway ")]
    assert len(choices) == 3 and all(args[-1] == name for args in choices), out
    for args in choices:
        if args[0] == "diff":
            patch = cli(a, *args)
            assert b"-first" in patch and b"+second" in patch
        else:
            cli(a, "--dry-run", *args)
    assert not path.is_symlink() and (b / name).read_text() == "first\n"

    # After the last link is dropped, diff must still select the store
    # containing the directory or the external link's shared counterpart.
    work = base / "detached"
    work.mkdir()
    (work / ".gitignore").write_text("*.local\n")
    folder, link = work / "my settings.local", work / "-key.local"
    folder.mkdir()
    link.write_text("shared\n")
    cli(work, "-s", "renamed", "--", folder.name + "/", link.name)
    cli(work, "drop", "--keep", folder.name)
    cli(work, "drop", "--", link.name)
    (folder / "new-file").touch()
    external = base / "external"
    external.write_text("external edit\n")
    link.symlink_to(external)
    for path, change in ((folder, b"new-file"), (link, b"+external edit")):
        report = cli(work, "status", "--", path.name).decode()
        commands = [shlex.split(line.strip())[1:] for line in report.splitlines()
                    if line.strip().startswith("stowaway diff ")]
        assert len(commands) == 1 and commands[0][-1] == path.name, report
        assert change in cli(work, *commands[0]), report

    # Broken history is reported alongside active entries. No write can
    # silently discard the damaged record or unlink the working copy.
    live = a / "history.local"
    live.write_text("unchanged")
    cli(a, live.name)
    history = live.resolve().parents[3] / "forgotten.json"
    previous = history.read_bytes() if history.exists() else None
    history.write_bytes(b"{")
    status = json.loads(cli(a, "status", "--json", live.name, code=1))
    assert status["error"] and status["files"][0]["type"] == "linked", status
    cli(a, "drop", "--forget", live.name, code=2)
    assert live.is_symlink() and live.read_text() == "unchanged" and history.read_bytes() == b"{"
    if previous is None:
        history.unlink()
    else:
        history.write_bytes(previous)

    # A metadata write must never silently discard fields from another format.
    metadata = base / "data/stowaway/.stowaway/state.json"
    original = metadata.read_text()
    outdated = dict(json.loads(original), detached=[], removed=[])
    for invalid in (json.dumps(outdated), original + "{}"):
        metadata.write_text(invalid)
        cli(a, "storage", "rename", "renamed", "other", code=2)
        assert metadata.read_text() == invalid


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        exercise(Path(tmp).resolve())
    print("Shared files, store names, local edits and forgetting files verified.")
