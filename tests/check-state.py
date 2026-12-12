"""Check shared state across two disposable working copies."""
import os
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
BINARY = Path(os.environ.get("STOWAWAY_BINARY", ROOT / "dist/stowaway")).resolve()


def exercise(base):
    a, b = base / "a", base / "b"
    for work in (a, b):
        work.mkdir(parents=True)
        (work / ".gitignore").write_text("*.local\n")
    env = dict(os.environ, HOME=str(base), PATH="/usr/bin:/bin",
               XDG_CONFIG_HOME=str(base / "config"), XDG_DATA_HOME=str(base / "data"),
               STOWAWAY_PROJECT_ID="Case/тест 100%")

    def cli(work, *args, code=0):
        result = subprocess.run([BINARY, *args], cwd=work, capture_output=True,
                                env=dict(env, STOWAWAY_PROJECT_ROOT=str(work)), timeout=20)
        assert result.returncode == code, (args, result)
        assert b"\x1b" not in result.stdout + result.stderr
        if "--needs-attention" in args:
            assert not result.stdout and not result.stderr
        return result.stdout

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
    cli(b, "attach", y.name)
    assert y.is_symlink()
    cli(a, "storage", "clone", "default", "dev")
    cli(b, "storage", "rename", "dev", "renamed")
    cli(b, "storage", "switch", "renamed")
    assert x.resolve() != y.resolve()
    y.write_bytes(b"independent")
    assert x.read_bytes() == b"both"
    assert b"linked to renamed" in cli(b, "status", y.name)
    cli(b, "remove", y.name)
    cli(b, "detach", y.name)
    cli(b, "sync", "--force", "-s", "renamed")
    assert not y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "add", y.name, "--force", "-s", "renamed")
    assert y.is_symlink() and y.read_bytes() == b"independent"
    cli(b, "status", "--needs-attention", code=1)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        exercise(Path(tmp).resolve())
    print("Shared snapshots, store names, exclusion and detach state verified.")
