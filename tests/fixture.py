"""Use the normal plugin protocol for disposable working copies."""
import json
import os
from pathlib import Path
import sys


def environment(base, project_id="fixture", ignore=None):
    config = base / "config/stowaway"
    plugins = config / "plugins" / "fixture"
    plugins.mkdir(parents=True)
    (config / "stowaway.yaml").write_text("plugins: [fixture]\n")
    (plugins / "plugin.yaml").write_text(json.dumps({
        "name": "fixture",
        "resolver": [sys.executable, str(Path(__file__).resolve()), project_id],
        "tracked": ["true"],  # These disposable copies have no indexed paths.
        "ignore": ignore or {"files": [".gitignore"]},
    }))
    return dict(os.environ, XDG_CONFIG_HOME=str(config.parent), XDG_DATA_HOME=str(base / "data"))


if __name__ == "__main__":
    print(json.dumps({"id": sys.argv[1], "root": sys.argv[2]}))
