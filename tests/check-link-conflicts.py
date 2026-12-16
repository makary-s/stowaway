#!/usr/bin/env python3
"""Exercise forced imports and batch conflict reporting against two working copies."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

from fixture import environment

BINARY = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def scenario(base):
    work, peer, external = (base / name for name in ("work", "peer", "external"))
    for directory in (work, peer, external):
        directory.mkdir()
    for mount in (work, peer):
        (mount / ".gitignore").write_text("*.local\n!*.local/\n.env\n")

    env = environment(base)

    def cli(cwd, *args, success=True):
        result = subprocess.run([BINARY, *args], cwd=cwd, env=env, text=True, capture_output=True, timeout=30)
        assert (result.returncode == 0) == success, (args, result)
        return result.stdout + result.stderr

    old, new = b"old-fixture\0", b"new-fixture\xff"
    for name in ("external-replace.local", "external-same.local", "regular-replace.local"):
        (work / name).write_bytes(old)
    cli(work, "*.local")
    cli(peer, "init")
    source = external / "source"
    source.write_bytes(new)
    same = external / "same"
    same.write_bytes(old)
    cli(work, "drop", "--keep", "regular-replace.local")
    (work / "regular-replace.local").write_bytes(new)
    for name, target in [("external-new.local", source), ("external-replace.local", source),
                         ("external-same.local", same)]:
        path = work / name
        if path.is_symlink():
            path.unlink()
        path.symlink_to(os.path.relpath(target, work))
    paths = ["services/accounts/.env", "services/activities/.env"]
    for name in paths:
        target = external / name
        target.parent.mkdir(parents=True)
        target.touch()
        link = work / name
        link.parent.mkdir(parents=True)
        link.symlink_to(target)
    preview = cli(work, *paths, success=False)
    for name in paths:
        assert name in preview and (work / name).resolve() == external / name, preview
    for name in paths:
        (work / name).unlink()
    fresh = work / "clean.local"
    fresh.write_text("fixture")
    (work / "tracked.txt").touch()
    (work / "broken.local").symlink_to(base / "absent")
    (work / "folder.local").mkdir()
    (work / "dirlink.local").symlink_to(external, target_is_directory=True)
    resolvable = ["external-new.local", "external-replace.local", "external-same.local", "regular-replace.local"]
    blocked = ["broken.local", "dirlink.local", "folder.local", "tracked.txt", "missing-*"]
    entries = (peer / "regular-replace.local").resolve().parents[2]
    assert entries.name == "shared"

    def pristine():
        assert not fresh.is_symlink() and not (entries / fresh.name).exists()
        assert not (entries / "external-new.local").exists()
        for name in ("regular-replace.local", "external-replace.local"):
            assert (peer / name).is_symlink() and (peer / name).read_bytes() == old
        assert not (work / "regular-replace.local").is_symlink()
        assert (work / "external-replace.local").resolve() == source
        assert source.read_bytes() == new and same.read_bytes() == old

    # A multi-file import must check the whole selection before writing.
    alias = work / "external-same.local"
    alias.unlink()
    alias.symlink_to("regular-replace.local")
    cli(work, "--use-local", "--replace-symlinks", *resolvable, success=False)
    pristine()
    alias.unlink()
    alias.symlink_to(same)

    report = cli(work, fresh.name, *resolvable, *blocked, success=False)
    for name in resolvable + blocked:
        assert name in report, (name, report)
    assert "--use-local" in report and "--use-shared" in report and "stowaway diff" in report
    pristine()
    preview = cli(work, "--use-local", "--replace-symlinks", "--dry-run", fresh.name, *resolvable)
    for name in resolvable + [fresh.name]:
        assert name in preview
    pristine()
    report = cli(work, "--use-local", "--replace-symlinks", fresh.name, *resolvable, *blocked, success=False)
    for name in blocked:
        assert name in report, (name, report)
    pristine()
    for name in blocked:
        cli(work, "--use-local", "--replace-symlinks", fresh.name, name, success=False)
        pristine()
    # Importing a selected source would replace the external target itself.
    (work / "alias.local").symlink_to(fresh.name)
    cli(work, "--use-local", "--replace-symlinks", "alias.local", fresh.name, success=False)
    pristine()
    # A chain through a selected link would redirect the source during commit.
    (work / "chain.local").symlink_to("external-new.local")
    cli(work, "--use-local", "--replace-symlinks", "chain.local", "external-new.local", success=False)
    pristine()
    # Do not overwrite another selected path's source snapshot during import.
    alias = work / "snapshot-alias.local"
    alias.symlink_to(peer / "regular-replace.local")
    cli(work, "--use-local", "--replace-symlinks", fresh.name, alias.name, "regular-replace.local", success=False)
    pristine()
    # A store's service directories are never importable data.
    hidden = work / "internal.local"
    hidden.symlink_to(alias.resolve().parent)
    cli(work, "--use-local", "--replace-symlinks", hidden.name, success=False)
    assert hidden.is_symlink()
    hidden.unlink()
    # The same source can be copied independently when it stays unchanged.
    cli(work, "--use-local", "--replace-symlinks", alias.name)
    assert alias.resolve() == entries / alias.name / ".stowaway" / alias.name
    assert alias.read_bytes() == old
    alias.write_bytes(b"independent snapshot")
    assert (peer / "regular-replace.local").read_bytes() == old
    # A glob can match both a valid file and a directory with the same basename.
    valid = work / "services/a/.env"
    valid.parent.mkdir(parents=True)
    valid.write_bytes(new)
    (work / "services/b/.env").mkdir(parents=True)
    report = cli(work, "--use-local", "services/**/.env")
    assert "services/b/.env" not in report and valid.is_symlink(), report
    assert (work / "services/b/.env").is_dir() and not (work / "services/b/.env").is_symlink()
    cli(work, "--use-local", "--use-local", fresh.name, success=False)
    pristine()
    cli(work, "-s", "default", "--use-local", "--replace-symlinks", fresh.name, *resolvable, resolvable[0])
    for name in resolvable + [fresh.name]:
        assert (work / name).is_symlink() and (work / name).resolve() == entries / name / ".stowaway" / name, name
    for name in ("regular-replace.local", "external-replace.local"):
        assert (peer / name).read_bytes() == new, name
    assert (work / "external-new.local").read_bytes() == new
    assert (work / "external-same.local").read_bytes() == old
    source.write_bytes(b"independent")
    assert (work / "external-new.local").read_bytes() == new
    (work / "external-replace.local").write_bytes(b"shared")
    assert (peer / "external-replace.local").read_bytes() == b"shared"
    assert source.read_bytes() == b"independent" and same.read_bytes() == old
    repeat = cli(work, "--use-local", "--replace-symlinks", *resolvable)
    assert repeat.strip() == "All 4 files are already linked", repeat

    # A negated class matches one character within a name, never a slash.
    for mount, content in ((work, "shared"), (peer, "private")):
        (mount / "cfg").mkdir()
        (mount / "cfg/x.local").write_text(content)
        (mount / "cfgAx.local").write_text(content)
    cli(work, "cfg/x.local", "cfgAx.local")
    pattern = "cfg[!0]x.local"
    item, = json.loads(cli(peer, "status", "--json", pattern))["files"]
    assert item["path"] == "cfgAx.local"
    diff = cli(peer, "diff", pattern)
    assert "cfgAx.local" in diff and "cfg/x.local" not in diff, diff
    for flags in [("--use-local", "--dry-run"), ("--use-shared", "--dry-run"), ("--use-shared",)]:
        report = json.loads(cli(peer, "--json", *flags, pattern))
        assert [item["path"] for item in report["results"]] == ["cfgAx.local"], report
        assert (peer / "cfg/x.local").read_text() == "private"
        assert not (peer / "cfg/x.local").is_symlink()
        assert (peer / "cfgAx.local").read_text() == ("private" if report["dryRun"] else "shared")

    # A trailing /** must select descendants only, even for stored paths.
    (work / "services/a/config.local").write_bytes(old)
    nested = work / "services/b/config.local/key.local"
    nested.parent.mkdir()
    nested.write_bytes(old)
    cli(work, "services/a/config.local", "services/b/config.local/key.local")
    private = peer / "services/a/config.local"
    private.parent.mkdir(parents=True)
    private.write_bytes(new)
    pattern = "services/*/config.local/**"
    item, = json.loads(cli(peer, "status", "--json", pattern))["files"]
    assert item["path"] == "services/b/config.local/key.local"
    for flags in [("--dry-run",), ()]:
        report = json.loads(cli(peer, "--use-shared", "--json", *flags, pattern))
        assert [item["path"] for item in report["results"]] == ["services/b/config.local/key.local"], report
        assert not private.is_symlink() and private.read_bytes() == new
    assert (peer / "services/b/config.local/key.local").samefile(nested)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        scenario(Path(tmp).resolve())
    print("--use-local, full-batch reporting, external import and shared snapshot overwrite passed.")
