#!/usr/bin/env python3
"""Subtree initialization and directory operations with isolated Git data."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'

def cli(root, *args, fail=False):
    run = subprocess.run([binary, *args, '--json'], cwd=root, capture_output=True, text=True)
    assert (run.returncode != 0) == fail, (args, run.stdout, run.stderr)
    return {r['path']:r for r in json.loads(run.stdout)['results']}

with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), XDG_CACHE_HOME=str(base/'cache'),
                      GIT_CONFIG_NOSYSTEM='1')
    subprocess.run([binary,'config','--global','sync','manual'], check=True, cwd=base)
    a, b = base/'a', base/'b'
    for repo in [a,b]:
        repo.mkdir()
        subprocess.run(['git','init','-q'],cwd=repo,check=True)
        subprocess.run(['git','remote','add','origin','https://example.org/team/project'],cwd=repo,check=True)
        (repo/'.gitignore').write_text('.env\n*.local\nskills/\n')
        (repo/'.worktreeinclude').write_text('# selected\n**/*.local\n!skip.local\nskills/\n')
        (repo/'app').mkdir()
    (a/'.env').write_text('outside')
    for path in ['one.local','skip.local','.env']:
        (a/'app'/path).write_text('first')
    tree=a/'app/skills'
    (tree/'empty').mkdir(parents=True)
    (tree/'old').write_text('data')
    before=cli(a/'app','init','--dry-run')
    assert set(before)=={'app/skills','app/one.local','app/.env'},before
    assert not (base/'data').exists()
    cli(a/'app','init')
    (a/'app/.env').write_text('local only')
    cli(a/'app','init')
    assert cli(a/'app','status')['app/.env']['status']=='modified'
    (b/'app/.env').write_text('private')
    first=cli(b/'app','init',fail=True)
    assert first['app/.env']['status']=='private'
    assert (b/'app/.env').read_text()=='private'
    assert not (b/'.env').exists()
    assert (b/'app/skills/empty').is_dir()
    cli(a/'app','add','skills/old',fail=True)
    (tree/'empty/.env').write_text('nested')
    cli(tree/'empty','add','.env',fail=True)
    (tree/'empty/.env').unlink()
    sub=a/'app[1]'
    sub.mkdir()
    (sub/'alpha.local').write_text('alpha')
    (sub/'private').mkdir()
    (sub/'private/.env').write_text('private')
    (a/'.worktreeinclude').write_text('\ufeffalpha.local\n!private/\n')
    assert set(cli(sub,'init','--dry-run'))=={'app[1]/alpha.local'}
    partial=cli(sub,'add','*.local','missing-*',fail=True)
    assert partial['app[1]/alpha.local']['verified'] and partial['app[1]/missing-*']['error']
    (tree/'old').rename(tree/'new')
    assert 'old' in cli(a,'push','app/skills','--dry-run')['app/skills']['diff']
    cli(a,'push','app/skills')
    cli(b,'pull','app/skills')
    assert not (b/'app/skills/old').exists()
    assert (b/'app/skills/new').read_text()=='data'
    (b/'app/skills/new').write_text('B')
    (tree/'new').write_text('A')
    cli(a,'push','app/skills')
    assert cli(b,'pull','app/skills',fail=True)['app/skills']['status']=='conflict'
    cli(a,'add','--store=second','.env')
    (a/'nested').mkdir()
    (a/'nested/a.local').write_text('test')
    cli(a,'add','--store=second','nested/a.local')
    cli(a,'add','--force','--store=other','nested',fail=True)
    cli(a,'store','second')
    both=cli(a,'status')
    assert both['app/.env']['store']=='default' and both['.env']['store']=='second'
    assert set(cli(a,'status','**/*.local'))=={'app/one.local','app[1]/alpha.local','nested/a.local'}
    assert cli(b,'pull','.env')['.env']['store']=='second'
    assert (b/'.env').read_text()=='outside'

    gitdir = a/'.git'
    (gitdir/'stowaway/v2/id').unlink()
    (a/'app/.env').unlink()
    cli(a,'pull','app/.env',fail=True)
    assert not (a/'app/.env').exists()
    assert cli(b,'status')['.env']['status']=='clean'
    subprocess.run(['git','switch','-q','--orphan','next'],cwd=b,check=True)
    assert cli(b,'status')['.env']['status']=='clean'
