#!/usr/bin/env python3
"""Publish into connected Git worktrees and a separate clone with distinct sync policies."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'


def cli(root, *args, fail=False):
    run = subprocess.run([binary, *args, '--json'], cwd=root, input='',
                         capture_output=True, text=True)
    assert (run.returncode != 0) == fail, (root, args, run.stdout, run.stderr)
    return json.loads(run.stdout)


def mode(root, value, source):
    config = cli(root, 'config', 'sync')
    assert (config['mode'], config['source']) == (value, source), config


def result(report, path):
    return next(row for row in report['results'] if row['path'] == path)


def delivery(report, root, path):
    return next(row for row in report['deliveries']
                if row['root'] == str(root) and row['path'] == path)


def git(root, *args):
    subprocess.run(['/usr/bin/git', *args], cwd=root, check=True)


with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    cache = base/'cache'
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), XDG_CACHE_HOME=str(cache),
                      GIT_CONFIG_NOSYSTEM='1')
    sender, manual, safe, auto, unknown = (base/name for name in
                                          ('sender', 'manual', 'safe', 'auto', 'unknown'))
    sender.mkdir()
    git(sender, 'init', '-q')
    origin = 'https://example.org/team/project'
    git(sender, 'remote', 'add', 'origin', origin)
    (sender/'.gitignore').write_text('.env\n*.local\nskills\n')
    git(sender, 'add', '.gitignore')
    git(sender, '-c', 'user.name=Test', '-c', 'user.email=test@example.org',
        'commit', '-qm', 'ignored paths')
    for wt in (manual, safe, unknown):
        git(sender, 'worktree', 'add', '-q', '--detach', wt)
    git(base, 'clone', '-q', '--no-local', sender, auto)
    git(auto, 'remote', 'set-url', 'origin', origin)

    mode(sender, 'safe', 'default')
    cli(sender, 'config', '--global', 'sync', 'auto')
    mode(sender, 'auto', 'global')
    cli(sender, 'config', 'sync', 'manual')
    mode(sender, 'manual', 'local')
    cli(sender, 'config', '--unset', 'sync')
    mode(sender, 'auto', 'global')
    cli(safe, 'config', 'sync', 'safe')
    cli(sender, 'config', '--global', 'sync', 'safe')
    mode(sender, 'safe', 'global')
    cli(sender, 'config', '--global', 'sync', 'auto')
    mode(safe, 'safe', 'local')
    cli(manual, 'config', 'sync', 'manual')
    cli(sender, 'config', 'sync', 'manual')
    mode(unknown, 'auto', 'global')
    assert not (unknown/'.env').exists()
    assert not (base/'data').exists()

    initial = 'port=1\nname=test\nlog=off\n'
    incoming = initial.replace('port=1', 'port=2')
    local = initial.replace('log=off', 'log=on')
    (sender/'.env').write_text(initial)
    (sender/'skills').mkdir()
    (sender/'skills/removed').write_text('old')
    (sender/'skills/kept').write_text('keep')
    (sender/'other.local').write_text('untouched')
    cli(sender, 'add', '.env', 'skills', 'other.local')
    cli(unknown, 'init', '--dry-run')
    cli(unknown, 'status')
    cli(unknown, 'diff')
    cli(unknown, 'config')
    assert not (unknown/'.env').exists()
    cli(safe, 'init')
    cli(manual, 'init')
    cli(auto, 'init')
    mode(auto, 'auto', 'global')
    cli(auto, 'init', '--sync=auto')
    cli(auto, 'init')
    mode(auto, 'auto', 'local')
    mode(manual, 'manual', 'local')

    # A clean merge retains local differences and updates the base to the publication.
    (auto/'.env').write_text(local)
    (sender/'.env').write_text(incoming)
    (sender/'other.local').write_text('outside selection')
    report = cli(sender, 'push', '.env')
    assert result(report, '.env')['published']
    for wt, policy in ((safe, 'safe'), (auto, 'auto')):
        assert delivery(report, wt, '.env')['mode'] == policy, report
        assert (wt/'other.local').read_text() == 'untouched'
    assert (manual/'.env').read_text() == initial
    assert (safe/'.env').read_text() == incoming
    assert (auto/'.env').read_text() == incoming.replace('log=off', 'log=on')
    assert result(cli(auto, 'status', '.env'), '.env')['status'] == 'modified'
    assert not (unknown/'.env').exists()
    cli(manual, 'pull', '.env')
    assert (manual/'.env').read_text() == incoming

    # Overlapping edits leave the local text intact, even on a retry without a base.
    (auto/'.env').write_text('port=local\nname=test\nlog=off\n')
    (safe/'.env').write_text('local only')
    (sender/'.env').write_text('port=3\nname=test\nlog=off\n')
    report = cli(sender, 'push', '.env')
    assert result(report, '.env')['published']
    assert delivery(report, auto, '.env').get('error') or delivery(report, auto, '.env')['status'] == 'conflict'
    cli(sender, 'push', '.env')
    assert (auto/'.env').read_text() == 'port=local\nname=test\nlog=off\n'
    assert (safe/'.env').read_text() == 'local only'
    cli(auto, 'restore', '.env')
    cli(safe, 'restore', '.env')

    # A new item after add, a missing copy and a private file have different outcomes.
    for name in ('new.local', 'private.local'):
        (sender/name).write_text('published')
    (auto/'private.local').write_text('private')
    cli(sender, 'add', 'new.local', 'private.local')
    (safe/'.env').unlink()
    (auto/'.env').unlink()
    report = cli(sender, 'push', '.env', 'new.local', 'private.local')
    assert not any(row.get('published') for row in report['results'])
    assert (auto/'new.local').read_text() == 'published'
    assert (auto/'.env').read_bytes() == (sender/'.env').read_bytes()
    assert (auto/'private.local').read_text() == 'private'
    assert not (safe/'.env').exists() and not (safe/'new.local').exists()
    assert not (manual/'new.local').exists()

    # Publish a directory deletion and leave auto offline. Replay only to auto.
    offline = base/'offline'
    auto.rename(offline)
    (sender/'skills/removed').unlink()
    cli(sender, 'push', 'skills')
    assert not auto.exists() and not (safe/'skills/removed').exists()
    assert (manual/'skills/removed').exists()
    assert (offline/'skills/removed').exists()
    offline.rename(auto)
    cli(sender, 'push', 'skills')
    assert not (auto/'skills/removed').exists()
    assert (auto/'skills/kept').read_text() == 'keep'

    # A sender conflict must not suppress a successful sibling or cause its own delivery.
    (manual/'other.local').write_text('other publisher')
    cli(manual, 'push', 'other.local')
    (auto/'other.local').unlink()
    (auto/'new.local').unlink()
    (sender/'skills/kept').write_text('changed')
    report = cli(sender, 'push', 'skills', 'new.local', 'other.local', fail=True)
    assert result(report, 'other.local')['error']
    assert result(report, 'skills')['published']
    assert not (auto/'other.local').exists()
    assert (auto/'new.local').read_text() == 'published'
    assert (safe/'skills/kept').read_text() == 'changed'
    assert (auto/'skills/kept').read_text() == 'changed'

    cli(sender, 'link', 'on', 'skills')
    assert (safe/'skills').is_symlink() and (auto/'skills').is_symlink()
    assert not (manual/'skills').is_symlink()
    cli(auto, 'link', 'pause', 'skills')
    (auto/'skills/kept').write_text('paused')
    cli(sender, 'link', 'off', '--yes', 'skills')
    assert not (safe/'skills').is_symlink() and (safe/'skills/kept').read_text() == 'changed'
    assert (auto/'skills/kept').read_text() == 'paused'
    assert result(cli(auto, 'status', 'skills'), 'skills')['status'] == 'paused'

    # Resolve unbound paths against the receiver's default and respect existing bindings.
    (sender/'distinct.local').write_text('personal')
    cli(sender, 'add', '--store=personal', 'distinct.local')
    (manual/'distinct.local').write_text('work')
    cli(manual, 'add', 'distinct.local')
    cli(sender, 'push', '--store=personal', 'distinct.local')
    assert not (auto/'distinct.local').exists()
    cli(auto, 'pull', 'distinct.local')
    (sender/'distinct.local').write_text('new personal')
    cli(sender, 'push', '--store=personal', 'distinct.local')
    assert (auto/'distinct.local').read_text() == 'work'

    if os.geteuid() != 0:
        auto.chmod(0o500)
        try:
            (sender/'new.local').write_text('write denied')
            report = cli(sender, 'push', 'new.local')
            assert result(report, 'new.local')['published']
            assert delivery(report, auto, 'new.local')['error']
            assert (auto/'new.local').read_text() == 'published'
        finally:
            auto.chmod(0o700)

    # The cached address alone must not authorize delivery to a replacement checkout.
    auto.rename(offline)
    git(base, 'clone', '-q', '--no-local', sender, auto)
    git(auto, 'remote', 'set-url', 'origin', origin)
    (sender/'new.local').write_text('next')
    cli(sender, 'push', 'new.local')
    assert not (auto/'new.local').exists()
    assert (offline/'new.local').read_text() == 'published'
    shutil.rmtree(cache)
    (sender/'skills/kept').write_text('manual recovery')
    cli(sender, 'push', 'skills')
    assert (safe/'skills/kept').read_text() == 'changed'
    cli(safe, 'pull', 'skills')
    assert (safe/'skills/kept').read_text() == 'manual recovery'
