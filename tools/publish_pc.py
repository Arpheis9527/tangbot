# -*- coding: utf-8 -*-
"""发布 PC 版：分片上传 TangBot.exe + 写 pc-version.json（供客户端自动更新）。

用法：
    set TANGBOT_HOST=root@your-server
    python tools/publish_pc.py <TangBot.exe> <versionCode> <versionName> [更新说明]

环境变量：TANGBOT_SSH_KEY / TANGBOT_HOST / TANGBOT_BASE_URL / TANGBOT_REMOTE_DIR
"""
import hashlib
import json
import os
import subprocess
import sys
import tempfile

KEY = os.environ.get("TANGBOT_SSH_KEY", os.path.expanduser("~/.ssh/id_ed25519"))
HOST = os.environ.get("TANGBOT_HOST", "")
BASE = os.environ.get("TANGBOT_BASE_URL", "https://example.com/tangbot").rstrip("/")
REMOTE_DIR = os.environ.get("TANGBOT_REMOTE_DIR", "/opt/tangbot-download")
CHUNK = 3 * 1024 * 1024
OPTS = ["-i", KEY, "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15"]


def run(args):
    r = subprocess.run(args, capture_output=True, text=True)
    if r.returncode != 0:
        raise SystemExit(f"failed: {args[0]}\n{r.stdout}\n{r.stderr}")
    return r.stdout.strip()


def main():
    if len(sys.argv) < 4:
        raise SystemExit(__doc__)
    if not HOST:
        raise SystemExit("请先设置 TANGBOT_HOST")
    exe = sys.argv[1]
    code = int(sys.argv[2])
    name = sys.argv[3]
    notes = sys.argv[4] if len(sys.argv) > 4 else ""
    data = open(exe, "rb").read()
    sha = hashlib.sha256(data).hexdigest()
    meta = {"versionCode": code, "versionName": name,
            "url": BASE + "/TangBot.exe", "sha256": sha, "notes": notes}
    tmp = tempfile.mkdtemp(prefix="tangbot-pc-")
    json_path = os.path.join(tmp, "pc-version.json")
    with open(json_path, "w", encoding="utf-8", newline="\n") as f:
        json.dump(meta, f, ensure_ascii=False, separators=(",", ":"))

    parts = []
    for i, off in enumerate(range(0, len(data), CHUNK)):
        p = os.path.join(tmp, f"part{i:02d}")
        open(p, "wb").write(data[off:off + CHUNK])
        parts.append(p)
    for p in parts:
        run(["scp"] + OPTS + [p, f"{HOST}:/tmp/{os.path.basename(p)}"])
    names = " ".join(f"/tmp/{os.path.basename(p)}" for p in parts)
    remote_sha = run(["ssh"] + OPTS + [HOST,
        f"cat {names} > /tmp/TangBot-new.exe && sha256sum /tmp/TangBot-new.exe | cut -d' ' -f1 && rm -f {names}"])
    if remote_sha != sha:
        raise SystemExit(f"sha mismatch: local {sha} remote {remote_sha}")
    run(["scp"] + OPTS + [json_path, f"{HOST}:/tmp/pc-version.json"])
    out = run(["ssh"] + OPTS + [HOST,
        f"install -m 755 /tmp/TangBot-new.exe {REMOTE_DIR}/TangBot.exe && "
        f"install -m 644 /tmp/pc-version.json {REMOTE_DIR}/pc-version.json && "
        f"rm -f /tmp/TangBot-new.exe /tmp/pc-version.json && "
        f"sha256sum {REMOTE_DIR}/TangBot.exe | cut -d' ' -f1"])
    print("remote sha256:", out)
    print("version:", name, code, "sha:", sha)
    print("check:", BASE + "/pc-version.json")


if __name__ == "__main__":
    main()
