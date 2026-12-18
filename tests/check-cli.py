"""Exercise the human CLI with private, disposable files."""
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'


def cli(*args, fail=False):
    p = subprocess.run([binary, *args], cwd=app, text=True, capture_output=True)
    assert bool(p.returncode) == fail, (args, p)
    assert '\x1b' not in p.stdout
    return p.stderr if fail else p.stdout


with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), XDG_CACHE_HOME=str(base/'cache'),
                      GIT_CONFIG_NOSYSTEM='1')
    app = base/'repo'/'app'
    app.mkdir(parents=True)
    assert 'Git worktree or Arc' in cli(fail=True)
    subprocess.run(['git', 'init', '-q'], cwd=app.parent, check=True)
    (app/'.gitignore').write_text('.env\n*.local\n')
    env = app/'.env'
    env.write_text('secret=one\n')
    assert 'init --dry-run' in cli()
    assert 'stowaway add .env' in cli('status', '.env')
    assert 'not managed' in cli('diff', '.env', fail=True)
    assert 'not ignored' in cli('status', 'README', fail=True)
    assert 'Will share' in cli('init', '--dry-run')
    assert not (base/'data').exists()
    cli('init')
    assert cli() == cli('status')
    assert 'app/.env' not in cli()
    assert 'No issues' in cli('--issues')
    assert not cli('diff') and not cli('-q')
    assert 'Nothing to publish' in cli('push')
    assert 'Already up to date' in cli('pull')
    env.write_text('secret=two\n')
    assert 'stowaway push .env' in cli('status', '.env')
    assert '--- shared/.env\n+++ local/.env' in cli('diff')
    assert 'secret' not in cli('diff', '--stat', '--json')
    assert 'Local edits kept' in cli('pull')
    assert 'Published .env' in cli('push')
    cli('link', 'on', '.env')
    assert 'linked' in cli() and 'Strategy' not in cli()
    assert 'stowaway link pause .env' in cli('status', '.env')
    assert not cli('diff') and not cli('diff', '.env')
    assert 'No push needed' in cli('push', '.env')
    cli('link', 'pause', '.env')
    env.write_text('private\n')
    paused = cli('status', '.env')
    assert 'paused · modified' in paused
    assert 'Choose a version' in paused and '--use-local' in paused and '--use-shared' in paused
    assert 'everyone' in cli('link', 'resume', '--use-local', '.env', '--dry-run')
    assert 'manual (local)' in cli('config', 'sync', 'manual')
    assert 'safe (default)' in cli('config', '--unset', 'sync')
    for args in [('push','-w'), ('pull','--issues'), ('status','--stat'), ('-q','-v')]:
        assert 'Error' in cli(*args, fail=True)
