#!/usr/bin/env python3
"""Compare copies and paused links in one subtree without changing any worktree."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import uuid

binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'


def cli(root, *args, human=False):
    cmd = [binary, *args]
    if not human:
        cmd.append('--json')
    result = subprocess.run(cmd, cwd=root, capture_output=True, text=True, check=True)
    assert 'secret-value' not in result.stdout + result.stderr
    return result.stdout if human else json.loads(result.stdout)


def snapshot(base):
    return {p.relative_to(base): (p.lstat().st_mtime_ns, p.lstat().st_size)
            for p in base.rglob('*')}


with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), XDG_CACHE_HOME=str(base/'cache'),
                      GIT_CONFIG_NOSYSTEM='1')
    a, b, c = (base/name for name in ('a', 'b', 'c'))
    for root in (a, b, c):
        (root/'app').mkdir(parents=True)
        for args in [('init', '-q'), ('remote', 'add', 'origin', 'https://example.org/team/project')]:
            subprocess.run(['/usr/bin/git', *args], cwd=root, check=True)
        (root/'.gitignore').write_text('.env\n*.local\n')

    cli(a, 'config', '--global', 'sync', 'manual')
    for key in ('.env', 'app/.env', 'app/live.local'):
        (a/key).write_text('secret-value')
    cli(a, 'add', '.env', 'app/.env', 'app/live.local')
    cli(a, 'link', 'on', 'app/live.local')
    cli(b, 'init', '--sync=safe')
    cli(c, 'init')
    cli(b, 'link', 'pause', 'app/live.local')
    (b/'app/live.local').write_text('secret-value-edited')
    (b/'app/.env').unlink()
    cwd = a/'app'
    before = snapshot(base)
    assert 'worktrees' not in cli(cwd)
    report = cli(cwd, '-w')
    local, peer, other = report['worktrees']
    assert local['current'] and local['root'] == str(a) and local['mode'] == 'manual'
    assert peer['root'] == str(b) and not peer['current'] and peer['mode'] == 'safe'
    assert other['root'] == str(c) and other['source'] == 'global'
    for tree in report['worktrees']:
        assert sorted(r['path'] for r in tree['results']) == ['.env', 'live.local']
    by_path = {r['path']: r for r in peer['results']}
    assert by_path['.env']['status'] == 'missing'
    assert by_path['live.local']['strategy'] == 'paused'
    assert by_path['live.local']['content'] == 'modified'
    selected = cli(cwd, 'status', '--worktrees', '.env')['worktrees']
    assert all([r['path'] for r in t['results']] == ['.env'] for t in selected)
    issues = cli(cwd, '-w', '--issues')['worktrees']
    assert not issues[0]['results'] and len(issues[1]['results']) == 2
    text = cli(cwd, '-w', human=True)
    for root in (a, b, c):
        assert ' · ' + str(root/'app') + '\n' in text, text
    assert 'current · sync manual · ' + str(cwd) in text
    assert 'linked live.local' in ' '.join(text.split())
    assert 'current' in text and 'sync safe' in text and 'app/.env' not in text
    assert snapshot(base) == before

    # A cached address cannot grant access to a replacement checkout.
    (b/'.git/stowaway/v2/id').write_text(str(uuid.uuid4()))
    c.rename(base/'offline')
    before = snapshot(base)
    local, peer, offline = cli(cwd, '-w')['worktrees']
    assert local['results'] and 'identity' in peer['error'] and not peer['results']
    assert 'unavailable' in offline['error'] and not offline['results']
    assert snapshot(base) == before
