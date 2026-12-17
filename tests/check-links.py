#!/usr/bin/env python3
"""Exercise shared links, local pauses and recovery in isolated Git worktrees."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

build_env = os.environ.copy()
binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'


def cli(root, *args, fail=False):
    run = subprocess.run([binary, *args, '--json'], cwd=root, input='',
                         capture_output=True, text=True)
    if fail is None:
        # A reported problem may be a diagnostic or an unsuccessful operation.
        assert run.returncode in (0, 1), (args, run.stdout, run.stderr)
    else:
        assert (run.returncode != 0) == fail, (args, run.stdout, run.stderr)
    return {r['path']: r for r in json.loads(run.stdout).get('results') or []}


def git(root, *args):
    subprocess.run(['git', *args], cwd=root, check=True)


with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), XDG_CACHE_HOME=str(base/'cache'),
                      GIT_CONFIG_NOSYSTEM='1')
    subprocess.run([binary,'config','--global','sync','manual'], check=True, cwd=base)
    a, b, c, d = (base/name for name in 'abcd')
    a.mkdir()
    git(a, 'init', '-q')
    git(a, 'remote', 'add', 'origin', 'https://example.org/team/project')
    (a/'.gitignore').write_text('.env\nskills\n*.local\n')
    git(a, 'add', '.gitignore')
    git(a, '-c', 'user.name=Test', '-c', 'user.email=test@example.org',
        'commit', '-qm', 'ignored paths')
    for wt in (b, c, d):
        git(a, 'worktree', 'add', '-q', '--detach', wt)

    (a/'.env').write_text('initial')
    (a/'skills/empty').mkdir(parents=True)
    (a/'skills/item').write_text('initial')
    cli(a, 'add', '.env', 'skills')
    cli(a, 'link', 'pause', '.env', fail=True)
    cli(a, 'link', 'on', fail=True)
    cli(a, 'link', 'on', '.env', 'skills')
    (d/'.env').write_text('initial')
    cli(d,'link','off','--yes','--use-shared','.env',fail=True)
    assert (d/'.env').read_text()=='initial'
    (d/'.env').unlink()
    for wt in (b, c, d):
        cli(wt, 'pull')

    for key, leaf in (('.env', '.env'), ('skills', 'skills/item')):
        assert (a/key).is_symlink() and (b/key).is_symlink()
        assert (a/key).samefile(b/key)
        (a/leaf).write_text('shared')
        assert (b/leaf).read_text() == 'shared'
        cli(b, 'link', 'pause', key)
        assert not (b/key).is_symlink()
        (b/leaf).write_text('experiment')
        (a/leaf).write_text('incoming')
        for command in ('status', 'diff'):
            assert cli(b, command, key)[key]['status'] == 'paused'
        for command in ('push', 'pull', 'init'):
            cli(b, command, fail=None)
            assert (b/leaf).read_text() == 'experiment' and not (b/key).is_symlink()
            assert (a/leaf).read_text() == 'incoming'
        cli(b, 'link', 'resume', key, fail=True)
        assert (b/leaf).read_text() == 'experiment' and (a/leaf).read_text() == 'incoming'
        cli(b, 'link', 'resume', '--use-shared', key)
        assert (b/key).is_symlink() and (b/leaf).read_text() == 'incoming'
        cli(b, 'link', 'pause', key)
        (b/leaf).write_text('publish')
        cli(b, 'link', 'resume', '--use-local', key)
        assert (b/key).is_symlink() and (a/leaf).read_text() == 'publish'
        if key == 'skills':
            assert (a/'skills/empty').is_dir()

    # Two stale links to the same retired target take independent repair paths.
    cli(b, 'link', 'pause', '.env')
    (b/'.env').write_text('private')
    cli(a, 'link', 'off', '.env', fail=True)
    assert (a/'.env').is_symlink() and (c/'.env').read_text() == 'publish'
    old_target = (c/'.env').resolve(strict=True)
    # Stop after the copy and WT transition but before retiring the target.
    src=binary.parents[1]/'internal/core/links.go'
    marker='marker := filepath.Join(meta, "retired", live)'
    assert marker in src.read_text()
    patched=base/'link-stop.go'
    patched.write_text(src.read_text().replace(marker,'os.Exit(97)\n'+marker))
    overlay=base/'overlay.json'
    overlay.write_text(json.dumps({'Replace':{str(src):str(patched)}}))
    crash=base/'crash'
    subprocess.run(['go','build','-overlay',overlay,'-o',crash,'.'],cwd=binary.parents[1],
                   env={**build_env,'CGO_ENABLED':'0'},check=True)
    assert subprocess.run([crash,'link','off','--yes','.env'],cwd=a).returncode==97
    assert (a/'.env').read_text()=='publish' and not (a/'.env').is_symlink()
    assert (c/'.env').read_text()=='publish'
    cli(a, 'link', 'off', '--yes', '.env')
    assert not old_target.exists() and not (a/'.env').is_symlink()
    assert (a/'.env').read_text() == 'publish'
    assert (c/'.env').is_symlink() and not (c/'.env').exists()
    assert '.env' in cli(c, 'doctor', fail=None)
    assert (c/'.env').is_symlink() and not (c/'.env').exists()
    cli(c, 'doctor', '--fix')
    cli(d, 'pull', '.env')
    for wt in (c, d):
        assert not (wt/'.env').is_symlink() and (wt/'.env').read_text() == 'publish'
        assert not (wt/'.env').samefile(a/'.env')
    cli(b, 'init', fail=None)
    assert cli(b, 'status', '.env')['.env']['status'] == 'paused'
    cli(b, 'link', 'resume', '.env')
    assert (b/'.env').read_text() == 'private' and not (b/'.env').is_symlink()
    assert cli(b, 'status', '.env')['.env']['status'] == 'modified'

    # Neither a later link nor an identically named new object may reuse a target.
    cli(a, 'link', 'on', '.env')
    assert (a/'.env').resolve(strict=True) != old_target and not old_target.exists()
    cli(a, 'link', 'off', '--yes', 'skills')
    retired = (d/'skills').resolve()
    cli(a, 'link', 'on', 'skills')
    assert (a/'skills').resolve(strict=True) != retired and not retired.exists()
    assert (d/'skills').is_symlink() and not (d/'skills').exists()
    foreign = base/'foreign'
    foreign.write_text('unrelated')
    (d/'skills').unlink()
    (d/'skills').symlink_to(foreign)
    cli(d, 'doctor', '--fix', fail=None)
    assert (d/'skills').is_symlink() and (d/'skills').samefile(foreign)
    assert foreign.read_text() == 'unrelated'

    name = 'generation.local'
    (a/name).write_text('same bytes')
    cli(a, 'add', name)
    cli(a, 'link', 'on', name)
    for wt in (b, c):
        cli(wt, 'pull', name)
    old = (c/name).resolve(strict=True)
    cli(b, 'link', 'pause', name)
    (b/name).write_text('keep me')
    cli(a, 'forget', name)
    assert not old.exists()
    assert name in cli(c,'doctor',fail=None)
    if (a/name).is_symlink():
        (a/name).unlink()
    (a/name).write_text('same bytes')
    cli(a, 'add', name)
    cli(a, 'link', 'on', name)
    assert not old.exists() and (a/name).resolve(strict=True) != old
    cli(c, 'doctor', '--fix', fail=None)
    cli(c, 'pull', name, fail=None)
    assert (c/name).is_symlink() and not (c/name).exists()
    cli(b, 'link', 'resume', name, fail=True)
    assert not (b/name).is_symlink() and (b/name).read_text() == 'keep me'
    assert (a/name).read_text() == 'same bytes'
    cli(a,'forget',name)
    (a/name).unlink()
    (a/name).mkdir()
    (a/name/'file').write_text('new type')
    cli(a,'add',name)
    cli(c,'pull',name,fail=True)
    assert (c/name).is_symlink() and not (c/name).exists()
    assert (a/name/'file').read_text()=='new type'
