#!/usr/bin/env python3
"""The editor can apply only the versions the user reviewed."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

cli = Path(__file__).resolve().parents[1]/'dist/stowaway'
secret = 'synthetic-editor-secret'


def run(folder, *args, fail=False):
    p = subprocess.run([cli, '--json', *args], cwd=folder, capture_output=True)
    if args[0] != 'diff':
        assert secret.encode() not in p.stdout + p.stderr
    assert (p.returncode != 0) == fail, (args, p.returncode)
    return json.loads(p.stdout)


def view(folder, verb='status', path='.env'):
    row, = run(folder, verb, '--editor', '--literal', '--', path)['results']
    assert row['relative'] == path and row['path'] == 'app/'+path
    if row['status'] != 'unmanaged':
        assert row['token']
    return row


def apply(folder, row, *command, stale=False):
    result = run(folder, *command, '--expect='+row['token'], '--literal', '--',
                 row['relative'], fail=stale)['results'][0]
    if stale:
        assert result['error'] and result['action'] == 'skip'


with tempfile.TemporaryDirectory() as temp:
    root = Path(temp).resolve()
    os.environ.update(HOME=str(root), XDG_CONFIG_HOME=str(root/'config'),
                      XDG_CACHE_HOME=str(root/'cache'), XDG_DATA_HOME=str(root/'data'),
                      GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM='1')
    a, b = root/'a/app', root/'b/app'
    fresh = root/'fresh/app'
    for folder in (a, b, fresh):
        folder.mkdir(parents=True)
        for args in [('init', '-q'), ('remote', 'add', 'origin', 'https://example.org/editor')]:
            subprocess.run(['/usr/bin/git', *args], cwd=folder.parent, check=True)
        (folder.parent/'.gitignore').write_text('.env\nskills\n')
    run(b, 'config', '--global', 'sync', 'manual')
    first = secret+'\r\nαβ'
    left, right = a/'.env', b/'.env'
    left.write_bytes(first.encode())
    left.chmod(0o600)
    new = view(a)
    assert new['status'] == 'unmanaged'
    left.write_text('substituted')
    apply(a, new, 'add', stale=True)
    left.write_bytes(first.encode())
    run(a, 'store', 'other')
    apply(a, new, 'add', stale=True)
    run(a, 'store', 'default')
    apply(a, view(a), 'add')
    assert not (fresh.parent/'.git/stowaway/v2/id').exists()
    apply(fresh, view(fresh), 'pull')
    assert (fresh/'.env').read_bytes() == first.encode()
    (fresh/'.env').chmod(0o640)
    chmod = view(fresh, 'diff')
    assert chmod['localText'] == chmod['sharedText'] == first
    assert (chmod['localMode'], chmod['sharedMode']) == ('0640', '0600')
    missing = view(b)
    assert missing['status'] == 'missing' and not missing['live'] and not missing['directory']
    right.write_bytes(b'')
    apply(b, missing, 'pull', stale=True)
    private = view(b, 'diff')
    assert private['status'] == 'private' and private['localText'] == ''
    assert private['sharedText'] == first
    apply(b, private, 'restore')
    assert right.read_bytes() == first.encode()

    right.write_text(secret+' local')
    left.write_text(secret+' shared')
    run(a, 'push', '.env')
    conflict = view(b, 'diff')
    assert conflict['status'] == 'conflict'
    assert view(b)['token'] == conflict['token']
    right.write_text(secret+' newer')
    apply(b, conflict, 'restore', stale=True)
    assert right.read_text() == secret+' newer'
    reviewed = view(b, 'diff')
    left.write_text(secret+' latest')
    run(a, 'push', '.env')
    apply(b, reviewed, 'push', '--use-local', stale=True)
    assert view(b, 'diff')['sharedText'] == secret+' latest'
    assert 'token' not in run(b, 'status')['results'][0]
    assert 'localText' not in view(b)
    run(b, 'event', 'notify')
    run(b, 'editor', 'notify')
    run(b, 'restore', '--literal', '--expect='+reviewed['token'], '--', '.env', 'skills', fail=True)

    right.write_bytes(b'\x00'+secret.encode())
    binary = view(b, 'diff')
    assert binary['different']
    assert not {'localText', 'sharedText', 'diff'}.intersection(binary)
    apply(b, binary, 'restore')
    clean = view(a)
    apply(a, clean, 'link', 'on')
    apply(a, clean, 'forget', stale=True)
    linked = view(a)
    assert linked['live'] and linked['status'] == 'linked'
    apply(a, linked, 'link', 'pause')
    paused = view(a)
    assert paused['live'] and paused['status'] == 'paused'
    left.write_text('experiment')
    apply(a, paused, 'link', 'resume', '--use-shared', stale=True)
    assert left.read_text() == 'experiment'
    apply(a, view(a), 'link', 'resume', '--use-shared')
    apply(b, view(b), 'pull')
    apply(a, view(a), 'link', 'off', '--yes')
    broken = view(b)
    assert broken['status'] == 'broken' and not broken['live']
    apply(b, broken, 'pull')

    (a/'skills').mkdir()
    run(a, 'add', 'skills')
    (a/'skills/new').write_text(secret)
    tree = view(a, 'diff', 'skills')
    assert tree['directory'] and '+ new' in tree['diff'] and 'localText' not in tree
    assert {r['relative'] for r in run(a, 'status', '--editor')['results']} == {'.env', 'skills'}

    apply(a, tree, 'push')
    apply(a, view(a, path='skills'), 'link', 'on')
    apply(a, view(a, path='skills'), 'link', 'pause')
    detached = view(a, path='skills')
    assert detached['status'] == 'paused' and detached['directory'] and detached['live']
    apply(a, detached, 'link', 'resume')
    assert (a/'skills').is_symlink()
