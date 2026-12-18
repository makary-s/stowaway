#!/usr/bin/env python3
"""Exercise both installers in a fresh home without fetching or publishing a release."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1]
go = json.loads(subprocess.check_output(['go', 'env', '-json', 'GOCACHE', 'GOMODCACHE', 'GOOS', 'GOARCH']))


def run(*args, fail=False):
    result = subprocess.run(args, cwd=source, capture_output=True, text=True)
    assert (result.returncode != 0) == fail, (args, result.stderr, result.stdout)
    return result.stdout.strip()


with tempfile.TemporaryDirectory() as tmp:
    home = Path(tmp).resolve()
    source = home/'test checkout'
    tools = home/'tools'
    tools.mkdir()
    (source/'scripts').mkdir(parents=True)
    for file in root.glob('*.go'):
        shutil.copy2(file, source/file.name)
    for name in ('go.mod', 'go.sum', 'install.sh', 'scripts/install-dev', 'scripts/build'):
        shutil.copy2(root/name, source/name)
    shutil.copytree(root/'internal', source/'internal')
    os.environ.update(HOME=str(home), XDG_DATA_HOME=str(home/'data'), XDG_CONFIG_HOME=str(home/'config'),
                      XDG_CACHE_HOME=str(home/'cache'), PATH=str(tools)+os.pathsep+os.environ['PATH'],
                      GOCACHE=go['GOCACHE'], GOMODCACHE=go['GOMODCACHE'], CGO_ENABLED='0')
    asset = 'stowaway-' + go['GOOS'] + '-' + go['GOARCH']
    tag = 'v2.0.1'
    install = source/'install.sh'
    dev = source/'scripts/install-dev'
    target = home/'.local/bin/stowaway'
    target.parent.mkdir(parents=True)
    keep = home/'data/keep'
    keep.parent.mkdir()
    keep.write_text('private')

    # No GitHub traffic, including for invalid invocations.
    (tools/'gh').write_text('#!/bin/sh\nexit 1\n')
    (tools/'curl').write_text("""#!/bin/sh
set -eu
touch "$HOME/requested"
while [ "$1" != -o ]; do shift; done
case "$3" in
    https://github.com/makary-s/stowaway/releases/download/v2.0.1/*) cp "$HOME/${3##*/}" "$2" ;;
    *) exit 1 ;;
esac
""")
    for tool in tools.iterdir():
        tool.chmod(0o700)
    for args in ((), ('--version', 'v1.0.0'), ('--version', 'latest')):
        run(install, *args, fail=True)
    target.write_text('#!/bin/sh\ntouch "$HOME/executed"\n')
    target.chmod(0o700)
    original = target.read_bytes()
    for args in ((dev,), (dev, '--force'), (install, '--version', tag), (install, '--uninstall')):
        run(*args, fail=True)
        assert target.read_bytes() == original
    assert not (home/'requested').exists() and not (home/'executed').exists()
    target.unlink()
    run(dev)
    assert target.is_symlink() and target.resolve() == source/'dist/stowaway'
    assert run(target, '--version') == 'stowaway dev'
    run(install, '--uninstall')
    assert not target.is_symlink() and (source/'dist/stowaway').is_file()
    run(install, '--uninstall')

    run('go', 'build', '-trimpath', '-ldflags=-s -w -X main.version='+tag, '-o', home/asset, '.')
    checks = home/'checksums.txt'
    checks.write_text('0'*64 + '  ' + asset + '\n')
    run(install, '--version', tag, fail=True)
    assert not target.exists()
    digest = hashlib.sha256((home/asset).read_bytes()).hexdigest()
    checks.write_text(digest + '  ' + asset + '\n')
    run(install, '--version', tag)
    assert run(target, '--version') == 'stowaway '+tag
    assert json.loads(run(target, 'event', 'notify', '--json'))['schemaVersion'] == 2

    # A replacement at the same path must survive even with an old receipt.
    target.rename(home/'saved')
    target.write_bytes(original)
    run(install, '--uninstall', fail=True)
    assert target.read_bytes() == original
    target.unlink()
    (home/'saved').rename(target)
    run(install, '--uninstall')
    assert not target.exists() and not list(target.parent.iterdir())
    assert keep.read_text() == 'private'
