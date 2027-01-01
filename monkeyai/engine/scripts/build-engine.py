#!/usr/bin/env python3
"""按目标架构构建静态 PID 1 并嵌入 Engine，不修改工作树或安装清单。"""
import argparse
import base64
import json
import os
from pathlib import Path
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--arch', required=True, choices=['amd64', 'arm64'])
parser.add_argument('--version', default='dev')
parser.add_argument('--output', required=True, type=Path)
args = parser.parse_args()
env = {**os.environ, 'GOOS': 'linux', 'GOARCH': args.arch, 'CGO_ENABLED': '0'}
cmd = ['go', 'build', '-trimpath', '-buildvcs=false']
with tempfile.TemporaryDirectory() as tmp:
    work = Path(tmp)
    binary = work / 'monkeyai-init'
    subprocess.run([*cmd, '-ldflags=-s -w', '-o', str(binary), './cmd/monkeyai-init'], cwd=root, env=env, check=True)
    data = base64.b64encode(binary.read_bytes()).decode('ascii')
    source = work / 'payload.go'
    source.write_text('package initbin\nconst encoded = "' + data + '"\n')
    overlay = work / 'overlay.json'
    overlay.write_text(json.dumps({'Replace': {str(root / 'internal/initbin/payload.go'): str(source)}}))
    subprocess.run([*cmd, '-overlay', str(overlay), '-ldflags', f'-s -w -X main.version={args.version}',
                    '-o', str(args.output.resolve()), './cmd/monkeyai-engine'], cwd=root, env=env, check=True)
