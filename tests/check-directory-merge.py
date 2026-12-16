"""Combining file shares preserves old worktree links and refuses ambiguous trees."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

from fixture import environment


binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    env = environment(base)

    def cli(repo, *args, fail=False):
        result = subprocess.run([binary, *args], cwd=repo, env=env, stdin=subprocess.DEVNULL,
                                capture_output=True, text=True, timeout=20)
        assert bool(result.returncode) == fail, result
        return result.stdout + result.stderr

    old, work, fresh = base / "old", base / "work", base / "fresh"
    for repo in old, work, fresh:
        repo.mkdir()
        (repo / ".gitignore").write_text(".env\n.settings\n.visible/\n.nested\n.mixed\n")

    source, folder = old / ".settings", work / ".settings"
    (source / "sub").mkdir(parents=True)
    (source / "config").write_text("shared")
    (source / "sub/remote").write_text("from store")
    (source / "linked").write_text("linked")
    cli(old, ".settings/config", ".settings/sub/remote", ".settings/linked")
    target = os.readlink(source / "config")
    cli(work, ".settings/linked")
    (folder / "empty").mkdir()
    (folder / "local").write_text("from work")
    (folder / "config").write_text("different")
    hint = cli(work, ".settings", fail=True)
    assert "--merge" in hint and ".settings/config" in hint, hint

    # Neither a conflict nor a foreign link may expose any local addition.
    for extra in (("--dry-run",), ("--force",)):
        conflict = cli(work, ".settings", "--merge", *extra, fail=True)
        assert "config" in conflict, conflict
        assert (folder / "config").read_text() == "different"
        assert (source / "config").read_text() == "shared"
        assert not (folder / "sub").exists() and (folder / "linked").is_symlink()
    (folder / "config").write_text("shared")
    (folder / "external").symlink_to(base / "outside")
    (base / "outside").write_text("private")
    cli(work, ".settings", "--merge", "--force", fail=True)
    assert (folder / "external").is_symlink()
    (folder / "external").unlink()

    def inventory(repo):
        return {f["path"]: f["kind"] for f in json.loads(cli(repo, "status", "--json"))["files"]}

    for extra, outcome in ((("--dry-run",), "planned"), ((), "changed")):
        report = json.loads(cli(work, ".settings", "--merge", "--json", *extra))
        item, = report["results"]
        assert item["action"] == "merged" and item["result"] == outcome, report
        if extra:
            assert not folder.is_symlink() and not (folder / "sub").exists()
            assert inventory(fresh) == {".settings/" + k: "file" for k in ("config", "sub/remote", "linked")}

    assert folder.is_symlink() and (folder / "empty").is_dir()
    assert (folder / "sub/remote").read_text() == "from store"
    assert (folder / "local").read_text() == "from work"
    assert not (folder / "linked").is_symlink() and (folder / "linked").read_text() == "linked"
    assert os.readlink(source / "config") == target
    for key in ("config", "sub/remote", "linked"):
        redirect = (source / key).readlink()
        assert not redirect.readlink().is_absolute() and redirect.samefile(folder / key)
    (source / "config").write_text("old worktree edit")
    assert (folder / "config").read_text() == "old worktree edit"
    assert inventory(fresh) == {".settings": "directory"}
    cli(fresh)
    assert (fresh / ".settings").is_symlink() and (fresh / ".settings").samefile(folder)
    (old / ".env").write_text("default")
    private = source / "private"
    private.mkdir(mode=0)
    try:
        cli(old, ".env")
    finally:
        private.chmod(0o700)
    env_target = (old / ".env").readlink()
    cli(fresh, "storage", "clone", "default", "other")

    cli(fresh, "storage", "switch", "other")
    (fresh / ".settings/config").write_text("independent")
    assert (source / "config").read_text() == "old worktree edit"

    # Old file links still refer to the first store. Never switch just .env.
    assert inventory(old)[".settings/config"] == "file"
    blocked = cli(old, "storage", "switch", "other", "--force", fail=True)
    assert ".settings/config" in blocked and (old / ".env").readlink() == env_target
    cli(old, "drop", "--forget", ".settings/config", fail=True)
    cli(old, "drop", "--keep", ".settings/config")
    assert not (source / "config").is_symlink()
    assert (source / "config").read_text() == (folder / "config").read_text()
    cli(old, "--prune", ".settings/linked", fail=True)
    (folder / "linked").unlink()
    cli(old, "--prune", ".settings/linked", "--dry-run")
    assert (source / "linked").is_symlink()
    cli(old, "--prune", ".settings/linked")
    assert not (source / "linked").is_symlink()
    cli(old, "drop", "--keep", ".settings/sub/remote")
    cli(old, "storage", "switch", "other")
    assert (old / ".env").readlink() != env_target
    cli(work, "drop", ".settings", "--keep")
    assert not folder.is_symlink() and (folder / "local").read_text() == "from work"

    # A directory-only rule requires separate permission for a visible link.
    visible = work / ".visible"
    visible.mkdir()
    (visible / "item").touch()
    cli(work, ".visible/item")
    detached = base / "detached"
    detached.mkdir()
    (detached / ".gitignore").write_text(".visible/\n")
    cli(detached, ".visible/item")
    (visible / "second").write_text("preserved")
    cli(work, ".visible/second")
    cli(detached, ".visible/second")
    (visible / "sub").mkdir()
    (visible / "sub/config").touch()
    cli(work, ".visible/sub/config")
    cli(detached, ".visible/sub/config")
    cli(work, ".visible", "--merge", fail=True)
    cli(work, ".visible", "--merge", "--force")
    assert visible.is_symlink() and (visible / "item").is_file()
    sub = visible / "sub"
    sub.rename(visible / "moved")
    stale = detached / ".visible/sub/config"
    # Never prune through a symlink, even when it points nowhere.
    sub.symlink_to(base / "missing")
    cli(detached, "--prune", ".visible/sub/config", fail=True)
    assert stale.is_symlink()
    sub.unlink()
    # Replacing a directory with a file only breaks the old individual link.
    sub.write_text("replacement")
    assert inventory(work)[".visible"] == "directory"
    item, = json.loads(cli(detached, "status", "--json", ".visible/sub/config"))["files"]
    assert item["type"] == "broken" and "prune" in item["actions"]
    cli(detached, "--prune", ".visible/sub/config")
    assert not stale.is_symlink() and sub.read_text() == "replacement"
    cli(work, "drop", ".visible", "--keep", "--forget")
    cli(detached, "--prune", ".visible/item")
    assert not (detached / ".visible/item").is_symlink()
    cli(work, ".visible", "--force")
    stale = detached / ".visible/second"
    assert stale.is_symlink() and not stale.exists()
    cli(detached, "--prune", ".visible/second")
    assert not stale.is_symlink() and (visible / "second").read_text() == "preserved"
    cli(work, "drop", ".visible", "--keep", "--forget")
    cli(work, ".visible/item")
    assert not visible.is_symlink() and (visible / "item").is_symlink()

    (work / ".nested/sub").mkdir(parents=True)
    cli(work, ".nested/sub")
    cli(work, ".nested", "--merge", fail=True)
    assert (work / ".nested/sub").is_symlink()
    for repo, name in ((work, "here"), (fresh, "there")):
        (repo / ".mixed").mkdir()
        (repo / ".mixed" / name).write_text(name)
        cli(repo, ".mixed/" + name)
    cli(work, ".mixed", "--merge", fail=True)
    assert (work / ".mixed/here").is_symlink() and (fresh / ".mixed/there").is_symlink()


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
