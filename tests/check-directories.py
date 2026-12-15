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
        (repo / ".gitignore").write_text("private\n.settings\ncache\n.env\nonly-dir/\n.auto\nnode_modules\n.swap\n")

    def cli(repo, *args, fail=False):
        result = subprocess.run([binary, *args], cwd=repo, env=env, capture_output=True, text=True, timeout=15)
        assert bool(result.returncode) == fail, (args, result)
        return result.stdout + result.stderr

    left, right = a / "private", b / "private"
    (a / "only-dir").mkdir()
    assert "symlink" in cli(a, "only-dir/", fail=True)
    (left / "empty").mkdir(parents=True)
    (left / "item").write_text("first\n")
    cli(a, "private/", "--dry-run")
    assert left.is_dir() and not left.is_symlink()
    cli(a, "private/")
    assert left.is_symlink() and (left / "empty").is_dir()
    assert "Already shared" in cli(a, "private/item")
    cli(a, "drop", "private/item", fail=True)
    assert "Directories 1" in cli(b, "status")
    status = json.loads(cli(b, "status", "--json"))["files"]
    assert len(status) == 1 and status[0]["kind"] == "directory" and status[0]["type"] == "missing"
    cli(b, "--use-shared", "priv*/")
    assert right.is_symlink() and right.resolve() == left.resolve()
    (right / "second").write_text("two")
    assert (left / "second").read_text() == "two"
    cli(b, "drop", "private", "--keep")
    (right / "item").write_text("diff\n")
    assert "+diff" in cli(b, "diff", "private/item")
    assert "+diff" in cli(right, "diff", "item")
    diff = json.loads(cli(b, "diff", "--literal", "--json", "private"))
    assert "item" in diff["summary"]
    (right / "second").unlink()
    cli(b, "--use-local", "--expect", diff["version"], "./private", fail=True)
    assert (left / "second").exists()
    cli(b, "./private", "--use-local")
    assert right.is_symlink() and not (left / "second").exists()
    cli(b, "drop", "--keep", "private")
    target = base / "external"
    target.mkdir()
    (target / "secret").write_text("external")
    nested = right / "empty/skills"
    nested.symlink_to(target)
    assert "--replace-symlinks" in cli(b, "./private", "--use-shared", fail=True)
    assert nested.is_symlink() and not right.is_symlink()
    preview = cli(b, "./private", "--use-shared", "--replace-symlinks", "--dry-run")
    assert "empty/skills" in preview and "Removed" in preview
    assert nested.is_symlink()
    cli(b, "./private", "--use-shared", "--replace-symlinks")
    assert right.is_symlink() and (target / "secret").read_text() == "external"
    right.unlink()
    right.symlink_to(target)
    # Permission to redirect the outer link also covers nested links in
    # the CLI. Editors must know which shared version would lose a link.
    clean = json.loads(cli(b, "diff", "--json", "./private"))
    assert clean["target"] == str(target) and clean["sharedHasSymlinks"] is False
    shared_link = left / "empty/alias"
    shared_link.symlink_to(base / "missing")
    protected = json.loads(cli(b, "diff", "--json", "./private"))
    assert protected["sharedHasSymlinks"] is True and protected["version"] != clean["version"]
    cli(b, "--use-local", "--replace-symlinks", "--expect", clean["version"], "./private", fail=True)
    assert shared_link.is_symlink() and right.resolve() == target
    shared_link.unlink()
    cli(b, "./private", "--use-shared", fail=True)
    assert right.resolve() == target
    cli(b, "./private", "--use-shared", "--replace-symlinks")
    assert right.resolve() == left.resolve() and target.is_dir()
    cli(a, "storage", "clone", "default", "other")
    cli(a, "storage", "switch", "other")
    assert left.resolve() != right.resolve() and (left / "item").read_text() == "diff\n"
    cli(a, "storage", "switch", "default")
    cli(a, "drop", "--keep", "--forget", "private/")
    assert not left.is_symlink() and right.is_symlink() and not right.exists()
    assert "Broken" in cli(b, "status")
    cli(b, "--prune", "--dry-run", "./private/")
    assert right.is_symlink()
    cli(b, "--prune", "./private/")
    assert not right.is_symlink()
    # Pruning a file must check the link target even if a folder once used its name.
    reused = a / ".auto"
    reused.mkdir()
    cli(a, ".auto/")
    cli(a, "drop", "--forget", ".auto")
    reused.write_text("file")
    cli(a, ".auto")
    cli(b, ".auto")
    cli(a, "drop", "--forget", ".auto")
    cli(b, "--prune", ".auto/", fail=True)
    assert (b / ".auto").is_symlink()
    cli(b, "--prune", ".auto")
    (a / ".env").write_text("local")
    cli(a, ".env")
    cli(a, "drop", "--forget", ".env/", fail=True)
    cli(b, ".env/", fail=True)
    assert (a / ".env").is_symlink() and not (b / ".env").exists()

    cli(b, ".env")
    cli(a, "drop", "--forget", ".env")
    for flags in ((), ("--literal",)):
        cli(b, "--prune", *flags, ".env/", fail=True)
        assert (b / ".env").is_symlink()
    cli(b, "--prune", ".env")

    cfg = base / "config/stowaway/stowaway.yaml"
    cfg.write_text('default_links: ["**/.auto/item", "**/.auto/", "cache/"]\n')
    (a / "cache/sub").mkdir(parents=True)
    cli(a / "cache/sub", "init")
    assert not (a / "cache").is_symlink()
    for path in (a / ".auto", a / "node_modules/pkg/.auto"):
        path.mkdir(parents=True)
        (path / "item").write_text("test")
    cli(a)
    assert not (a / ".auto").is_symlink() and not (a / "cache").is_symlink()
    cli(a, "init")
    assert (a / ".auto").is_symlink() and not (a / ".auto/item").is_symlink()
    assert not (a / "node_modules/pkg/.auto").is_symlink()
    assert (a / "cache").is_symlink()

    # A literal directory wins over a glob, even before it is restored.
    source, work = a / "sub", b / "sub"
    for folder in (source, work):
        folder.mkdir()
        (folder / ".gitignore").write_text("cfg*\n")
    literal, sibling = work / "cfg[1]", work / "cfg1"
    (source / "cfg[1]").mkdir()
    cli(source, "cfg[1]/")
    sibling.write_text("private")
    assert "stowaway --restore-only 'cfg[1]'" in cli(work, "status", "cfg[1]")
    cli(work, "cfg[1]")
    assert literal.is_symlink() and not sibling.is_symlink()

    sibling.unlink()
    (source / "cfg1").mkdir()
    cli(source, "cfg1/")
    cli(work, "drop", "--keep", "cfg[1]")
    (literal / "edit").write_text("discard")
    sibling.mkdir()
    (sibling / "edit").write_text("keep")
    cli(work, "--use-shared", "cfg[1]/")
    assert literal.is_symlink() and not sibling.is_symlink()
    assert (sibling / "edit").read_text() == "keep"
    cli(work, "drop", "cfg[1]")
    cli(work, "--use-shared", "cfg[1]/")
    assert literal.is_symlink() and not sibling.is_symlink()

    # A real glob still includes both local and missing stored directories.
    cli(work, "drop", "cfg[1]")
    cli(work, "--use-shared", "cfg*/")
    assert literal.is_symlink() and sibling.is_symlink()

    # A missing tree must not contribute its children to a stored file glob.
    (source / "cfg1/item").write_text("inside tree")
    (source / "cfg2").mkdir()
    (source / "cfg2/item").write_text("standalone")
    cli(source, "cfg2/item")
    cli(work, "drop", "cfg1")
    cli(work, "--use-shared", "cfg*/item")
    assert (work / "cfg2/item").is_symlink() and not sibling.exists()
    cli(work, "--use-shared", "cfg1/item", fail=True)

    # An individual file and a nested tree cannot revive a forgotten folder.
    settings = a / ".settings"
    (settings / "sub").mkdir(parents=True)
    (settings / "item").write_text("standalone")
    cli(a, ".settings/")
    cli(b, ".settings/")
    cli(a, "drop", "--keep", "--forget", ".settings/")
    cli(a, ".settings/item", ".settings/sub/")
    assert (b / ".settings").is_symlink() and not (b / ".settings").exists()
    cli(b, "--prune", ".settings/")
    cli(b, ".settings/item", ".settings/sub/")
    assert (b / ".settings/item").samefile(settings / "item")
    assert (b / ".settings/sub").samefile(settings / "sub")

    # A child snapshot must never turn a stale file link into a directory.
    current, stale = a / ".swap", b / ".swap"
    current.write_text("original")
    cli(a, ".swap")
    cli(b, ".swap")
    cli(a, "drop", "--forget", ".swap")
    current.mkdir()
    (current / "item").write_text("nested")
    cli(a, ".swap/item")
    assert stale.is_symlink() and not stale.exists()
    cli(b, "--prune", ".swap")
    assert not stale.is_symlink()

    # A forgotten child must not reserve its parent as a storage directory.
    cli(b, ".swap/item")
    cli(a, "drop", "--forget", ".swap/item")
    current.rmdir()
    current.write_text("replacement")
    cli(a, ".swap")
    assert current.is_symlink() and current.read_text() == "replacement"
    assert (stale / "item").is_symlink() and not (stale / "item").exists()
    cli(b, "--prune", ".swap/item")
    assert not (stale / "item").is_symlink()

    # Changing the kind at the same key must not reconnect an old file link.
    stale.rmdir()
    cli(b, ".swap")
    cli(a, "drop", "--forget", ".swap")
    current.mkdir()
    cli(a, ".swap/")
    assert stale.is_symlink() and not stale.exists()
    cli(b, "--prune", ".swap")
    assert not stale.is_symlink() and current.is_dir()


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
