#!/usr/bin/env python3
"""Exercise opt-in hooks in a disposable profile, without a live Arc mount."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

repo = Path(__file__).resolve().parents[1]
cli = repo / 'dist/stowaway'
git_hook = repo / 'integrations/git/worktree'
arc_hook = repo / 'integrations/arc/worktree'
bash = repo / 'integrations/shell/stowaway.bash'
secret = 'hook-secret-never-print'


def run(root, *args):
    result = subprocess.run(args, cwd=root, capture_output=True, text=True, input='')
    assert secret not in result.stderr + result.stdout
    assert not result.returncode, (args, result.stderr)
    return result.stderr


def git(root, *args):
    return run(root, '/usr/bin/git', *args)


def prompt(root):
    return run(root, '/bin/bash', '--noprofile', '--norc', '-ic', '''
        PROMPT_COMMAND='echo previous-$? >&2'
        source "$1" "$2"
        source "$1" "$2"
        false
        eval "$PROMPT_COMMAND"
        eval "$PROMPT_COMMAND"
        stowaway_disable
        [[ $PROMPT_COMMAND == 'echo previous-$? >&2' ]]
    ''', 'bash', bash, cli)


with tempfile.TemporaryDirectory() as temp:
    home = Path(temp).resolve()
    config = home / 'config'
    os.environ.update(HOME=str(home), XDG_CONFIG_HOME=str(config),
                      XDG_CACHE_HOME=str(home/'cache'), XDG_DATA_HOME=str(home/'data'),
                      GIT_CONFIG_NOSYSTEM='1', GIT_CONFIG_GLOBAL=os.devnull)
    main, linked, clone = (home/name for name in ('main repo', 'linked tree', 'clone'))
    main.mkdir()
    git(main, 'init', '-q', '-b', 'base-for-test')
    (main/'.gitignore').write_text('.env\n')
    git(main, 'add', '.gitignore')
    git(main, '-c', 'user.name=x', '-c', 'user.email=x@y', 'commit', '-qm', 'initial')
    (main/'.env').write_text(secret)
    run(main, cli, 'config', '--global', 'sync', 'auto')
    run(main, cli, 'add', '.env')
    hook = main/'.git/hooks/post-checkout'
    previous = '#!/bin/sh\necho ran >>"$HOME/previous"\n'
    hook.write_text(previous)
    hook.chmod(0o700)
    for _ in range(2):
        run(main, git_hook, 'install', cli)
    git(main, 'worktree', 'add', '--detach', linked)
    assert (home/'previous').read_text() == 'ran\n'
    assert (linked/'.env').read_text() == secret
    (linked/'.env').write_text(secret+'local')
    report = prompt(linked)
    assert 'previous-1' in report and report.count('unpublished changes') == 1, report
    (main/'.env').write_text(secret+'shared')
    run(main, cli, 'push', '.env')
    assert 'conflicts or private files' in prompt(linked)
    for mode in ('safe', 'manual'):
        run(main, cli, 'config', '--global', 'sync', mode)
        git(main, 'worktree', 'add', '--detach', home/mode)
        assert not (home/mode/'.env').exists()
    run(main, cli, 'config', '--global', 'sync', 'auto')
    run(linked, cli, 'config', 'sync', 'manual')
    (linked/'.env').unlink()
    assert 'updates unavailable or pending' in prompt(linked)
    assert not (linked/'.env').exists()
    run(linked, cli, 'config', '--unset', 'sync')
    prompt(linked)
    assert (linked/'.env').read_text() == secret+'shared'
    # Loss of metadata must not turn a checkout, clone or directory entry into creation.
    state = Path((linked/'.git').read_text().strip().removeprefix('gitdir: ')) / 'stowaway/v2'
    shutil.rmtree(state)
    (linked/'.env').unlink()
    git(linked, 'switch', '--orphan', 'unborn')
    git(linked, 'switch', '--detach', 'refs/heads/base-for-test')
    prompt(linked)
    assert not state.exists() and not (linked/'.env').exists()
    template = home/'template/hooks'
    template.mkdir(parents=True)
    shutil.copy2(hook, template/'post-checkout')
    git(home, 'clone', '--template='+str(template.parent), main, clone)
    assert not (clone/'.git/stowaway').exists()
    backup = hook.with_name('post-checkout.before-stowaway-v2')
    installed = hook.read_bytes()
    backup.rename(home/'saved')
    for redirect in (True, False):
        if redirect:
            backup.symlink_to(home/'saved')
        else:
            backup.write_text('#!/bin/sh\nexit 0\n')
        check = subprocess.run([git_hook, 'remove', cli], cwd=main, capture_output=True)
        assert check.returncode and hook.read_bytes() == installed
        backup.unlink()
    (home/'saved').rename(backup)
    for _ in range(2):
        run(main, git_hook, 'remove', cli)
    assert hook.read_text() == previous and os.access(hook, os.X_OK)
    git(main, 'worktree', 'add', '--detach', home/'disabled')
    assert not (home/'disabled/.env').exists()

    # Simulate Arc's post-add argument. The resolver must confirm the same active root.
    arc = home/'arc'
    arc.mkdir()
    plugin = config/'stowaway-v2/plugins/arc'
    plugin.mkdir(parents=True)
    resolver = plugin/'resolve'
    resolver.write_text('#!/bin/sh\necho \'{"root":"'+str(arc)+'","mount_id":"mock"}\'\n')
    resolver.chmod(0o700)
    spy = home/'hook cli'
    spy.write_text('#!/bin/sh\necho "$* $PWD" >> "$HOME/calls"\n')
    spy.chmod(0o700)
    prefs = home/'.arcconfig'
    original = '[hooks]\n    worktree.post-add.other = /foo\n'
    prefs.write_text(original)
    for _ in range(2):
        run(home, arc_hook, 'install', spy)
    handler = plugin/'post-add'
    assert prefs.read_text().count('worktree.post-add.stowaway-v2 = '+str(handler)) == 1
    run(arc, handler, arc)
    run(arc, handler, home)
    resolver.unlink()
    run(arc, handler, arc)
    assert (home/'calls').read_text() == f'event create arc mock {arc}\n'
    for _ in range(2):
        run(home, arc_hook, 'remove', spy)
    assert prefs.read_text() == original and not handler.exists()
