"""Register the original REA server and separate media extension via FreeHand.
The combined image is optional. Never replace an operator's conflicting entry.
"""
import json
import os
from pathlib import Path
import subprocess
import sys

FREEHAND = '/usr/local/bin/freehand'
SERVERS = {
    'rea': {'command': '/usr/local/bin/rea', 'args': ['mcp'], 'persistent': True},
    'media': {'command': '/usr/local/bin/python',
              'args': ['/opt/agentfactory/media_observation.py', '--stdio']},
}


def register():
    home = Path(os.environ['FREEHAND_HOME'])
    cfg = home/'config.json'
    existing = json.loads(cfg.read_text()) if cfg.exists() else {}
    known = existing.get('mcp_servers', {})
    if not isinstance(known, dict):
        raise ValueError('invalid MCP configuration')
    # Validate all conflicts before invoking any registration command.
    for name, spec in SERVERS.items():
        if name in known and known[name] != spec:
            raise ValueError('conflicting MCP configuration: '+name)
    for name, spec in SERVERS.items():
        if name not in known:
            command = [FREEHAND, 'mcp', 'add']
            if spec.get('persistent'):
                command += ['--persistent']
            command += [name, '--', spec['command'], *spec['args']]
            subprocess.run(command, check=True, stdout=sys.stderr, timeout=30)
    current = json.loads(cfg.read_text())
    if not all(current['mcp_servers'].get(n) == s for n,s in SERVERS.items()):
        raise ValueError('MCP registration did not match expected tools')


if __name__ == '__main__':
    if '-p' in sys.argv[1:] or '--print' in sys.argv[1:]:
        register()
    os.execv(FREEHAND, [FREEHAND, *sys.argv[1:]])
