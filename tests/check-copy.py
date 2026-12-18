#!/usr/bin/env python3
"""Exercise the built binary across two real, disposable Git worktrees."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'

def cli(root, *args, fail=False):
    run = subprocess.run([binary, *args, '--json'], cwd=root, capture_output=True, text=True)
    assert (run.returncode != 0) == fail, (args, run.stdout, run.stderr)
    return json.loads(run.stdout)['results'][0]

def git(root, *args):
    return subprocess.check_output(['git', *args], cwd=root, text=True).strip()

build_env = os.environ.copy()
with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), XDG_CACHE_HOME=str(base/'cache'),
                      GIT_CONFIG_NOSYSTEM='1')
    subprocess.run([binary,'config','--global','sync','manual'], check=True, cwd=base)
    a, b = base/'a', base/'b'
    a.mkdir()
    git(a, 'init', '-q')
    (a/'.gitignore').write_text('.env\n')
    git(a, 'add', '.gitignore')
    git(a, '-c', 'user.name=Test', '-c', 'user.email=test@example.org', 'commit', '-qm', 'init')
    git(a, 'worktree', 'add', '--detach', '-q', str(b))
    left, right = a/'.env', b/'.env'
    left.write_text('port=1')
    left.chmod(0o640)
    assert cli(a,'add','.env','--dry-run')['action']=='add'
    assert not (base/'data').exists()
    assert cli(a,'add','.env')['verified']
    if os.geteuid()!=0:
        b.chmod(0o500)
        try:
            cli(b,'pull',fail=True)
        finally:
            b.chmod(0o700)
        right.write_bytes(left.read_bytes())
        right.chmod(0o640)
        assert cli(b,'pull',fail=True)['status']=='private'
        right.unlink()
    assert cli(b)['status']=='missing' and not right.exists()
    assert cli(b,'pull')['action']=='receive'
    assert right.read_text()=='port=1' and right.stat().st_mode & 0o777 == 0o640
    assert not right.samefile(left) and not right.is_symlink()
    def inventory():
        return {p.relative_to(base): p.read_bytes() if p.is_file() else None
                for p in base.rglob('*')}
    before=inventory()
    assert cli(a,'status')['status']=='clean'
    cli(a,'diff')
    cli(a,'pull','--dry-run')
    assert inventory()==before
    left.write_text('port=2')
    assert cli(a,'status')['status']=='modified' and right.read_text()=='port=1'
    assert cli(a,'push')['published']
    assert cli(b,'status')['status']=='outdated'
    cli(b,'push',fail=True)
    state = Path(git(b,'rev-parse','--absolute-git-dir'))/'stowaway/v2/files/.env/.stowaway/state.json'
    old = state.read_bytes()
    if os.geteuid()!=0:
        b.chmod(0o500)
        try:
            cli(b,'pull',fail=True)
            assert state.read_bytes()==old
        finally:
            b.chmod(0o700)
    cli(b,'pull')
    assert right.read_text()=='port=2'
    assert state.read_bytes()!=old
    # Crash a disposable build exactly between the file exchange and the base write.
    src = binary.parents[1]/'internal/core/sync.go'
    marker = 'if raw.Hash != next.Hash {'
    patched = base/'interrupted.go'
    patched.write_text(src.read_text().replace(marker, 'os.Exit(97)\n'+marker))
    overlay = base/'overlay.json'
    overlay.write_text(json.dumps({'Replace': {str(src):str(patched)}}))
    crash = base/'crash'
    subprocess.run(['go','build','-overlay',overlay,'-o',crash,'.'],cwd=binary.parents[1],check=True,
                   env={**build_env,'CGO_ENABLED':'0'})
    for port in ['test','3']:
        left.write_text('port='+port)
        cli(a,'push')
        old=state.read_bytes()
        assert subprocess.run([crash,'pull'],cwd=b).returncode==97
        assert json.loads(state.read_bytes())['Base']=='pending-receive' and right.read_bytes()==left.read_bytes()
        if port=='test':
            assert cli(b,'pull')['status']=='clean'
            assert state.read_bytes()!=old
    right.write_text('port=test')
    assert cli(b,'pull',fail=True)['status']=='conflict'
    assert right.read_text()=='port=test'
    right.write_text('port=3-local')
    assert cli(b,'pull',fail=True)['status']=='conflict'
    assert 'port=3' in cli(b,'diff')['diff']
    cli(b,'push',fail=True)
    cli(b,'push','--use-local','.env')
    left.write_text('port=4')
    assert cli(a,'status')['status']=='conflict'
    detail = subprocess.check_output([binary, 'status', '.env'], cwd=a, text=True)
    assert 'Choose a version' in detail and 'stowaway push --use-local .env' in detail
    assert 'stowaway restore .env' in detail and 'port=' not in detail
    cli(a,'restore','.env')
    assert left.read_text()=='port=3-local'
    left.unlink()
    cli(a,'push',fail=True)
    cli(a,'pull')
    assert left.read_text()=='port=3-local'
    ident = state.parents[3]/'id'
    ident.unlink()
    assert cli(b,'pull',fail=True)['status']=='private'
    right.unlink()
    cli(b,'pull')
    assert right.read_bytes()==left.read_bytes()
    state.unlink()
    assert cli(b,'pull',fail=True)['status']=='private'
    assert not state.exists()
    cli(b,'add','--force','.gitignore',fail=True)
    right.unlink()
    right.symlink_to(left)
    cli(b,'restore','.env',fail=True)
    assert right.is_symlink()
