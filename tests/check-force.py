"""Bypassing ignore rules must preserve all other safeguards and expire after one command."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config"),
               XDG_DATA_HOME=str(base / "data"), GIT_CONFIG_NOSYSTEM="1", PATH="/usr/bin:/bin")

    def run(repo, *args, fail=False):
        result = subprocess.run(args, cwd=repo, env=env, stdin=subprocess.DEVNULL,
                                capture_output=True, text=True, timeout=20)
        assert bool(result.returncode) == fail, result
        return result.stdout

    def results(repo, *args):
        report = json.loads(run(repo, binary, "--json", "--force", *args))
        return {entry["path"]: entry for entry in report["results"]}

    a, b = base / "a", base / "b"
    for repo in (a, b):
        run(base, "git", "init", "-q", repo)
        run(repo, "git", "remote", "add", "origin", "https://example.invalid/team/app")
        (repo / ".gitignore").write_text(".settings/\n.private\n.env.local\n")

    # A directory-only rule leaves the future symlink visible.
    (a / ".settings").mkdir()
    (a / ".settings/item").write_text("shared")
    (a / ".env").write_text("original")
    (a / ".private").touch()
    run(a, binary, ".settings", fail=True)
    paths = (".settings", ".env", ".private")
    for flags, outcome in ((("--dry-run",), "planned"), ((), "changed")):
        report = results(a, *flags, *paths)
        assert {k for k, r in report.items() if r.get("ignoreBypassed")} == {".settings", ".env"}, report
        assert all(report[k]["result"] == outcome for k in paths)
        assert all((a / k).is_symlink() == (outcome == "changed") for k in paths)
    issues = json.loads(run(a, binary, "status", "--issues", "--json"))["files"]
    assert {e["path"] for e in issues} == {".env", ".settings"}
    assert all(not e["ignored"] and "unlink" in e["actions"] for e in issues)

    run(b, binary)
    run(b, binary, "init")
    assert (b / ".private").is_symlink()
    assert not (b / ".env").exists() and not (b / ".settings").exists()
    missing = json.loads(run(b, binary, "status", "--type", "missing", "--json"))["files"]
    assert {e["path"] for e in missing} == {".env", ".settings"}
    assert all(not e["needsAttention"] and "restore" not in e["actions"] for e in missing)

    # Bulk restore never imports new matches or replaces a local copy.
    (b / ".env.local").write_text("new")
    (b / ".env").write_text("local")
    report = results(b)
    assert report[".settings"]["ignoreBypassed"] and (a / ".settings").samefile(b / ".settings")
    assert not report[".env"].get("ignoreBypassed")
    assert not (b / ".env.local").is_symlink() and not (b / ".env").is_symlink()
    run(b, binary, "--force", ".env", fail=True)
    assert (a / ".env").read_text() == "original" and (b / ".env").read_text() == "local"
    run(b, binary, "--force", "--use-shared", ".env")
    assert (b / ".env").samefile(a / ".env")

    run(b, binary, "storage", "clone", "default", "other")
    run(b, binary, "storage", "switch", "other", "--force", fail=True)
    assert (b / ".private").samefile(a / ".private")
    run(b, binary, "drop", ".settings", ".env")
    assert results(b, "--restore-only", ".env")[".env"]["ignoreBypassed"]
    (b / ".gitignore").write_text(".settings\n.private\n")
    run(b, binary)
    assert (b / ".settings").samefile(a / ".settings")

    # Missing from disk but still in the index, including inside a selected tree.
    (b / "tree").mkdir()
    tracked = b / "tree/tracked"
    tracked.touch()
    run(b, "git", "add", "tree/tracked")
    tracked.unlink()
    (b / "external").symlink_to(base / "outside")
    (base / "outside").write_text("unrelated")
    (b / "nested/.stowaway").mkdir(parents=True)
    for path in ("./tree", ".git/config", "./nested", "./external", ".env.*"):
        run(b, binary, "--force", path, fail=True)
    assert not (b / "tree").is_symlink() and not (b / ".env.local").is_symlink()
    assert (b / "external").samefile(base / "outside")
    (b / "cfg[1]").touch()
    run(b, binary, "--force", "--literal", "cfg[1]")
    assert (b / "cfg[1]").is_symlink()


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
