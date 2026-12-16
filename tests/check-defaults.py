"""Exercise pattern selection and restoration in disposable Git clones."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config"),
               XDG_DATA_HOME=str(base / "data"), PATH="/usr/bin:/bin", GIT_CONFIG_NOSYSTEM="1")
    cfg = base / "config/stowaway/stowaway.yaml"
    a, b = base / "a", base / "b"
    for repo in (a, b):
        subprocess.run(["git", "init", "-q", repo], env=env, check=True)
        subprocess.run(["git", "remote", "add", "origin", "https://example.invalid/team/project"],
                       cwd=repo, env=env, check=True)
        (repo / ".gitignore").write_text(".env\n.env.local\n*.private\n!public/.env\n")

    def cli(cwd, *args, code=0):
        result = subprocess.run([binary, *args], cwd=cwd, env=env, capture_output=True,
                                text=True, timeout=20)
        assert result.returncode == code, (args, result)
        return result.stdout + result.stderr

    for folder in ("services/app", "public", "other", ".hidden"):
        (a / folder).mkdir(parents=True)
    for name in (".env", "services/app/.env.local", "public/.env", ".hidden/.env", "private.private"):
        (a / name).write_text("local")
    (a / "other/.env").symlink_to(base / "outside")
    (base / "outside").write_text("external")
    (a / "shortcut").symlink_to(a / "services")
    help_text = cli(a, "--help")
    assert "stowaway .env" in help_text
    assert "stowaway.yaml" not in help_text
    assert cli(a, "help") == help_text
    env.pop("XDG_CONFIG_HOME")
    assert cli(a, "--help") == help_text
    assert cli(a, "config").startswith("Config: ~/.config/stowaway/stowaway.yaml\n")
    assert not (base / ".config").exists()
    env["XDG_CONFIG_HOME"] = str(base / "config")
    guide = cli(base, "config")
    assert "stowaway config --print-defaults" in guide
    defaults = cli(base, "config", "--print-defaults")
    assert guide == cli(base, "config", "--help") == cli(base, "help", "config")
    assert "~/config/stowaway/stowaway.yaml" in guide and "storage.directory" in guide
    assert not cfg.exists()
    git_config = (a / ".git/config").read_bytes()
    cli(a, "shell-hook", "--check")
    assert "services/app/.env.local" not in cli(a, "--dry-run")
    preview = cli(a, "init", "--dry-run")
    assert "Would share (2)" in preview, preview
    assert not cfg.exists() and not (base / "data").exists()
    assert (a / ".git/config").read_bytes() == git_config
    assert not (a / ".env").is_symlink()
    for args in [("init", ".env"), ("init", "-s", "default"), ("init", "--prune"),
                 ("init", "--use-local"), ("--use-local",), ("--use-shared",),
                 ("link", ".env"), ("unlink", ".env"), ("--auto",), ("init", "--yes=false"), ("init", "--yes", "--yes")]:
        cli(a, *args, code=2)
    assert not cfg.exists() and not (base / "data").exists()
    assert "No shared files" in cli(a, "status")
    assert not cfg.exists()
    start = cli(a)
    commands = [line.strip() for line in start.splitlines() if line.strip().startswith("stowaway ")]
    assert commands[:3] == ["stowaway init --dry-run", "stowaway init", "stowaway .env"]
    assert not (a / ".env").is_symlink() and not (a / "services/app/.env.local").is_symlink()
    report = cli(a / "services", "init")
    assert "Shared (1)" in report and "app/.env.local" in report, report
    original = cfg.read_text()
    assert defaults == original
    assert "stowaway init --dry-run" in guide and "default_links:" not in guide
    assert "default_links:" in original and "**/.env.local" in original
    assert not (a / ".env").is_symlink()
    cli(a)
    for flags in [("-s", "default"), ("--prune",)]:
        cli(a, *flags)
        assert not (a / ".env").is_symlink(), flags
    # A cleanup command must never start sharing an ordinary local file.
    cli(a, ".env", "--prune", code=2)
    assert not (a / ".env").is_symlink() and (a / ".env").read_text() == "local"
    cli(a, "*.private")
    assert not (a / ".env").is_symlink()
    assert (a / "private.private").is_symlink()
    cli(a, "init")
    assert (a / ".env").is_symlink() and (a / "services/app/.env.local").is_symlink()
    assert not (a / "public/.env").is_symlink() and not (a / ".hidden/.env").is_symlink()
    assert (a / "other/.env").readlink() == base / "outside"
    assert (base / "outside").read_text() == "external"
    (b / ".env.local").write_text("only here")
    hints = {line.strip() for line in cli(b, "status", "--type", "missing").splitlines()}
    assert "stowaway" in hints and "stowaway init" not in hints, hints
    assert "Linked (3)" in cli(b)
    assert (b / ".env").is_symlink() and not (b / ".env.local").is_symlink()
    cli(b, "drop", ".env")
    cli(b, ".env", "--prune", code=2)
    assert not (b / ".env").is_symlink()
    cli(b, "--prune")
    assert (b / ".env").is_symlink()
    cli(b, "drop", "--keep", ".env")
    cli(b)
    assert not (b / ".env").is_symlink()
    (b / ".env").write_text("different")
    cli(b, "init")
    assert (a / ".env").read_text() == "local" and (b / ".env").read_text() == "different"
    cli(b, "drop", "--forget", "private.private")
    broken = cli(a)
    assert "Issues 1" in broken and "--prune" in broken, broken
    assert (a / "private.private").is_symlink()
    assert cfg.read_text() == original
    variants = a / "variants"
    variants.mkdir()
    (variants / ".gitignore").write_text(".env.*\n")
    for name in ("development.local", "test.local", "production.local", "example", "production"):
        (variants / (".env." + name)).write_text("local")
    cli(variants, "init")
    assert {f.name for f in variants.iterdir() if f.is_symlink()} == {
        ".env.development.local", ".env.test.local", ".env.production.local"
    }
    configs = a / "configs"
    (configs / ".claude").mkdir(parents=True)
    (configs / ".gitignore").write_text("*\n!settings.local.yml\n")
    shared = ["config.local.toml", "compose.override.yml", "local.properties",
              "application-local.yaml", "appsettings.Local.json", "local.settings.json",
              "terraform.tfvars", "values-local.yaml", ".claude/settings.local.json"]
    private = ["settings.local.yml", "config.json", "service-account.json", "private.key"]
    for name in shared + private:
        (configs / name).write_text("fixture")
    cli(configs, "init")
    assert all((configs / name).is_symlink() for name in shared)
    assert all(not (configs / name).is_symlink() for name in private)

    app = a / "services/app"
    (app / ".gitignore").write_text("node_modules/\n.claude/\n")
    dependency = app / "node_modules/proposal-decimal"
    for folder in (app, dependency):
        (folder / ".claude").mkdir(parents=True)
        (folder / ".claude/settings.local.json").write_text("settings")
        (folder / ".env").write_text("local")
    cli(app, "init")
    assert (app / ".env").is_symlink()
    assert (app / ".claude/settings.local.json").is_symlink()
    cli(dependency, "init")
    assert not (dependency / ".env").is_symlink()
    assert not (dependency / ".claude/settings.local.json").is_symlink()
    cli(app, "node_modules/*/.env")
    assert (dependency / ".env").is_symlink()

    # A later ignore rule must not turn a tracked file into a sharing candidate.
    tracked = a / "tracked/.env"
    tracked.parent.mkdir()
    rules = tracked.parent / ".gitignore"
    rules.write_text("!.env\n")
    tracked.write_text("indexed")
    subprocess.run(["git", "add", "tracked/.env"], cwd=a, env=env, check=True)
    rules.write_text(".env\n")
    tracked.write_text("local edits")
    sibling = tracked.with_name(".env.local")
    sibling.write_text("private")
    cli(tracked.parent, ".env.local", ".env", code=2)
    assert not sibling.is_symlink()
    cli(tracked.parent, "init")
    assert sibling.is_symlink() and not tracked.is_symlink()
    assert tracked.read_text() == "local edits"

    # Another clone can share that path. Never overwrite or restore it in this index.
    peer = b / "tracked/.env"
    peer.parent.mkdir()
    peer.write_text("shared")
    cli(b, "tracked/.env")
    for mode in ("--use-shared", "--use-local"):
        report = json.loads(cli(a, "--json", mode, "tracked/.env", code=2))
        assert report["results"][0]["error"]["code"] == "tracked", report
    assert not tracked.is_symlink() and tracked.read_text() == "local edits"
    assert peer.read_text() == "shared"
    tracked.unlink()
    cli(tracked.parent)
    assert not tracked.is_symlink() and not tracked.exists()
    item = json.loads(cli(a, "status", "--json", "tracked/.env"))["files"][0]
    assert item["trackedBy"] == "Git" and not item["actions"] and not item["needsAttention"]
    assert subprocess.check_output(["git", "show", ":tracked/.env"], cwd=a, env=env) == b"indexed"

    cfg.write_text("default_links: []\n")
    new = a / "services/app/new.private"
    new.write_text("new")
    cli(a, "init")
    assert not new.is_symlink()
    cfg.write_text('default_links: ["services/**/*.private", "**/*.private"]\n')
    report = cli(a / "services/app", "init", "--dry-run")
    assert "Would share (1)" in report and not new.is_symlink(), report
    cli(a / "services/app", "init")
    assert new.is_symlink()
    cfg.write_text('default_links: ["../*.private"]\n')
    assert "../*.private" in cli(a, "init", code=2)
    cli(a, "-s", "default")
    cli(a)
    cli(a, "status")
    assert "../*.private" in cfg.read_text()
    # A typo cannot silently publish a file. Commands and paths can share names.
    with (a / ".gitignore").open("a") as rules:
        rules.write("\nstatsu\nstatus\ndrop\n")
    for name in ("statsu", "status", "drop"):
        (a / name).write_text("private")
    cli(a, "statsu", code=2)
    cli(a, "status")
    assert not (a / "statsu").is_symlink() and not (a / "status").is_symlink()
    cli(a, "./statsu", "status")
    cli(a, "--", "drop")
    cli(a, "drop", "--", code=2)
    assert all((a / name).is_symlink() for name in ("statsu", "status", "drop"))

    # Detaching the last link switches this subtree back to the default store.
    cfg.write_text(original)
    scope = a / "detached"
    scope.mkdir()
    kept = scope / ".env"
    kept.write_text("shared")
    cli(scope, "storage", "create", "dev")
    cli(scope, "-s", "dev", ".env")
    snapshot = kept.resolve()
    cli(scope, "drop", ".env", "--keep")
    kept.write_text("private")
    fresh = scope / ".env.local"
    fresh.write_text("new")
    cli(scope, "init")
    assert not kept.is_symlink() and kept.read_text() == "private"
    assert fresh.is_symlink() and snapshot.read_text() == "shared"
    peer_scope = b / "detached"
    peer_scope.mkdir()
    cli(peer_scope)
    assert (peer_scope / ".env.local").is_symlink() and not (peer_scope / ".env").exists()
    cli(scope, ".env")
    assert kept.is_symlink() and kept.resolve() != snapshot

    cfg.write_text("invalid: [")
    assert cli(base, "config", "--print-defaults") == defaults
    assert cli(base, "config") == guide and cfg.read_text() == "invalid: ["

    # Resolve symlinks before ".." in all config, ignore and storage roots.
    actual = base / "actual"
    (actual / "sub").mkdir(parents=True)
    (base / "alias").symlink_to(actual / "sub")
    env["XDG_CONFIG_HOME"] = str(base / "alias/../config")
    env["XDG_DATA_HOME"] = str(base / "alias/../data")
    (actual / "config/git").mkdir(parents=True)
    (actual / "config/git/ignore").write_text("xdg.txt\ncustom.txt\n")
    repo = base / "paths"
    subprocess.run(["git", "init", "-q", repo], env=env, check=True)
    for key in ("xdg.txt", "custom.txt", "home.txt"):
        (repo / key).touch()
    cli(repo, "xdg.txt")
    assert (repo / "xdg.txt").resolve().is_relative_to(actual / "data")
    config = actual / "config/stowaway/stowaway.yaml"
    config.write_text("storage: {directory: ~/alias/../safe}\n")
    cli(repo, "custom.txt")
    assert (repo / "custom.txt").resolve().is_relative_to(actual / "safe")
    env.pop("XDG_CONFIG_HOME")
    env.pop("XDG_DATA_HOME")
    env["HOME"] = str(base / "alias/..")
    (actual / ".config/git").mkdir(parents=True)
    (actual / ".config/git/ignore").write_text("home.txt\n")
    cli(repo, "home.txt")
    assert (repo / "home.txt").resolve().is_relative_to(actual / ".local/share")


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
