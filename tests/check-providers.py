"""Check which rules belong to a working copy and which apply to a whole store."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config"),
               XDG_DATA_HOME=str(base / "data"), PATH="/usr/bin:/bin", GIT_CONFIG_NOSYSTEM="1")

    def cli(cwd, *args, code=0):
        result = subprocess.run([binary, *args], cwd=cwd, env=env, stdin=subprocess.DEVNULL, capture_output=True,
                                text=True, timeout=20)
        assert result.returncode == code, (args, result)
        return result.stdout + result.stderr

    a, b, git, plugin = (base / name for name in ("a", "b", "git", "workspace"))
    plugin.mkdir()
    project = "git/project/" + "a" * 32
    manifest = dict(name="workspace", resolver=["sh", "-c", 'cat "$0/.workspace/id" 2>/dev/null || exit 1'],
                    tracked=["true"], ignore={"files": [".localignore"]})
    for invalid in ("..", "a/b", "*.private", "a\\b", "a[1]"):
        (plugin / "plugin.yaml").write_text(json.dumps(dict(manifest, protected=[invalid])))
        assert "protected" in cli(base, "plugin", "add", plugin, code=2)

    manifest["protected"] = [".workspace", "state"]
    (plugin / "plugin.yaml").write_text(json.dumps(manifest))
    cli(base, "plugin", "add", plugin)
    cfg = base / "config/stowaway/stowaway.yaml"
    cfg.write_text('plugins: [workspace]\ndefault_links: ["**/*.private", "**/.env", "State/secret.private"]\n')
    for root in (a, b, git):
        subprocess.run(["git", "init", "-q", root], env=env, check=True)
    for root in (a, b):
        (root / ".workspace").mkdir()
        (root / ".workspace/id").write_text(json.dumps(dict(id=project, root=str(root))))
        (root / ".localignore").write_text(".env\n*.private\nsettings\nя.case\n")

    # An external resolver wins even inside Git. Only Git shortens its own IDs.
    (a / ".ENV").write_text("local")
    assert not json.loads(cli(a, "status", "--json", ".ENV"))["files"][0]["ignored"]
    (a / ".workspace/id").write_text(json.dumps(dict(id=project, root=str(a), ignoreCase=True)))
    assert json.loads(cli(a, "status", "--json", ".ENV"))["files"][0]["ignored"]
    assert json.loads(cli(a, "status", "--json", "Я.case"))["files"][0]["ignored"]
    assert project in cli(a, "status", ".ENV")
    for folder in ("State", "state-local"):
        (a / folder).mkdir()
        (a / folder / "secret.private").write_text("private")
    cli(a, "init")
    assert "stowaway" not in (a / ".git/config").read_text().lower()
    assert not (a / ".ENV").is_symlink()
    assert not (a / "State/secret.private").is_symlink()
    assert (a / "state-local/secret.private").is_symlink()
    for path in ("State/secret.private", "Sta*/secret.private", ".workspace/id", ".git/config", ".Stowaway/x"):
        assert "protected metadata" in cli(a, path, code=2)
    (a / "alias.private").symlink_to("State/secret.private")
    assert "protected metadata" in cli(a, "--replace-symlinks", "--use-local", "alias.private", code=2)
    assert (a / "alias.private").readlink() == Path("State/secret.private")

    # Git must still find a missing index entry under a different spelling.
    (git / "Key.private").write_text("tracked")
    subprocess.run(["git", "add", "Key.private"], cwd=git, env=env, check=True)
    (git / "Key.private").unlink()
    (git / ".gitignore").write_text("settings\n*.private\n")
    for value, expected in (("false", None), ("true", "Git")):
        subprocess.run(["git", "config", "core.ignoreCase", value], cwd=git, env=env, check=True)
        status = json.loads(cli(git, "status", "--json", "key.private"))
        assert status["files"][0].get("trackedBy") == expected

    # A name reserved by one provider can be ordinary data in another project.
    (git / "settings/state").mkdir(parents=True)
    (git / "settings/state/data").write_text("ordinary")
    cli(git, "./settings")
    (a / "settings").mkdir()
    (a / "settings/value").write_text("safe")
    cli(a, "./settings")
    cli(a, "storage", "clone", "default", "clean")
    cli(git, "storage", "switch", "clean")
    assert (git / "settings/state/data").read_text() == "ordinary"

    # A link can enter the index after sharing. It remains detachable.
    (git / "linked.private").write_text("private")
    cli(git, "linked.private")
    links = ["linked.private", "settings"]
    subprocess.run(["git", "add", "-f", "--", *links], cwd=git, env=env, check=True)
    items = json.loads(cli(git, "status", "--json", *links))["files"]
    assert {item["path"] for item in items} == set(links)
    for item in items:
        assert item["type"] == "linked" and item["trackedBy"] == "Git", item
        assert "error" not in item and "unlinkKeep" in item["actions"], item
    cli(git, "drop", "--keep", *links)
    assert not (git / "linked.private").is_symlink() and (git / "linked.private").read_text() == "private"
    assert not (git / "settings").is_symlink() and (git / "settings/state/data").read_text() == "ordinary"

    # Commands in the outer worktree must also respect the nested index.
    outer = base / "outer"
    nested = outer / "tools"
    nested.mkdir(parents=True)
    subprocess.run(["git", "init", "-q", outer], env=env, check=True)
    (outer / ".gitignore").write_text("*.private\n")
    missing = nested / "missing.private"
    missing.write_text("shared")
    cli(outer, "tools/missing.private")
    cli(outer, "drop", "--keep", "tools/missing.private")
    subprocess.run(["git", "init", "-q", nested], env=env, check=True)
    tracked = nested / "tracked.private"
    tracked.write_text("indexed")
    subprocess.run(["git", "add", "-f", tracked.name, missing.name], cwd=nested, env=env, check=True)
    tracked.write_text("local edits")
    missing.unlink()
    sibling = nested / "local.private"
    sibling.write_text("untracked")
    env["GIT_INDEX_FILE"] = str(outer / ".git/index")
    cli(outer, "init")
    del env["GIT_INDEX_FILE"]
    assert sibling.is_symlink() and not tracked.is_symlink() and tracked.read_text() == "local edits"
    assert not missing.exists() and not missing.is_symlink()
    for args in (("tools/tracked.private",), ("--restore-only", "tools/missing.private")):
        report = json.loads(cli(outer, "--json", *args, code=2))
        assert report["results"][0]["error"]["code"] == "tracked", report

    # Metadata can appear after a whole folder was shared.
    protected = a / "settings/state"
    protected.write_text("metadata")
    item = json.loads(cli(a, "status", "--json", "--literal", "settings", code=1))["files"][0]
    assert item["actions"] == ["unlink"] and "protected metadata" in item["error"]["message"]
    for flag in ("--keep", "--forget"):
        assert "protected metadata" in cli(a, "drop", flag, "settings", code=2)
    # Only the unrelated file is restorable. The folder must stay out of reminders.
    hook = cli(b, "shell-hook", "--check")
    assert "1 missing file" in hook, hook
    assert "protected metadata" in cli(b, "--restore-only", "./settings", code=2)
    assert not (b / "settings").exists()
    cli(b, "-s", "clean", "./settings")
    before = (b / "settings").readlink()
    assert "protected metadata" in cli(b, "storage", "switch", "default", code=2)
    assert (b / "settings").readlink() == before
    shared = protected.resolve()
    cli(a, "drop", "settings")
    assert not (a / "settings").is_symlink() and shared.read_text() == "metadata"
    (a / "settings").mkdir()
    (a / "settings/state").write_text("local")
    for flag in ("--use-local", "--use-shared"):
        assert "protected metadata" in cli(a, flag, "./settings", code=2)
    assert (a / "settings/state").read_text() == "local" and shared.read_text() == "metadata"


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
print("Provider checks passed")
