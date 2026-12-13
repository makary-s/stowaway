"""Check shared state across two disposable working copies."""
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
    env = dict(environment(base, "Case/тест 100%"), HOME=str(base), PATH="/usr/bin:/bin")

    def cli(work, *args, code=0):
        result = subprocess.run([BINARY, *args], cwd=work, capture_output=True,
                                env=env, timeout=20)
        assert result.returncode == code, (args, result)
        assert b"\x1b" not in result.stdout + result.stderr
        if "--needs-attention" in args:
            assert not result.stdout and not result.stderr
        return result.stdout

    # An unrelated directory is never a store. Renaming the initial store
    # preserves its physical path and frees the name for a new store.
    unrelated = base / "data/stowaway/unregistered"
    unrelated.mkdir(parents=True)
    cli(a, "link", "-s", "unregistered", code=2)
    x, y = a / "a.local", b / "a.local"
    x.write_bytes(b"one\x00two")
    x.chmod(0o600)
    cli(a, "link", x.name)
    cli(b, "status", "--needs-attention")
    cli(b, "link")
    assert x.resolve() == y.resolve() and y.read_bytes() == b"one\x00two"
    cli(b, "status", "--needs-attention", code=1)
    y.write_bytes(b"both")
    cli(b, "unlink", "--keep", y.name)
    assert not y.is_symlink() and x.read_bytes() == y.read_bytes() == b"both"
    assert y.stat().st_mode & 0o777 == 0o600
    cli(b, "link")
    assert not y.is_symlink()
    assert b"Local" in cli(b, "status")
    cli(b, "status", "--needs-attention", code=1)
    cli(b, "link", y.name)
    assert y.is_symlink()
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
    cli(b, "unlink", "--keep", "--forget", y.name)
    assert not dev_target.exists() and x.read_bytes() == b"both"
    assert not y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "link", "-s", "renamed")
    assert not y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "link", y.name, "-s", "renamed")
    assert y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "status", "--needs-attention", code=1)

    # A missing store must never be treated as a collection of obsolete links.
    directory = dev_target.parent
    offline = directory.with_name("offline")
    directory.rename(offline)
    try:
        cli(b, "link", "--prune", "-s", "renamed", y.name, code=2)
        assert y.is_symlink()
    finally:
        offline.rename(directory)
    assert y.read_bytes() == b"independent"

    # Forgetting with no local link leaves another worktree's symlink intact.
    # Recreating the same shared path makes that link live again.
    cli(b, "unlink", y.name)
    other = b / "again.local"
    other.write_bytes(b"first")
    cli(b, "link", other.name)
    cli(a, "unlink", "--forget", other.name)
    assert other.is_symlink() and not other.exists()
    cli(b, "status", "--needs-attention")
    fresh = a / other.name
    fresh.write_bytes(b"next")
    cli(a, "link", fresh.name)
    assert other.is_symlink() and other.read_bytes() == b"next"

    # Conflict suggestions must preserve the store and the complete path,
    # even with quotes, a leading dash, or literal glob characters.
    name = "-it's [1].local"
    path = a / name
    path.write_text("first\n")
    cli(a, "link", "--", name)
    (b / "-it's 1.local").write_text("unrelated")
    cli(b, "link", "--", name)
    assert (b / name).is_symlink() and not (b / "-it's 1.local").is_symlink()
    cli(a, "unlink", "--keep", "--", name)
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
            cli(a, args[0], "--dry-run", *args[1:])
    assert not path.is_symlink() and (b / name).read_text() == "first\n"


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        exercise(Path(tmp).resolve())
    print("Shared files, store names, local edits and forgetting files verified.")
