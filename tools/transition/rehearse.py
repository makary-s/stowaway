#!/usr/bin/env python3
"""Exercise the standalone transition against synthetic data in two Git clones."""
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile
import uuid

REPO = Path(__file__).resolve().parents[2]
CLI = REPO / 'dist/stowaway'
CANARY = b'STOWAWAY_SYNTHETIC_SECRET'
KEYS = ('.env', 'skills', 'private.local')


def snapshot(root):
    """Include modes and literal link targets without following any links."""
    result = {}
    for item in [root, *root.rglob('*')]:
        mode = item.lstat().st_mode
        if stat.S_ISLNK(mode):
            value = os.readlink(item)
        elif stat.S_ISREG(mode):
            value = item.read_bytes()
        else:
            assert stat.S_ISDIR(mode), item
            value = None
        result[item.relative_to(root)] = (mode, value)
    return result


def interrupted_build(root):
    # Exercise the actual command, with the two exits compiled only into this binary.
    files = {}
    for name, marker in [('main.go', 'return receipt(dir, id, legacy, targets, true)'),
                         ('links.go', 'return c.bind()')]:
        src = REPO/'tools/transition'/name
        code = src.read_text()
        assert code.count(marker) == 1, name
        patched = root/name
        patched.write_text(code.replace(marker, 'os.Exit(97)\n'+marker))
        files[str(src)] = str(patched)
    overlay = root/'overlay.json'
    overlay.write_text(json.dumps({'Replace': files}))
    binary = root/'interrupted'
    subprocess.run(['go', 'build', '-overlay', overlay, '-o', binary, './tools/transition'],
                   cwd=REPO, check=True)
    return binary


