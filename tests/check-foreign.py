#!/usr/bin/env python3
"""A replaced live link must never turn an external file into shared data implicitly."""
import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile

binary = Path(__file__).resolve().parents[1] / 'dist/stowaway'
original = 'TOKEN=shared-value\n'
external = 'TOKEN=external-value\n'


def cli(root, *args, codes=(0,)):
    result = subprocess.run([binary, *args], cwd=root, input='', capture_output=True,
                            text=True, timeout=30)
    assert result.returncode in codes, (args, result.returncode, result.stdout, result.stderr)
    if args[0] != 'diff':
        for value in (original, external):
            assert value.strip() not in result.stdout + result.stderr, args
    return result.stdout


def unchanged(path):
    info = path.lstat()
    assert stat.S_ISREG(info.st_mode)
    return info.st_ino, info.st_mode, info.st_mtime_ns, path.read_bytes()


with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    os.environ.update(HOME=str(base), XDG_DATA_HOME=str(base/'data'),
                      XDG_CONFIG_HOME=str(base/'config'), XDG_CACHE_HOME=str(base/'cache'),
                      GIT_CONFIG_NOSYSTEM='1', NO_COLOR='1')
    a, b = base/'a', base/'b'
    for root in (a, b):
        root.mkdir()
        for args in [('init', '-q'), ('remote', 'add', 'origin', 'https://example.org/team/project')]:
            subprocess.run(['/usr/bin/git', *args], cwd=root, check=True)
        (root/'.gitignore').write_text('.env\n')
    link, peer = a/'.env', b/'.env'
    link.write_text(original)
    link.chmod(0o600)
    cli(a, 'add', '.env')
    cli(a, 'link', 'on', '.env')
    cli(b, 'init')
    cli(a, 'config', 'sync', 'auto')
    shared = link.resolve(strict=True)
    assert link.is_symlink() and peer.samefile(shared)

    outside = base/'external.env'
    outside.write_text(external)
    outside.chmod(0o600)
    link.unlink()
    link.symlink_to(outside)
    saved = unchanged(outside)

    # On filesystems that track access times even a silent read is observable.
    os.utime(outside, ns=(1_000_000_000, outside.stat().st_mtime_ns))
    accessed = outside.stat().st_atime_ns
    summary = cli(a, 'status')
    assert 'foreign link' in summary.lower() and str(outside) in summary, summary
    report = json.loads(cli(a, 'status', '.env', '-w', '--json'))
    assert report['results'][0]['target'] == str(outside)
    assert 'content' not in report['results'][0]
    assert outside.stat().st_atime_ns == accessed
    detail = ' '.join(cli(a, 'status', '.env').split())
    for item in ('Current', str(outside), 'Expected', str(shared), 'Content different',
                 'stowaway push --use-local .env', 'stowaway restore .env'):
        assert item in detail, detail
    diff = cli(a, 'diff', '.env').splitlines()
    assert '-' + original.strip() in diff and '+' + external.strip() in diff

    # No bulk selector, preview or automatic event can stand in for consent.
    for args, codes in [
        (('push', '.env'), (1,)),
        (('pull', '.env'), (1,)),
        (('push', '--use-local', '--dry-run', '.env'), (0,)),
        (('restore', '--dry-run', '.env'), (0,)),
        (('push', '--use-local'), (0, 1, 2)),
        (('restore', '--all'), (0, 1)),
        (('push', '--use-local', '.en*'), (0, 1, 2)),
        (('restore', '.en*'), (0, 1)),
        (('status', '-w', '.env'), (0,)),
        (('event', 'enter'), (0,)),
    ]:
        cli(a, *args, codes=codes)
        assert link.readlink() == outside and unchanged(outside) == saved, args
        assert shared.read_text() == peer.read_text() == original, args

    cli(a, 'push', '--use-local', '.env')
    assert link.is_symlink() and link.samefile(shared) and peer.read_text() == external
    assert unchanged(outside) == saved

    # Restoration discards only the unexpected link, never its target.
    link.unlink()
    link.symlink_to(outside)
    outside.write_text(original)
    saved = unchanged(outside)
    cli(a, 'restore', '.env')
    assert link.is_symlink() and link.samefile(shared) and peer.read_text() == external
    assert unchanged(outside) == saved

    # Equal bytes with different permissions are still a disagreement.
    link.unlink()
    link.symlink_to(outside)
    outside.write_text(external)
    mode = stat.S_IMODE(shared.stat().st_mode)
    outside.chmod(mode ^ 0o040)
    saved = unchanged(outside)
    cli(a, 'pull', '.env', codes=(1,))
    assert link.readlink() == outside and unchanged(outside) == saved
    assert stat.S_IMODE(shared.stat().st_mode) == mode
    outside.chmod(mode)
    saved = unchanged(outside)
    cli(a, 'pull', '.env')
    assert link.is_symlink() and link.samefile(shared) and unchanged(outside) == saved

    dangling = base/'missing.env'
    link.unlink()
    link.symlink_to(dangling)
    assert 'target missing' in cli(a, 'status', '.env')
    cli(a, 'restore', '.env')
    assert link.is_symlink() and link.samefile(shared) and peer.read_text() == external
    assert not os.path.lexists(dangling)
    assert str(shared) in cli(a, 'status', '.env')

    link.unlink()
    link.symlink_to('../external.env')
    assert 'identical' in cli(a, 'status', '.env')
    link.unlink()
    indirect = base/'indirect'
    indirect.symlink_to(outside)
    link.symlink_to(indirect)
    assert 'unavailable' in cli(a, 'status', '.env')
    cli(a, 'push', '--use-local', '.env', codes=(1,))
    assert link.readlink() == indirect and unchanged(outside) == saved

    # A previous activation must never be treated as an external file.
    link.unlink()
    link.symlink_to(shared.parent.parent/'live-11111111-1111-1111-1111-111111111111'/'data')
    assert 'obsolete link' in cli(a, 'status', '.env')
    cli(a, 'restore', '.env', codes=(1,))
    assert link.is_symlink() and not link.exists() and unchanged(outside) == saved
