#!/usr/bin/env python3
"""Exercise forced imports and batch conflict reporting against two working copies."""
import os
from pathlib import Path
import subprocess
import tempfile

BINARY = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def scenario(base):
    work, peer, external = (base / name for name in ("work", "peer", "external"))
    for directory in (work, peer, external):
        directory.mkdir()
    for mount in (work, peer):
        (mount / ".gitignore").write_text("*.local\n.env\n")

    def cli(cwd, *args, success=True):
        env = dict(os.environ, XDG_CONFIG_HOME=str(base / "config"), XDG_DATA_HOME=str(base / "data"),
                   STOWAWAY_PROJECT_ID="fixture", STOWAWAY_PROJECT_ROOT=str(cwd))
        result = subprocess.run([BINARY, *args], cwd=cwd, env=env, text=True, capture_output=True, timeout=30)
        assert (result.returncode == 0) == success, (args, result)
        return result.stdout + result.stderr

    old, new = b"old-fixture\0", b"new-fixture\xff"
    for name in ("external-replace.local", "external-same.local", "regular-replace.local"):
        (work / name).write_bytes(old)
    cli(work, "add", "*.local")
    cli(peer, "sync")
    source = external / "source"
    source.write_bytes(new)
    same = external / "same"
    same.write_bytes(old)
    cli(work, "detach", "regular-replace.local")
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
    preview = cli(work, "add", *paths, success=False)
    assert preview.count(str(external) + "/") == 1, preview
    assert "From  " + str(external) + "/" in preview
    assert preview.count("To    ") == 1 and "No snapshots will be overwritten." in preview
    for name in paths:
        assert preview.count(name) == 1 and (work / name).resolve() == external / name, preview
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
    store = (peer / "regular-replace.local").resolve().parent

    def pristine():
        assert not fresh.is_symlink() and not (store / fresh.name).exists()
        assert not (store / "external-new.local").exists()
        for name in ("regular-replace.local", "external-replace.local"):
            assert (peer / name).is_symlink() and (peer / name).read_bytes() == old
        assert not (work / "regular-replace.local").is_symlink()
        assert (work / "external-replace.local").resolve() == source
        assert source.read_bytes() == new and same.read_bytes() == old

    report = cli(work, "add", fresh.name, *resolvable, *blocked, success=False)
    for name in resolvable + blocked:
        assert name in report, (name, report)
    assert report.startswith("Nothing added."), report
    blocked_section, effects = report.split("After resolving the blockers, --force would:")
    assert "Blocked even with --force:" in blocked_section
    for name in blocked:
        assert name in blocked_section, (name, report)
    overwrite, tail = effects.split("Create snapshots (1)")
    create, preserve = tail.split("Reuse identical snapshots (1)")
    assert "Overwrite existing snapshots (2)" in overwrite
    assert "external-replace.local" in overwrite and "regular-replace.local" in overwrite
    assert "Other linked working copies" in overwrite
    assert "external-new.local" in create and "external-same.local" in preserve
    assert report.count(str(store) + "/") == 1, report
    assert os.path.relpath(source, work) in report, report
    pristine()
    report = cli(work, "add", "--force", fresh.name, *resolvable, *blocked, success=False)
    for name in blocked:
        assert name in report, (name, report)
    pristine()
    for name in blocked:
        cli(work, "add", "--force", fresh.name, name, success=False)
        pristine()
    # Importing a selected source would replace the external target itself.
    (work / "alias.local").symlink_to(fresh.name)
    cli(work, "add", "--force", "alias.local", fresh.name, success=False)
    pristine()
    # A chain through a selected link would redirect the source during commit.
    (work / "chain.local").symlink_to("external-new.local")
    cli(work, "add", "--force", "chain.local", "external-new.local", success=False)
    pristine()
    # Do not overwrite another selected path's source snapshot during import.
    alias = work / "snapshot-alias.local"
    alias.symlink_to(peer / "regular-replace.local")
    cli(work, "add", "--force", fresh.name, alias.name, "regular-replace.local", success=False)
    pristine()
    # The same source can be copied independently when it stays unchanged.
    cli(work, "add", "--force", alias.name)
    assert alias.resolve() == store / alias.name
    assert alias.read_bytes() == old
    alias.write_bytes(b"independent snapshot")
    assert (peer / "regular-replace.local").read_bytes() == old
    # A glob can match both a valid file and a directory with the same basename.
    valid = work / "services/a/.env"
    valid.parent.mkdir(parents=True)
    valid.write_bytes(new)
    (work / "services/b/.env").mkdir(parents=True)
    report = cli(work, "add", "--force", "services/**/.env", success=False)
    assert "services/b/.env" in report and not valid.is_symlink(), report
    assert not (store / "services/a/.env").exists()
    cli(work, "add", "--force", "--force", fresh.name, success=False)
    pristine()
    cli(work, "add", "-s", "default", "--force", fresh.name, *resolvable, resolvable[0])
    for name in resolvable + [fresh.name]:
        assert (work / name).is_symlink() and (work / name).resolve() == store / name, name
    for name in ("regular-replace.local", "external-replace.local"):
        assert (peer / name).read_bytes() == new, name
    assert (work / "external-new.local").read_bytes() == new
    assert (work / "external-same.local").read_bytes() == old
    source.write_bytes(b"independent")
    assert (work / "external-new.local").read_bytes() == new
    (work / "external-replace.local").write_bytes(b"shared")
    assert (peer / "external-replace.local").read_bytes() == b"shared"
    assert source.read_bytes() == b"independent" and same.read_bytes() == old
    repeat = cli(work, "add", "--force", *resolvable)
    assert "Added: 0" in repeat and "Already linked: 4" in repeat, repeat


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        scenario(Path(tmp).resolve())
    print("Force add, full-batch reporting, external import and shared snapshot overwrite passed.")
