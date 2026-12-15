"""Run setup with real terminal input and isolated user state."""
import errno
import fcntl
import hashlib
import json
import os
from pathlib import Path
import pty
import select
import signal
import subprocess
import tempfile

binary = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def exercise(base):
    tools = base / "bin"
    tools.mkdir()
    (tools / "stowaway").symlink_to(binary)
    env = dict(os.environ, HOME=str(base), XDG_CONFIG_HOME=str(base / "config"), XDG_DATA_HOME=str(base / "data"),
               PATH=f"{tools}:/usr/bin:/bin", GIT_CONFIG_NOSYSTEM="1", NO_COLOR="1")
    cfg = base / "config/stowaway/stowaway.yaml"
    repo = base / "repo"
    repo.mkdir()

    def run(*args, cwd=repo, code=0, **extra):
        p = subprocess.run(args, cwd=cwd, env={**env, **extra}, capture_output=True, text=True, timeout=20)
        assert p.returncode == code, p
        return p.stdout

    def terminal(answers, *flags, cwd=repo, code=0):
        master, slave = pty.openpty()
        process = subprocess.Popen([binary, "init", *flags], stdin=slave, stdout=slave, stderr=slave, cwd=cwd, env=env)
        os.close(slave)
        pending = iter(answers)
        transcript = b""
        count = 0
        try:
            while True:
                assert select.select([master], [], [], 15)[0], transcript
                try:
                    data = os.read(master, 8192)
                except OSError as err:
                    if err.errno == errno.EIO:
                        break
                    raise
                if not data:
                    break
                transcript += data
                if transcript.count(b"[y/N]") > count:
                    count += 1
                    answer = next(pending, "unexpected")
                    assert answer != "unexpected", transcript
                    if callable(answer):
                        answer = answer()
                    if answer is None:
                        process.send_signal(signal.SIGINT)
                    else:
                        os.write(master, (answer + "\n").encode())
            assert process.wait(timeout=5) == code and count == len(answers), transcript
            return transcript.decode()
        finally:
            os.close(master)
            if process.poll() is None:
                process.kill()
                process.wait()

    def executable(path, script):
        path.write_text("#!/bin/sh\n" + script)
        path.chmod(0o755)

    run("git", "init", "-q")
    run("git", "remote", "add", "origin", "https://example.invalid/team/project")
    (repo / ".gitignore").write_text(".env\n.env.local\n")
    run("git", "add", ".gitignore")
    run("git", "-c", "user.email=fixture@example.invalid", "-c", "user.name=Fixture", "commit", "-qm", "initial")
    (repo / ".env").write_text("private")
    batch = (binary, "init", "--yes", "--json")
    run(*batch, cwd=base, code=2)
    assert not cfg.parent.exists()
    preview = json.loads(run(*batch, "--dry-run"))
    assert preview["integrations"] == [{"name": "git.worktree", "result": "planned"}]
    assert not cfg.parent.exists() and not (repo / ".env").is_symlink()
    cfg.parent.mkdir(parents=True)
    cfg.write_text("default_links: ['../bad']\n")
    run(*batch, code=2)
    cfg.write_text('ignore:\n  command: ["echo", ".env"]\n')
    assert "integrations" not in json.loads(run(*batch))
    cfg.write_text(run(binary, "config", "--print-defaults"))
    assert "integrations" not in json.loads(run(*batch, PATH=env["PATH"] + ":."))
    assert "integrations" not in json.loads(run(binary, "init", "--json"))
    assert (repo / ".env").is_symlink()
    (repo / ".env.local").write_text("local")
    first = terminal(["no", None], code=130)
    assert first.index("git.worktree") < first.index(".bashrc")
    assert not (repo / ".env.local").is_symlink()

    def exclude_secrets():
        cfg.write_text("default_links: []\n")
        return "no"

    assert ".bashrc" in terminal([exclude_secrets])
    assert not (repo / ".env.local").is_symlink()
    cfg.write_text(run(binary, "config", "--print-defaults"))
    terminal([])
    assert (repo / ".env.local").is_symlink()
    # An explicit refusal survives --yes, including in another linked checkout.
    sibling = base / "sibling"
    run("git", "worktree", "add", "-q", "--detach", sibling)
    assert not (sibling / ".env").exists()
    assert "integrations" not in json.loads(run(*batch, cwd=sibling))
    assert (sibling / ".env").samefile(repo / ".env")

    # A separate clone with the same origin has an independent Git answer.
    other = base / "other"
    run("git", "init", "-q", other)
    run("git", "remote", "add", "origin", "https://example.invalid/team/project", cwd=other)
    executable(tools / "code", 'test "$1" = --list-extensions || touch "$HOME/unwanted"\n')
    assert "VS Code" in terminal(["no"], "--yes", cwd=other)
    assert any("git.worktree" in row and "Installed" in row for row in run(binary, "integrations", cwd=other).splitlines())
    run(binary, "integrations", "remove", "git.worktree", cwd=other)
    assert "integrations" not in json.loads(run(*batch, cwd=other))
    assert not (base / ".bashrc").exists() and not (base / "unwanted").exists()

    # Migrate an old path-based answer once. Moving the repository keeps the
    # decision, and an unrelated replacement at the old path can opt in.
    legacy = base / "legacy"
    run("git", "init", "-q", legacy)
    digest = hashlib.sha256(os.fsencode(legacy / ".git")).hexdigest()
    (cfg.parent / "answered" / ("git.worktree-" + digest)).touch()
    assert "integrations" not in json.loads(run(*batch, cwd=legacy))
    moved = legacy.rename(base / "moved")
    assert "integrations" not in json.loads(run(*batch, cwd=moved))
    run("git", "init", "-q", legacy)
    preview = json.loads(run(*batch, "--dry-run", cwd=legacy))
    assert preview["integrations"] == [{"name": "git.worktree", "result": "planned"}]

    third = base / "third"
    run("git", "init", "-q", third)
    with (base / "data/stowaway/.stowaway/writer.lock").open("r+") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        partial = json.loads(run(*batch, cwd=third, code=1))
        assert partial["integrations"] == [{"name": "git.worktree", "result": "installed"}]
        assert partial["error"] and not partial["results"]
        run(*batch, cwd=third, code=2)
    assert any("git.worktree" in row and "Installed" in row for row in run(binary, "integrations", cwd=third).splitlines())
    run(binary, "integrations", "remove", "git.worktree", cwd=third)

    # Newly installed plugins become eligible. Missing prerequisites and failed
    # installation attempts must not consume the question.
    plugin = base / "plugin"
    driver = plugin / "integrations/worktree"
    driver.parent.mkdir(parents=True)
    (plugin / "plugin.yaml").write_text(json.dumps({
        "name": "new.vcs", "resolver": ["false"], "tracked": ["true"], "ignore": {"files": [".ignore"]},
    }))
    executable(driver, '''case "$1" in
    status) [ -e "$HOME/ready" ] || exit 3; test -f "$HOME/registered" ;;
    install) [ -e "$HOME/fail" ] && exit 2; touch "$HOME/registered" ;;
    remove) rm -f "$HOME/registered" ;;
esac
''')
    run(binary, "plugin", "add", plugin)
    terminal([])
    (base / "ready").touch()
    run(binary, "storage", "clone", "default", "experiment")
    run(binary, "storage", "switch", "experiment", cwd=sibling)
    (repo / ".env").unlink()
    (repo / ".env").symlink_to((sibling / ".env").resolve())
    assert "Several stores" in json.loads(run(*batch, code=2))["error"]["message"]
    assert not (base / "registered").exists()
    (repo / ".env").unlink()
    (base / "fail").touch()
    report = json.loads(run(*batch, code=1))
    assert report["integrations"][0]["result"] == "failed"
    assert (repo / ".env").is_symlink()
    (base / "fail").unlink()
    assert "new.vcs.worktree" in terminal(["yes"])
    assert (base / "registered").exists()
    run(binary, "integrations", "remove", "new.vcs.worktree")
    run(binary, "plugin", "remove", "new.vcs")
    run(binary, "plugin", "add", plugin)
    terminal([])
    assert not (base / "registered").exists()


with tempfile.TemporaryDirectory() as tmp:
    exercise(Path(tmp).resolve())
