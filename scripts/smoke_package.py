"""Run against a native syms archive on each release platform."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory


def smoke(archive):
    with TemporaryDirectory(prefix="syms smoke ") as tmp:
        root = Path(tmp)
        shutil.unpack_archive(archive, root)
        name = "syms.exe" if os.name == "nt" else "syms"
        exe = root / name
        home = root / "user home"
        env = dict(os.environ, HOME=str(home), USERPROFILE=str(home),
                   CLAUDE_CONFIG_DIR=str(home / ".claude"))
        if os.name == "nt":
            # A stock Windows install has no MinGW runtime DLLs on PATH.
            env["PATH"] = str(Path(os.environ["SystemRoot"]) / "System32")
        for client, config in [("codex", ".agents"), ("claude", ".claude")]:
            for _ in range(2):
                subprocess.run([exe, "install", client], env=env, check=True)
            skill = home / config / "skills/syms-first/SKILL.md"
            original = skill.read_bytes()
            assert b"escalate to GitNexus" in original
            customized = original + b"\nInspect the team handoff before changing shared code.\n"
            skill.write_bytes(customized)
            subprocess.run([exe, "install", client], env=env, check=True)
            assert skill.read_bytes() == customized
        installed = home / ".local/share/syms/bin" / name
        assert hashlib.sha256(installed.read_bytes()).digest() == hashlib.sha256(exe.read_bytes()).digest()
        project = root / "example project"
        project.mkdir()
        source = project / "sample.py"
        source.write_bytes(b"def hello():\r\n    return 1\r\n")
        assert "hello" in subprocess.check_output([installed, "exports", source], env=env, text=True)
        requests = [
            {"method": "initialize"},
            {"method": "tools/list"},
            {"method": "tools/call", "params": {"name": "syms_refs", "arguments": {"root": str(project), "query": "hello"}}},
        ]
        payload = "".join(json.dumps(dict(req, id=i+1, jsonrpc="2.0")) + "\n" for i, req in enumerate(requests))
        response = subprocess.run([installed, "mcp"], input=payload, env=env, capture_output=True, text=True, check=True, timeout=30)
        init, tools, refs = [json.loads(line)["result"] for line in response.stdout.splitlines()]
        assert "GitNexus" in init["instructions"]
        assert {t["name"] for t in tools["tools"]} == {"syms_" + cmd for cmd in
                "list exports imports deps dependents impact graph search refs changed flows trace rename communities community".split()}
        assert isinstance(refs["content"], list)
        assert "sample.py" in json.dumps(refs["structuredContent"])
        subprocess.run([installed, "rename", "--root", project, "--apply", "hello", "welcome"], env=env, check=True)
        assert source.read_bytes() == b"def welcome():\r\n    return 1\r\n"


if __name__ == "__main__":
    smoke(sys.argv[1])
