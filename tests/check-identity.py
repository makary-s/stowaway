"""Git identities and project merges in disposable local stores."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import uuid

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    data = base / "data/stowaway"
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config"),
               XDG_DATA_HOME=str(data.parent), PATH="/usr/bin:/bin", GIT_CONFIG_NOSYSTEM="1")

    def run(cwd, *args, code=0):
        proc = subprocess.run(args, cwd=cwd, env=env, stdin=subprocess.DEVNULL,
                              capture_output=True, text=True, timeout=20)
        assert proc.returncode == code, proc
        return proc.stdout

    def repo(name, origin=None):
        root = base / name
        run(base, "git", "init", "-q", root)
        (root / ".gitignore").write_text(".env\n.shared\n*.private\n")
        if origin:
            run(root, "git", "remote", "add", "origin", origin)
        return root

    def status(root):
        return json.loads(run(root, binary, "status", "--json"))

    def repository_id(root):
        return uuid.UUID(run(root, "git", "config", "--local", "--get", "stowaway.id").strip())

    def snapshots():
        return {p.relative_to(data): p.readlink() if p.is_symlink() else p.read_bytes()
                for p in data.rglob("*") if p.is_symlink() or p.is_file()}

    # Moving a repository preserves its files. Reusing the path does not.
    local = repo("local")
    (local / ".env").write_text("before move")
    run(local, binary, ".env")
    target = (local / ".env").readlink()
    project = target.parents[4]
    assert project.parent == data / "default" and project.name.startswith("git%2Fproject%2F")
    assert target == project / "v2/entries/.env/.stowaway/.env"
    assert status(local)["files"][0]["type"] == "linked"
    local_id = repository_id(local)
    moved = local.rename(base / "moved")
    assert status(moved)["files"][0]["type"] == "linked"
    assert (moved / ".env").readlink() == target
    assert not status(repo("local"))["files"]

    # Inspection records origin changes. Both addresses stay valid for
    # independent clones after the original copy removes its remote.
    first = "https://example.invalid/team/app.git"
    second = "git@example.invalid:team/new-app"
    run(moved, "git", "remote", "add", "origin", first)
    status(moved)
    run(moved, "git", "remote", "set-url", "origin", second)
    assert run(moved, binary, "show", "--shared", ".env") == "before move"
    run(moved, "git", "remote", "remove", "origin")
    assert repository_id(moved) == local_id
    for name, address in (("first", first), ("second", second)):
        clone = repo(name, address)
        run(clone, binary)
        assert repository_id(clone) != local_id
        assert (clone / ".env").samefile(target)

    # Reconcile two existing projects, preserving links on both sides.
    address = "https://example.invalid/team/merge"
    a, b = repo("a", address), repo("b")
    for root in (a, b):
        (root / ".env").write_text("identical")
        (root / ".shared").mkdir()
        (root / ".shared/item").write_text("same directory")
        key = root.name + ".private"
        (root / key).write_text(root.name)
        run(root, binary, ".env", ".shared/", key)
        assert (root / ".shared").readlink() == (root / ".env").readlink().parents[2] / ".shared/.stowaway/.shared"
    untouched = repo("untouched", address)
    run(untouched, binary)
    links = {root / key: (root / key).readlink() for root in (a, b, untouched) for key in (".env", ".shared")}
    run(b, "git", "remote", "add", "origin", address)
    before = snapshots()
    assert json.loads(run(b, binary, "status", "--json", code=2))["error"]
    preview = json.loads(run(b, binary, "--dry-run", "--json"))
    assert preview["projectMerge"] is True
    assert any(r["path"] == "a.private" and r["result"] == "planned" for r in preview["results"])
    assert snapshots() == before and not (b / "a.private").is_symlink()
    run(b, binary)
    assert all(path.readlink() == target for path, target in links.items())
    run(a, binary)
    for key in (".env", ".shared", "a.private", "b.private"):
        assert (a / key).samefile(b / key)
    for root in (a, b):
        assert {f["type"] for f in status(root)["files"]} == {"linked"}
    assert status(a)["project"]["id"] == status(b)["project"]["id"]

    # An atomic replacement must reach existing links, not just future ones.
    fresh = repo("fresh", address)
    (fresh / ".env").write_text("replaced")
    run(fresh, binary, "--use-local", ".env")
    run(fresh, binary)
    assert all((root / ".env").read_text() == "replaced" for root in (a, b))
    run(fresh, binary, "storage", "clone", "default", "experiment")
    run(fresh, binary, "storage", "switch", "experiment")
    assert not (fresh / ".shared").samefile(a / ".shared")
    run(a, binary, "drop", "--keep", "--forget", ".env", ".shared")
    for key in (".env", ".shared"):
        assert (a / key).exists() and not (a / key).is_symlink()
        assert (b / key).is_symlink() and not (b / key).exists()
        assert (fresh / key).exists()
    for root in (b, untouched):
        broken = {f["path"] for f in status(root)["files"] if "prune" in f["actions"]}
        assert broken == {".env", ".shared"}, broken
        run(root, binary, "--prune")
        assert not any((root / key).is_symlink() for key in broken)

    # Git project reconciliation refuses a whole directory and a separately
    # shared child even when both versions of the child have the same contents.
    address = "https://example.invalid/team/layout"
    folder, child = repo("folder", address), repo("child")
    for root in (folder, child):
        (root / ".shared").mkdir()
        (root / ".shared/item").write_text("same contents")
    run(folder, binary, ".shared/")
    run(child, binary, ".shared/item")
    run(child, "git", "remote", "add", "origin", address)
    before = snapshots()
    report = json.loads(run(child, binary, "--json", code=2))
    assert ".shared" in report["error"]["message"] and snapshots() == before

    # Two conflicting stores outside the selected subtree must block every
    # change, including the association itself. Never print the contents.
    conflict = "https://example.invalid/team/conflict"
    left, right = repo("left", conflict), repo("right")
    for root in (left, right):
        (root / "service").mkdir()
        (root / ".env").write_text("secret-" + root.name)
        run(root, binary, ".env")
        (root / "other").mkdir()
        (root / "other/token.private").write_text("secret-" + root.name)
        run(root / "other", binary, "-s", "experiment", "token.private")
    run(right, "git", "remote", "add", "origin", conflict)
    before = snapshots()
    for flags in (("--dry-run",), ()):
        report = json.loads(run(right / "service", binary, "--json", *flags, code=2))
        message = report["error"]["message"]
        for value in ("default", ".env", "experiment", "other/token.private"):
            assert value in message, report
        assert "secret-" not in message and snapshots() == before


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
