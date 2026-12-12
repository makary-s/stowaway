#!/usr/bin/env python3
"""Exercise real POSIX signals against the native CLI in disposable working trees."""
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time

BINARY = Path(os.environ.get("STOWAWAY_BINARY", Path(__file__).resolve().parents[1] / "dist/stowaway")).resolve()


def await_state(process, predicate):
    deadline = time.monotonic() + 30
    while not predicate():
        if process.poll() is not None:
            raise AssertionError(process.communicate())
        if time.monotonic() >= deadline:
            raise AssertionError("writer did not reach expected state")
        time.sleep(0.001)


def interrupt_discovery(base):
    work = base / "work"
    config = base / "config/stowaway"
    config.mkdir(parents=True)
    work.mkdir()
    # Synchronize with the configured rules provider (the last subprocess before
    # discovery), then interrupt while the native CLI traverses a real tree.
    marker = base / "provider.pid"
    provider = base / "rules.py"
    provider.write_text("import os\nfrom pathlib import Path\n"
                        + f"Path({str(marker)!r}).write_text(str(os.getpid()))\n"
                        + "print('.env')\n")
    (config / "stowaway.yaml").write_text(json.dumps({"ignore": {"command": [sys.executable, str(provider)]}}))
    sample = work / "original/.env"
    sample.parent.mkdir()
    sample.write_text("fixture")
    for i in range(1536):
        (work / f"service-{i}").mkdir()
    env = dict(os.environ, XDG_CONFIG_HOME=str(config.parent), XDG_DATA_HOME=str(base / "data"),
               STOWAWAY_PROJECT_ID="fixture", STOWAWAY_PROJECT_ROOT=str(work))
    proc = subprocess.Popen([BINARY, "add", "**/.env"], cwd=work, env=env, stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, text=True)
    try:
        await_state(proc, lambda: marker.exists() and marker.stat().st_size)
        pid = int(marker.read_text())

        def provider_exited():
            try:
                os.kill(pid, 0)
                return False
            except ProcessLookupError:
                return True

        await_state(proc, provider_exited)
        proc.send_signal(signal.SIGINT)
        stdout, stderr = proc.communicate(timeout=30)
        assert proc.returncode in (-signal.SIGINT, 130), (proc.returncode, stdout, stderr)
        assert not (base / "data/stowaway/.stowaway").exists()
        assert not sample.is_symlink() and sample.read_text() == "fixture"
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()


def scenario(base, sig, during_write):
    work = base / "work"
    work.mkdir(parents=True)
    env = dict(os.environ, XDG_CONFIG_HOME=str(base / "config"), XDG_DATA_HOME=str(base / "data"),
               STOWAWAY_PROJECT_ID="fixture", STOWAWAY_PROJECT_ROOT=str(work))
    lock = base / "data/stowaway/.stowaway/writer.lock"
    (work / ".gitignore").write_text("*.local\n")
    files = [work / f"part-{i:04d}.local" for i in range(256)]
    for path in files:
        path.write_text(path.name)
    other = work / "other.local"
    other.write_text("second writer")

    def add(pattern):
        return subprocess.run([BINARY, "add", pattern], cwd=work, env=env, capture_output=True,
                              text=True, timeout=30)

    proc = subprocess.Popen([BINARY, "add", "**/part-*.local"], cwd=work, env=env,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    try:
        # The first link proves that validation finished and commit started.
        # In a fresh store the lock file appears only after glob expansion.
        await_state(proc, files[0].is_symlink if during_write else lock.is_file)
        proc.send_signal(signal.SIGSTOP)
        _, status = os.waitpid(proc.pid, os.WUNTRACED)
        assert os.WIFSTOPPED(status), status
        if during_write:
            assert not files[-1].is_symlink(), "entire batch finished before interruption"
            # Glob misses are resolved without taking the stopped writer's lock.
            miss = add("**/does-not-exist")
            assert miss.returncode and "No files match glob" in miss.stderr, miss
            contender = add("other.local")
            assert contender.returncode and "lock" in contender.stderr.lower(), contender
            assert not other.is_symlink()
        else:
            assert not files[0].is_symlink(), "writer already committed before cancellation"
        proc.send_signal(sig)
        if sig != signal.SIGKILL:
            proc.send_signal(signal.SIGCONT)
        stdout, stderr = proc.communicate(timeout=30)
        linked = {path.name for path in files if path.is_symlink()}
        if sig == signal.SIGKILL:
            assert proc.returncode == -signal.SIGKILL, (stdout, stderr)
        else:
            assert proc.returncode == 128 + sig, (proc.returncode, stdout, stderr)
            if during_write:
                reported = {line.strip() for line in stdout.splitlines() if line.startswith("  ")}
                assert reported == linked, (stdout, linked)
        if not during_write:
            assert not linked, linked
        # The second CLI must acquire the lock without any local cleanup.
        assert add("other.local").returncode == 0
        retry = add("**/part-*.local")
        assert retry.returncode == 0, retry
        for path in files:
            assert path.is_symlink() and path.read_text() == path.name, path
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp:
        interrupt_discovery(Path(temp) / "discovery")
        for index, (sig, writing) in enumerate([(signal.SIGINT, False), (signal.SIGINT, True),
                                                (signal.SIGTERM, True), (signal.SIGKILL, True)]):
            scenario(Path(temp) / str(index), sig, writing)
    print("Preflight cancellation, unlocked discovery, live writer exclusion, partial report, and crash retry passed.")
