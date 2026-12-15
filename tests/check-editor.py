"""Protect editor actions against stale selections, partial failure and glob expansion."""
import base64
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

from fixture import environment

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    env = environment(base)
    env["HOME"] = str(base)
    first, second = base / "first", base / "second"
    for folder in (first, second):
        folder.mkdir()
        (folder / ".gitignore").write_text("*.private\n")
    config = base / "config/stowaway/stowaway.yaml"
    with config.open("a") as out:
        out.write('default_links: ["**/*.private"]\n')

    def cli(folder, command, *args, code=0):
        proc = subprocess.run([binary, command, "--json", *args], env=env, cwd=folder,
                              capture_output=True, timeout=15)
        assert proc.returncode == code, (command, args, proc)
        reply = json.loads(proc.stdout)
        assert reply["schemaVersion"] == 1
        if command != "show":
            assert b"secret_" not in proc.stdout + proc.stderr
        return reply

    names = ["-a[1].private", "-a1.private", "new file.private", "blocked.private"]
    for name in names:
        (first / name).write_bytes(b"secret_shared")
    cli(first, "--literal", "--", *names)
    missing = cli(second, "status", "--issues", "--type", "missing")["files"]
    assert {f["path"] for f in missing if f["actions"] == ["restore"]} == set(names)
    (second / names[2]).write_bytes(b"secret_shared")
    (second / names[3]).mkdir()
    (second / "unrelated.private").write_bytes(b"secret_auto")
    restore = ["--restore-only", "--literal", "--", names[0], *names[2:]]
    preview = cli(second, "--dry-run", *restore, code=1)
    assert preview["dryRun"] and not (second / names[0]).exists()
    reply = cli(second, *restore, code=1)
    assert {r["path"]: r["result"] for r in reply["results"]} == {
        names[0]: "changed", names[2]: "unchanged", names[3]: "failed"}
    local = second / names[0]
    assert local.is_symlink() and not (second / names[1]).exists()
    assert not (second / names[2]).is_symlink() and not (second / "unrelated.private").is_symlink()
    assert cli(second, "status", "--literal", "--", "-a*.private")["files"][0]["actions"] == []
    cli(second, "drop", "--keep", "--", names[0])
    assert not local.is_symlink()
    local.write_bytes(b"secret_local")
    shared = first / names[0]
    for direction, changed in [("--use-shared", local), ("--use-local", shared)]:
        before = cli(second, "show", "--shared", "--", names[0])
        assert base64.b64decode(before["content"]) == shared.read_bytes()
        assert before["localHash"] == hashlib.sha256(local.read_bytes()).hexdigest()
        changed.write_bytes(changed.read_bytes() + b"!")
        contents = local.read_bytes(), shared.read_bytes()
        result = cli(second, direction, "--expect", before["version"], "--", names[0], code=2)
        assert result["results"][0]["error"]["code"] == "stale_version"
        assert not local.is_symlink() and contents == (local.read_bytes(), shared.read_bytes())
        version = cli(second, "show", "--shared", "--", names[0])["version"]
        cli(second, direction, "--expect", version, "--", names[0])
        expected = contents[1] if direction == "--use-shared" else contents[0]
        assert local.is_symlink() and shared.read_bytes() == expected
        cli(second, "drop", "--keep", "--", names[0])
    cli(second, "--literal", "--prune", "--", names[0], code=2)
    assert not local.is_symlink()
    local.rename(second / "target")
    local.symlink_to("target")
    info = cli(second, "status", "--literal", "--", names[0])["files"][0]
    comparison = cli(second, "show", "--shared", "--", names[0])
    assert comparison["target"] == info["target"] == "target"
    local.unlink()
    (second / "target").rename(local)
    regular = cli(second, "show", "--shared", "--", names[0])
    assert "target" not in regular and regular["version"] != comparison["version"]
    # The target shown in the confirmation must still be the target at import.
    external = second / "external.private"
    external.symlink_to(first / ".gitignore")
    info = cli(second, "status", "--literal", external.name)["files"][0]
    external.unlink()
    external.symlink_to(first / names[0])
    args = ["--use-local", "--replace-symlinks", "--expect", info["importVersion"], "--", external.name]
    failure = cli(second, *args, code=2)["results"][0]
    assert failure["error"]["code"] == "stale_version"
    assert external.readlink() == first / names[0]
    assert cli(second, "--restore-only", code=2)["error"]
    assert cli(second, "status", "--bad-option", code=2)["error"]["code"] == "invalid_arguments"


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
