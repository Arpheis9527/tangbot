# -*- coding: utf-8 -*-
"""上传 macOS 原始二进制并生成 mac-version.json（供 Mac 自动更新）。"""
import hashlib
import json
import os
import subprocess
import sys
import tempfile

HOST = os.environ.get("TANGBOT_HOST", "root@your-server")
KEY = os.environ.get("TANGBOT_SSH_KEY", "")
BASE = os.environ.get("TANGBOT_BASE_URL", "https://example.com/tangbot")
REMOTE_DIR = "/opt/tangbot-download"


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def scp(path, remote_name):
    subprocess.run(
        ["scp", "-i", KEY, "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes", path, f"{HOST}:{REMOTE_DIR}/{remote_name}"],
        check=True,
    )


def main():
    version = sys.argv[1]
    code = sys.argv[2]
    notes = sys.argv[3] if len(sys.argv) > 3 else ""
    intel = os.path.join(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))), "out", "TangBot-darwin-amd64")
    arm = os.path.join(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))), "out", "TangBot-darwin-arm64")
    scp(intel, "TangBot-macOS-intel.bin")
    scp(arm, "TangBot-macOS-arm64.bin")
    manifest = {
        "versionCode": int(code),
        "versionName": version,
        "notes": notes,
        "intel": {"url": f"{BASE}/TangBot-macOS-intel.bin", "sha256": sha256(intel)},
        "arm": {"url": f"{BASE}/TangBot-macOS-arm64.bin", "sha256": sha256(arm)},
    }
    tmp = os.path.join(tempfile.gettempdir(), "mac-version.json")
    with open(tmp, "w", encoding="utf-8", newline="\n") as f:
        json.dump(manifest, f, ensure_ascii=False)
    scp(tmp, "mac-version.json")
    print(json.dumps(manifest, ensure_ascii=False))


if __name__ == "__main__":
    main()
