"""Integration events with isolated git state and synthetic hook input."""
import json
import os
from pathlib import Path
import subprocess
import shutil
import tempfile

repo = Path(__file__).resolve().parents[1]
cli = repo / 'dist/stowaway'
hook = repo / 'integrations/agents/notify'


def call(root, *args, data=''):
    r = subprocess.run(args, cwd=root, input=data, capture_output=True, text=True)
    assert r.returncode == 0, (args, r.stderr, r.stdout)
    return r.stdout


with tempfile.TemporaryDirectory() as temp:
    base = Path(temp).resolve()
    os.environ.update(HOME=temp, XDG_DATA_HOME=temp+'/data', XDG_CONFIG_HOME=temp+'/config',
                      XDG_CACHE_HOME=temp+'/cache', GIT_CONFIG_NOSYSTEM='1')
    a, b = base/'a', base/'b'
    for root in (a, b):
        root.mkdir()
        call(root, 'git', 'init', '-q')
        call(root, 'git', 'remote', 'add', 'origin', 'https://example.org/hook')
        (root/'.gitignore').write_text('.env\n')
    # Even an empty init can fail to register for future deliveries.
    cache_file = base / 'not-a-directory'
    cache_file.write_text('blocked')
    init = subprocess.run([cli, 'init'], cwd=a, text=True, capture_output=True,
                          env=dict(os.environ, XDG_CACHE_HOME=str(cache_file)))
    assert init.returncode == 0 and 'registration' in init.stdout, init
    (a/'.env').write_text('first')
    call(a, cli, 'add', '.env')
    assert 'unavailable' in call(b, cli, 'event', 'create', 'arc', 'wrong')
    assert 'unavailable' in call(b, cli, 'event', 'create', 'git', a/'.git')
    for mode in ('manual', 'safe', 'auto'):
        call(b, cli, 'config', 'sync', mode)
        call(b, cli, 'event', 'enter')
        assert not (b/'.env').exists()
        call(b, cli, 'event', 'create', 'git', b/'.git')
        if mode != 'auto':
            assert not (b/'.env').exists()
    assert (b/'.env').read_text() == 'first'
    dup = base/'duplicate'
    shutil.copytree(b, dup)
    (dup/'.env').unlink()
    assert 'unavailable' in call(dup, cli, 'event', 'enter')
    assert not (dup/'.env').exists()
    (b/'.env').unlink()
    call(b, cli, 'event', 'enter')
    call(a, cli, 'push', '.env')
    assert not (b/'.env').exists() and not (dup/'.env').exists()
    (dup/'.git/stowaway/v2/id').unlink()
    shutil.rmtree(base/'cache')
    call(b, cli, 'event', 'enter')
    assert (b/'.env').read_text() == 'first'
    secret = 'NO_LEAK_845670'
    (b/'.env').write_text(secret)
    assert 'unpublished' in call(b, cli, 'event', 'notify')
    notice = json.loads(call(b, cli, 'event', 'notify', '--json'))
    assert set(notice) == {'schemaVersion', 'modified', 'conflicts', 'unavailable'}
    report = call(b, cli, 'editor', 'notify', '--json')
    assert secret not in report
    assert json.loads(report)['decorations'] == [
        dict(path='.env', store='default', strategy='copy', status='modified', actions=['compare','push','restore'])]
    (a/'.env').write_text('second')
    call(a, cli, 'push')
    for event in ('SessionStart', 'UserPromptSubmit'):
        out = call(base, hook, cli, data=json.dumps(dict(hook_event_name=event, cwd=str(b), prompt=secret)))
        assert secret not in out
        result = json.loads(out)['hookSpecificOutput']
        assert result['hookEventName'] == event and 'conflicts' in result['additionalContext']
    assert 'conflicts' in call(b, cli, 'event', 'enter')
    assert (b/'.env').read_text() == secret
    (b/'.env').unlink()
    call(b, cli, 'event', 'enter')
    assert (b/'.env').read_text() == 'second'
    (b/'.git/stowaway/v2/id').unlink()
    (b/'.env').unlink()
    call(b, cli, 'event', 'enter')
    assert not (b/'.env').exists()
    (b/'.env').write_text(secret)
    call(b, cli, 'event', 'create', 'git', b/'.git')
    assert (b/'.env').read_text() == secret
    assert 'private' in call(b, cli, 'event', 'notify')
    assert not json.loads(call(b, cli, 'editor', 'notify', '--json'))['decorations']
    service = a / 'service'
    service.mkdir()
    (service / '.env').write_text(secret)
    call(service, cli, 'add', '.env')
    assert json.loads(call(service, cli, 'editor', 'notify', '--json'))['decorations'] == [
        dict(path='.env', store='default', strategy='copy', status='clean', actions=['push','on','forget'])]