def rehearse(base, tool, interrupted, rollback):
    base.mkdir()
    data = base / 'data'
    v1, v2 = data / 'stowaway', data / 'stowaway-v2'
    a, b, origin = base / 'first', base / 'second clone', base / 'origin'
    backup = base / 'backup'
    env = dict(HOME=str(base), XDG_DATA_HOME=str(data), XDG_CONFIG_HOME=str(base/'config'),
               XDG_CACHE_HOME=str(base/'cache'), PATH='/usr/bin:/bin:/usr/sbin:/sbin',
               GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM='1', LC_ALL='C')

    def run(cwd, *args, code=0):
        result = subprocess.run(args, cwd=cwd, env=env, input=b'', capture_output=True)
        if CANARY in result.stdout + result.stderr:
            raise AssertionError(f'file content leaked by {args[1]}')
        if result.returncode != code:
            raise AssertionError((args, result.returncode, result.stdout, result.stderr))
        return result.stdout

    def transition(action, *roots, fail=False):
        return run(base, tool, action, 'legacy', backup, *roots, code=1 if fail else 0)

    def refuse_without_writing(action, *roots):
        before = snapshot(base)
        transition(action, *roots, fail=True)
        assert snapshot(base) == before, f'{action} changed files after failed preflight'

    def cli(root, *args):
        return json.loads(run(root, CLI, *args, '--json'))

    def git(cwd, *args):
        run(cwd, '/usr/bin/git', *args)

    git(base, 'init', '-q', origin)
    (origin/'.gitignore').write_text('.env\nskills\nprivate.local\nobsolete.local\n')
    git(origin, 'add', '.gitignore')
    git(origin, '-c', 'user.name=Demo', '-c', 'user.email=demo@example.org',
        'commit', '-qm', 'Fixture')
    repositories = {wt: str(uuid.uuid4()) for wt in (a, b)}
    for wt, repo_id in repositories.items():
        git(base, 'clone', '-q', '--no-local', origin, wt)
        git(wt, 'config', '--local', 'stowaway.id', repo_id)
    lock = v1/'.stowaway/writer.lock'
    lock.parent.mkdir(parents=True)
    lock.touch(mode=0o600)
    v1.chmod(0o700)
    old = {}
    for key in KEYS:
        target = v1/'default/legacy/shared'/key/'.stowaway'/key
        target.parent.mkdir(parents=True)
        old[key] = target
        if key == 'skills':
            (target/'empty').mkdir(parents=True)
            (target/'run').write_bytes(CANARY+b' skill')
            (target/'run').chmod(0o750)
            target.chmod(0o750)
        else:
            target.write_bytes(CANARY+key.encode())
            target.chmod(0o640)
        (a/key).symlink_to(target)
        if key != 'private.local':
            (b/key).symlink_to(target)
    # One old link still spells the project name from before a v1 alias.
    alias = v1/'default/earlier'
    alias.symlink_to('legacy')
    registry = v1/'.stowaway/projects.json'
    origin_id = 'git%2Flocal%2F'+hashlib.sha256(str(origin).encode()).hexdigest()
    index = {'version': 1, 'repositories': dict.fromkeys(repositories.values(), 'legacy'),
             'origins': {origin_id: 'legacy'}, 'aliases': {'earlier': 'legacy'}}
    registry.write_text(json.dumps(index))
    aliased = alias/'shared/.env/.stowaway/.env'
    (b/'.env').unlink()
    (b/'.env').symlink_to(aliased)
    forgotten = a/'obsolete.local'
    former_target = v1/'default/legacy/shared/obsolete.local/.stowaway/obsolete.local'
    (v1/'default/legacy/forgotten.json').write_text(json.dumps({
        'version': 1, 'entries': {forgotten.name: 'file'}}))
    forgotten.symlink_to(former_target)
    private = b/'private.local'
    private.write_bytes(CANARY+b' private')
    private.chmod(0o600)
    private_version = snapshot(private)
    legacy = snapshot(v1)

    def intact():
        assert os.readlink(forgotten) == str(former_target) and not forgotten.exists()
        assert snapshot(v1) == legacy
        assert snapshot(private) == private_version
        assert not (b/'.git/stowaway/v2/files/private.local/.stowaway/state.json').exists()

    def legacy_links(wt):
        for key in KEYS:
            if wt/key != private:
                expected = aliased if wt == b and key == '.env' else old[key]
                assert os.readlink(wt/key) == str(expected)
        intact()

    def connected(wt, keys):
        rows = cli(wt, 'status', *keys)['results']
        assert {r['path']: r['status'] for r in rows} == {key: 'linked' for key in keys}
        for key in keys:
            state = wt/'.git/stowaway/v2/files'/key/'.stowaway/state.json'
            assert state.is_file() and not state.is_symlink()
            assert json.loads(state.read_bytes())['WT'] == (wt/'.git/stowaway/v2/id').read_text()

    if rollback:
        for section, key in [('repositories', repositories[b]), ('origins', origin_id)]:
            index[section][key] = 'unrelated'
            registry.write_text(json.dumps(index))
            env.update(GIT_DIR=str(a/'.git'), GIT_COMMON_DIR=str(a/'.git'))
            refuse_without_writing('scan', a, b)
            del env['GIT_DIR'], env['GIT_COMMON_DIR']
            index[section][key] = 'legacy'
            registry.write_text(json.dumps(index))
        empty = base/'empty'
        empty.mkdir()
        before = snapshot(base)
        for missing in (empty, base/'absent'):
            transition('scan', a, missing, fail=True)
            assert snapshot(base) == before
        link = b/'.env'
        link.unlink()
        link.symlink_to(base/'unknown')
        refuse_without_writing('scan', a, b)
        link.unlink()
        link.symlink_to(aliased)
        ignore = b/'.gitignore'
        original = ignore.read_text()
        # A directory-only ignore rule cannot protect the replacement symlink.
        ignore.write_text(original.replace('skills', 'skills/'))
        refuse_without_writing('scan', a, b)
        ignore.write_text(original)

    before = snapshot(base)
    report = transition('scan', a)
    assert b'forgotten' in report and b'obsolete.local' in report
    assert snapshot(base) == before
    if rollback:
        run(base, interrupted, 'prepare', 'legacy', backup, a, code=97)
        assert not (backup/'targets.json').exists()
        assert snapshot(backup/'v1') == legacy
        prepared = snapshot(v2)
        transition('apply', a, fail=True)
        legacy_links(a)
        transition('prepare', a)
        assert snapshot(v2) == prepared
        assert (backup/'targets.json').is_file()
    transition('prepare', a)
    legacy_links(a)
    legacy_links(b)
    saved = backup/'v1'
    assert snapshot(saved) == legacy
    for source in (old['.env'], old['private.local'], old['skills']/'run'):
        assert not (saved/source.relative_to(v1)).samefile(source), source
    transition('prepare', a)
    assert snapshot(saved) == legacy
    if rollback:
        live, = v2.glob('*/default/files/.env/.stowaway/live-*/data')
        mode = stat.S_IMODE(live.stat().st_mode)
        live.chmod(mode ^ 0o100)
        refuse_without_writing('apply', a)
        live.chmod(mode)

        # Invalid state in the last worktree must block the whole batch.
        second_id = b/'.git/stowaway/v2/id'
        second_id.parent.mkdir(parents=True, mode=0o700)
        second_id.write_text('broken')
        refuse_without_writing('apply', a, b)
        second_id.unlink()
        second_id.parent.rmdir()
        second_id.parent.parent.rmdir()

        # A late v1 writer must invalidate the plan before any link is changed.
        initial = old['.env'].read_bytes()
        (b/'.env').write_bytes(CANARY+b' drift')
        refuse_without_writing('apply', a)
        old['.env'].write_bytes(initial)
        # Stop just after the first exchange, before the binding exists.
        run(base, interrupted, 'apply', 'legacy', backup, a, code=97)
        assert sum(v2 in (a/key).resolve(strict=True).parents for key in KEYS) == 1
        legacy_links(b)
        transition('rollback', a)
        legacy_links(a)
        run(base, interrupted, 'apply', 'legacy', backup, a, code=97)
    transition('apply', a)
    connected(a, KEYS)
    legacy_links(b)
    targets = {}
    for key in KEYS:
        assert (a/key).is_symlink()
        target = (a/key).resolve(strict=True)
        assert v2 in target.parents and not target.samefile(old[key])
        assert snapshot(target) == snapshot(old[key]), key
        targets[key] = target
    transition('apply', b)
    transition('apply', a, b)
    connected(a, KEYS)
    connected(b, ['.env', 'skills'])
    for key in KEYS:
        assert (a/key).is_symlink() and (a/key).samefile(targets[key])
        if b/key != private:
            assert (b/key).is_symlink() and (b/key).samefile(targets[key])
    intact()
    if rollback:
        original_id = second_id.read_bytes()
        second_id.write_text(str(uuid.uuid4()))
        refuse_without_writing('rollback', a, b)
        second_id.write_bytes(original_id)
        edit = CANARY+b' v2'
        (a/'.env').write_bytes(edit)
        assert (b/'.env').read_bytes() == edit
        cli(b, 'link', 'pause', '.env')
        assert not (b/'.env').is_symlink()
        (b/'.env').write_bytes(CANARY+b' experiment')
        assert (a/'.env').read_bytes() == edit
        cli(b, 'link', 'resume', '.env', '--use-shared')
        assert (b/'.env').is_symlink() and (b/'.env').read_bytes() == edit
        (b/'skills/run').write_bytes(edit+b' skill')
        previous = old['.env'].read_bytes()
        old['.env'].write_bytes(CANARY+b' old writer')
        refuse_without_writing('rollback', a, b)
        old['.env'].write_bytes(previous)
        transition('rollback', a, b)
        transition('rollback', a, b)
        legacy_links(a)
        legacy_links(b)
        assert targets['.env'].read_bytes() == edit
        assert (targets['skills']/'run').read_bytes() == edit+b' skill'
    else:
        cli(b, 'config', 'sync', 'manual')
        cli(a, 'link', 'off', '.env', '--yes')
        assert not (a/'.env').is_symlink() and not targets['.env'].exists()
        cli(b, 'pull', '.env')
        assert not (b/'.env').is_symlink() and not (b/'.env').samefile(a/'.env')
        original = (b/'.env').read_bytes()
        (a/'.env').write_bytes(CANARY+b' publish')
        assert (b/'.env').read_bytes() == original
        cli(a, 'push', '.env')
        assert (b/'.env').read_bytes() == original
        cli(b, 'pull', '.env')
        assert (b/'.env').read_bytes() == CANARY+b' publish'
    intact()
    assert snapshot(saved) == legacy


if __name__ == '__main__':
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp).resolve()
        tool = root/'transition'
        subprocess.run(['go', 'build', '-o', tool, './tools/transition'], cwd=REPO, check=True)
        interrupted = interrupted_build(root)
        rehearse(root/'rollback', tool, interrupted, True)
        rehearse(root/'copies', tool, interrupted, False)
        print('Transition rehearsal passed with isolated Git clones.')
