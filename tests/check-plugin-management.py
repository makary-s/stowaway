"""Install and manage plugins in an isolated user config outside a project."""
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config"),
               XDG_DATA_HOME=str(base / "data"), PATH="/usr/bin:/bin")
    cfg = base / "config/stowaway/stowaway.yaml"
    installed = cfg.parent / "plugins"

    def cli(*args, fail=False):
        result = subprocess.run([binary, "plugin", *args], env=env, cwd=base,
                                text=True, capture_output=True, timeout=10)
        assert result.returncode == (2 if fail else 0), (args, result)
        return result.stdout + result.stderr

    def plugin(name):
        folder = base / f"source for {name}"
        folder.mkdir()
        (folder / "plugin.yaml").write_text(f'name: {name}\nresolver: ["./resolve"]\ntracked: ["true"]\n')
        (folder / "resolve").write_text('#!/bin/sh\ntouch "$HOME/invoked"\nexit 1\n')
        (folder / "resolve").chmod(0o755)
        return folder

    a, b = plugin("alpha"), plugin("beta")
    assert "Built-in" in cli() and not cfg.exists()
    (base / "sources").mkdir()
    (base / "sources/alias").symlink_to(b)
    assert "Disabled" in cli("add", "sources/alias/../" + a.name, "--disabled")
    assert "Disabled" in cli()
    (a / "nested").mkdir()
    (a / "nested/file").write_text("new")
    assert "Updated plugin alpha" in cli("add", a)
    assert (installed / "alpha/nested/file").read_text() == "new"
    assert "Disabled" in cli()
    cli("add", a, "--disabled", fail=True)
    cli("enable", "alpha")
    assert "plugins: [alpha]" in cfg.read_text()
    cli("add", b)
    report = cli()
    assert report.index("alpha") < report.index("beta") < report.index("git")
    before = cfg.read_bytes()
    cli("add", a)
    assert cfg.read_bytes() == before
    (a / "resolve").chmod(0o644)
    cli("add", a, fail=True)
    assert os.access(installed / "alpha/resolve", os.X_OK) and cfg.read_bytes() == before
    (a / "resolve").chmod(0o755)
    (a / "unsafe-link").symlink_to(base)
    cli("add", a, fail=True)
    (a / "unsafe-link").unlink()
    cli("remove", "../alpha", fail=True)
    cli("remove", "git", fail=True)
    cli("remove", installed / "alpha", fail=True)
    cli("add", installed / "alpha", fail=True)
    other = '# Config\ndefault_links: ["**/.env"] # keep\n'
    target = base / "personal.yaml"
    cfg.rename(target)
    cfg.symlink_to(target)
    target.write_text('plugins: [alpha, beta] # order\n' + other)
    cli("disable", "alpha")
    assert cfg.is_symlink() and target.read_text() == 'plugins: [beta] # order\n' + other
    cli("enable", "alpha")
    assert target.read_text() == 'plugins: [beta, alpha] # order\n' + other
    target.write_text('plugins: # order\n  - beta\n  - alpha # note\n' + other)
    cli("disable", "beta")
    assert target.read_text() == 'plugins: # order\n  - alpha # note\n' + other
    cli("enable", "beta")
    assert target.read_text() == 'plugins: # order\n  - alpha # note\n  - beta\n' + other
    cli("remove", "alpha")
    cli("remove", "beta")
    assert not (installed / "alpha").exists() and (a / "resolve").is_file()
    assert target.read_text().endswith(other) and "# note" in target.read_text()
    assert "alpha" not in cli()
    target.write_text('plugins: [missing]\n' + other)
    assert "Missing" in cli()
    cli("disable", "missing")
    assert not (base / "invoked").exists()
    assert not (base / "data").exists()


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
