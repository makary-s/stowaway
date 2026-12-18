#!/usr/bin/env python3
"""Exercise the installed shell functions against disposable local repositories."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'
secret = 'completion-must-never-print-this'


def run(root, *args):
    result = subprocess.run(args, cwd=root, capture_output=True, text=True, timeout=10)
    assert secret not in result.stdout + result.stderr
    assert result.returncode == 0, (args, result.stderr)
    return result.stdout.splitlines()


with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), GIT_CONFIG_NOSYSTEM='1',
                      PATH=str(binary.parent) + ':' + os.environ['PATH'])
    repo, peer = base/'repo', base/'peer'
    for root in repo, peer:
        root.mkdir()
        run(root, '/usr/bin/git', 'init', '-q')
        run(root, '/usr/bin/git', 'remote', 'add', 'origin', 'https://example.org/completion')
        (root/'.gitignore').write_text('*.local\n')
    (repo/'sub').mkdir()
    names = ['sub/a.local', 'with space.local', 'paused.local', 'linked.local', 'missing.local']
    for name in names:
        (repo/name).write_text(secret)
    run(repo, binary, 'add', *names)
    run(repo, binary, 'link', 'on', 'paused.local', 'linked.local')
    run(repo, binary, 'link', 'pause', 'paused.local')
    (repo/'missing.local').unlink()

    def candidates(*words, cwd=repo):
        return run(cwd, binary, 'completion', 'candidates', *words)

    assert candidates('sta') == ['status']
    assert candidates('link', 'p') == ['pause']
    assert candidates('link', 'resume', '--use-') == ['--use-local', '--use-shared']
    assert candidates('status', '--work') == ['--worktrees']
    assert candidates('diff', '--st') == ['--stat', '--store=']
    assert candidates('config', 'sync', 'm') == ['manual']
    assert candidates('push', '--store=d') == ['--store=default']
    assert candidates('link', 'resume', '') == ['paused.local']
    assert candidates('link', 'pause', '') == ['linked.local']
    assert candidates('push', '') == ['sub/a.local', 'with space.local']
    assert candidates('push', '', cwd=repo/'sub') == ['a.local']
    assert candidates('pull', 'miss') == ['missing.local']
    assert set(candidates('pull', '', cwd=peer)) == set(names)
    assert not (peer/'.git/stowaway').exists()
    assert not (repo/'missing.local').exists()
    assert candidates('add', 'sub/') == ['sub/a.local']
    (repo/'bad\nname.local').touch()
    assert not candidates('add', 'bad')

    bash = r'''
stowaway completion bash > "$HOME/stowaway.bash"
source "$HOME/stowaway.bash"
COMP_WORDS=(stowaway init --sync = a)
COMP_CWORD=4
_stowaway_complete
printf '%s\n' "${COMPREPLY[@]}"
COMP_WORDS=(stowaway push with)
COMP_CWORD=2
_stowaway_complete
printf '%s\n' "${COMPREPLY[@]}"
'''
    assert run(repo, '/bin/bash', '--noprofile', '--norc', '-c', bash) == ['auto', r'with\ space.local']

    zsh = r'''
autoload -Uz compinit
compinit -D -i
source <(stowaway completion zsh)
compadd() { shift; print -rl -- "$@"; }
words=(stowaway link resume '')
CURRENT=4
_stowaway_complete
words=(stowaway push with)
CURRENT=3
_stowaway_complete
'''
    if shutil.which('zsh'):
        assert run(repo, 'zsh', '-f', '-c', zsh) == ['paused.local', 'with space.local']
    else:
        print('Zsh unavailable, skipped the Zsh function check')
