"""One shared tree per path, including protection of unrelated symlinks."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config"),
               XDG_DATA_HOME=str(base / "data"), GIT_CONFIG_NOSYSTEM="1", PATH="/usr/bin:/bin")
    a, b = base / "a", base / "b"
    for repo in a, b:
        subprocess.run(["git", "init", "-q", repo], env=env, check=True)
        subprocess.run(["git", "remote", "add", "origin", "https://example.invalid/trees"],
                       cwd=repo, env=env, check=True)
        (repo / ".gitignore").write_text("private\ncache\n.env\nonly-dir/\n.auto\nnode_modules\n")

    def cli(repo, *args, fail=False):
        result = subprocess.run([binary, *args], cwd=repo, env=env, capture_output=True, text=True, timeout=15)
        assert bool(result.returncode) == fail, (args, result)
        return result.stdout + result.stderr

    left, right = a / "private", b / "private"
    (a / "only-dir").mkdir()
    assert "symlink" in cli(a, "link", "only-dir/", fail=True)
    (left / "empty").mkdir(parents=True)
    (left / "item").write_text("first\n")
    cli(a, "link", "private/", "--dry-run")
    assert left.is_dir() and not left.is_symlink()
    cli(a, "link", "private/")
    assert left.is_symlink() and (left / "empty").is_dir()
    assert "Already shared" in cli(a, "link", "private/item")
    cli(a, "unlink", "private/item", fail=True)
    assert "Directories 1" in cli(b, "status")
    status = json.loads(cli(b, "status", "--json"))["files"]
    assert len(status) == 1 and status[0]["kind"] == "directory" and status[0]["type"] == "missing"
    cli(b, "link", "--use-shared", "priv*/")
    assert right.is_symlink() and right.resolve() == left.resolve()
    (right / "second").write_text("two")
    assert (left / "second").read_text() == "two"
    cli(b, "unlink", "private", "--keep")
    (right / "item").write_text("diff\n")
    assert "+diff" in cli(b, "diff", "private/item")
    diff = json.loads(cli(b, "diff", "--literal", "--json", "private"))
    assert "item" in diff["summary"]
    (right / "second").unlink()
    cli(b, "link", "--use-local", "--expect", diff["version"], "private", fail=True)
    assert (left / "second").exists()
    cli(b, "link", "--use-local")
    assert right.is_symlink() and not (left / "second").exists()
    cli(b, "unlink", "--keep", "private")
    target = base / "external"
    target.mkdir()
    (target / "secret").write_text("external")
    nested = right / "empty/skills"
    nested.symlink_to(target)
    assert "--replace-symlinks" in cli(b, "link", "--use-shared")
    cli(b, "link", "--use-shared", "private", fail=True)
    assert nested.is_symlink() and not right.is_symlink()
    preview = cli(b, "link", "--use-shared", "--replace-symlinks", "--dry-run")
    assert "empty/skills" in preview and "Removed" in preview
    assert nested.is_symlink()
    cli(b, "link", "--use-shared", "--replace-symlinks")
    assert right.is_symlink() and (target / "secret").read_text() == "external"
    right.unlink()
    right.symlink_to(target)
    cli(b, "link", "--use-shared")
    assert right.resolve() == target
    cli(b, "link", "--use-shared", "--replace-symlinks")
    assert right.resolve() == left.resolve() and target.is_dir()
    cli(a, "storage", "clone", "default", "other")
    cli(a, "storage", "switch", "other")
    assert left.resolve() != right.resolve() and (left / "item").read_text() == "diff\n"
    cli(a, "storage", "switch", "default")
    cli(a, "unlink", "--keep", "--forget", "private/")
    assert not left.is_symlink() and right.is_symlink() and not right.exists()
    assert "Broken" in cli(b, "status")
    cli(b, "link", "--prune", "private")
    assert not right.is_symlink()
    (a / ".env").write_text("local")
    cli(a, "link", ".env")
    cli(a, "unlink", "--forget", ".env/", fail=True)
    cli(b, "link", ".env/", fail=True)
    assert (a / ".env").is_symlink() and not (b / ".env").exists()

    cfg = base / "config/stowaway/stowaway.yaml"
    cfg.write_text('default_links: ["**/.auto/item", "**/.auto/", "cache/"]\n')
    (a / "cache/sub").mkdir(parents=True)
    cli(a / "cache/sub", "link")
    assert not (a / "cache").is_symlink()
    for path in (a / ".auto", a / "node_modules/pkg/.auto"):
        path.mkdir(parents=True)
        (path / "item").write_text("test")
    cli(a)
    assert not (a / ".auto").is_symlink() and not (a / "cache").is_symlink()
    cli(a, "link")
    assert (a / ".auto").is_symlink() and not (a / ".auto/item").is_symlink()
    assert not (a / "node_modules/pkg/.auto").is_symlink()
    assert (a / "cache").is_symlink()


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
