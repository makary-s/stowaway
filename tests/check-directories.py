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
        result = subprocess.run([binary, *args], cwd=repo, env=env, stdin=subprocess.DEVNULL,
                                capture_output=True, text=True, timeout=15)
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
    stale = json.loads(cli(a, "--json", "--expect", "absent", "private/item", fail=True))
    assert stale["results"][0]["error"]["code"] == "stale_version"
    cli(a, "drop", "private/item", fail=True)
    assert "Directories 1" in cli(b, "status")
    status = json.loads(cli(b, "status", "--json"))["files"]
    assert len(status) == 1 and status[0]["kind"] == "directory" and status[0]["type"] == "missing"
    assert "restore" in status[0]["actions"]
    assert "1 missing directory" in cli(b, "shell-hook", "--check")
    alias = left / "empty/alias"
    alias.symlink_to("missing")
    blocked, = json.loads(cli(b, "status", "--json", fail=True))["files"]
    assert "symbolic link" in blocked["error"]["message"] and "restore" not in blocked["actions"]
    assert "1 missing directory" not in cli(b, "shell-hook", "--check")
    alias.unlink()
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

    def use_shared(pattern, *expected, fail=False):
        for flags in [("--dry-run",), ()]:
            report = json.loads(cli(work, "--use-shared", "--json", *flags, pattern, fail=fail))
            assert sorted(item["path"] for item in report["results"]) == sorted(expected), report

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
    # A trailing slash on a stored file must not redirect replacement to cfg1/.
    (source / "cfg[01]").write_text("file")
    cli(source, "cfg[01]")
    use_shared("cfg[01]/", "cfg[01]", fail=True)
    assert not sibling.is_symlink() and (sibling / "edit").read_text() == "keep"
    use_shared("cfg[1]/", "cfg[1]")
    assert literal.is_symlink() and not sibling.is_symlink()
    assert (sibling / "edit").read_text() == "keep"
    cli(work, "drop", "cfg[1]")
    use_shared("cfg[1]/", "cfg[1]")
    assert literal.is_symlink() and not sibling.is_symlink()

    # A real glob still includes both local and missing stored directories.
    cli(work, "drop", "cfg[1]")
    use_shared("cfg*/", "cfg[1]", "cfg1")
    assert literal.is_symlink() and sibling.is_symlink()

    # A missing tree must not contribute its children to a stored file glob.
    (source / "cfg1/item").write_text("inside tree")
    (source / "cfg2").mkdir()
    (source / "cfg2/item").write_text("standalone")
    cli(source, "cfg2/item")
    cli(work, "drop", "cfg1")
    use_shared("cfg*/item", "cfg2/item")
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

    # A forgotten key has no writable target until the same key is published again.
    stale.rmdir()
    cli(b, ".swap")
    cli(a, "drop", "--forget", ".swap")
    assert stale.is_symlink() and not stale.exists()
    try:
        stale.write_text("accidental recreation")
    except FileNotFoundError:
        pass
    else:
        raise AssertionError("A broken link recreated a forgotten entry")
    assert not stale.readlink().parent.exists()
    current.mkdir()
    cli(a, ".swap/")
    assert stale.is_symlink() and stale.is_dir() and stale.samefile(current)
    linked, = json.loads(cli(b, "status", "--json", ".swap"))["files"]
    assert linked["type"] == "linked" and linked["kind"] == "directory"
    cli(b, "--prune", ".swap", fail=True)
    assert stale.is_symlink() and current.is_dir()

    # A private copy of a shared directory must not contribute glob matches.
    cli(work, "cfg1/")
    cli(work, "drop", "--keep", "cfg1")
    cli(work, "drop", "cfg2/item")
    (sibling / "item").write_text("private")
    use_shared("cfg*/item", "cfg2/item")
    assert (sibling / "item").read_text() == "private"
    assert (work / "cfg2/item").is_symlink()
    cli(work, "--use-shared", "cfg1/item", fail=True)
    assert "No files match glob" in cli(sibling, "--use-shared", "it*", fail=True)

    # Broken symlinks have no target to stat. Match their recorded types.
    src, dst = a / "selection", b / "selection"
    for repo in src, dst:
        repo.mkdir()
        (repo / ".gitignore").write_text("old-*\n")
    (src / "old-dir").mkdir()
    (src / "old-file").write_text("file")
    (src / "old-unknown").write_text("unknown")
    for repo in src, dst:
        cli(repo, "old-dir/", "old-file", "old-unknown")
    cli(src, "drop", "--forget", "old-dir", "old-file", "old-unknown")
    key = "selection/old-unknown"
    history, = [f for f in (base / "data").rglob("forgotten.json")
                if key in json.loads(f.read_text())["entries"]]
    records = json.loads(history.read_text())
    records["entries"][key] = "unknown"
    history.write_text(json.dumps(records))
    files = json.loads(cli(dst, "status", "--json"))["files"]
    assert {f["path"]: f["kind"] for f in files if f["type"] == "broken"} == {
        "old-dir": "directory", "old-file": "file", "old-unknown": "unknown",
    }
    assert "Files 1 · Directories 1 · Unknown type 1" in cli(dst, "status")
    for pattern, name in (("old-*", "old-file"), ("old-*/", "old-dir")):
        for flags in (("--dry-run",), ()):
            report = json.loads(cli(dst, "--prune", "--json", *flags, pattern))
            assert [(r["path"], r["action"]) for r in report["results"]] == [(name, "pruned")]
            assert (dst / name).is_symlink() == bool(flags)
    cli(dst, "--prune")
    cli(dst, "--prune", "./old-unknown/", fail=True)
    assert (dst / "old-unknown").is_symlink()
    cli(dst, "--prune", "./old-unknown")
    assert not (dst / "old-unknown").is_symlink()

    # Detaching the last link can also change the selected store.
    for folder in src / "old-tree", dst / "old-files":
        folder.mkdir()
        (folder / "item").write_text("per-store")
    cli(src, "-s", "other", "old-tree/")
    cli(src, "drop", "--keep", "old-tree/")
    cli(dst, "old-files/item")
    report = json.loads(cli(src, "--json", "--use-shared", "old-*/item"))
    assert [r["path"] for r in report["results"]] == ["old-files/item"]
    assert (src / "old-files/item").is_symlink() and not (src / "old-tree/item").is_symlink()

    # A preview must inspect children as if the broken parent were already gone.
    src, dst = a / "preview", b / "preview"
    for repo in src, dst:
        repo.mkdir()
        (repo / ".gitignore").write_text("parent\n")
    (src / "parent").write_text("old")
    cli(src, "./parent")
    cli(dst, "./parent")
    cli(src, "drop", "--forget", "parent")
    (src / "parent/sub").mkdir(parents=True)
    (src / "parent/item").write_text("new")
    (src / "parent/visible").write_text("visible")
    cli(src, "parent/item", "parent/sub/", "parent/visible")
    (dst / ".gitignore").write_text("parent/item\nparent/sub\n")
    files = json.loads(cli(dst, "status", "--json", fail=True))["files"]
    assert files[0]["path"] == "parent" and files[0]["type"] == "broken"
    assert all(f["error"] and not f["actions"] for f in files[1:])
    for flags in (("--dry-run",), ()):
        report = json.loads(cli(dst, "--prune", "--json", *flags))
        assert [(r["path"], r["action"]) for r in report["results"]] == [
            ("parent", "pruned"), ("parent/item", "restored"),
            ("parent/sub", "restored"), ("parent/visible", "ignored"),
        ]
        assert (dst / "parent").is_symlink() == bool(flags)
    assert (dst / "parent/item").is_symlink() and (dst / "parent/sub").is_symlink()
    assert not (dst / "parent/visible").exists()


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
