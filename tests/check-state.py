"""Check shared state across two disposable working copies."""
import os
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
    cli(a, "sync", "-s", "unregistered", code=2)
    x, y = a / "a.local", b / "a.local"
    x.write_bytes(b"one\x00two")
    x.chmod(0o600)
    cli(a, "add", x.name)
    cli(b, "status", "--needs-attention")
    cli(b, "sync")
    assert x.resolve() == y.resolve() and y.read_bytes() == b"one\x00two"
    cli(b, "status", "--needs-attention", code=1)
    y.write_bytes(b"both")
    cli(b, "detach", y.name)
    assert not y.is_symlink() and x.read_bytes() == y.read_bytes() == b"both"
    assert y.stat().st_mode & 0o777 == 0o600
    cli(b, "sync", "--force")
    assert not y.is_symlink()
    cli(b, "status", "--needs-attention", code=1)
    cli(b, "attach", y.name)
    assert y.is_symlink()
    target = x.resolve()
    cli(a, "storage", "rename", "default", "initial")
    cli(a, "storage", "create", "default")
    listing = cli(a, "storage")
    assert listing == cli(a, "storage", "list")
    assert b"initial (default)" in listing and b"unregistered" not in listing
    assert x.resolve() == target and b"linked to initial" in cli(a, "status", x.name)
    cli(a, "storage", "clone", "initial", "dev")
    cli(b, "storage", "rename", "dev", "renamed")
    cli(b, "storage", "switch", "renamed")
    assert x.resolve() != y.resolve()
    y.write_bytes(b"independent")
    assert x.read_bytes() == b"both"
    assert b"linked to renamed" in cli(b, "status", y.name)
    cli(b, "remove", y.name)
    assert not y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "sync", "--force", "-s", "renamed")
    assert not y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "add", y.name, "--force", "-s", "renamed")
    assert y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "status", "--needs-attention", code=1)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        exercise(Path(tmp).resolve())
    print("Shared snapshots, store names, exclusion and detach state verified.")
