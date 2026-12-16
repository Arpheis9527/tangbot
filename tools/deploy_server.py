# -*- coding: utf-8 -*-
"""分片上传 tangbot-linux-amd64 到服务器，校验 sha256 后安装并重启服务。

用法：
    set TANGBOT_SSH_KEY=C:\\path\\to\\id_ed25519
    set TANGBOT_HOST=root@your-server
    python deploy_server.py [本地二进制路径]

环境变量：
    TANGBOT_SSH_KEY   SSH 私钥路径（默认 ~/.ssh/id_ed25519）
    TANGBOT_HOST      服务器地址，如 root@1.2.3.4
    TANGBOT_REMOTE    远端二进制路径（默认 /opt/tangbot/tangbot）
"""
import hashlib
import os
import subprocess
import sys
import tempfile

KEY = os.environ.get("TANGBOT_SSH_KEY", os.path.expanduser("~/.ssh/id_ed25519"))
HOST = os.environ.get("TANGBOT_HOST", "")
REMOTE = os.environ.get("TANGBOT_REMOTE", "/opt/tangbot/tangbot")
DEFAULT_BIN = os.path.join("out", "tangbot-linux-amd64")
CHUNK = 3 * 1024 * 1024
OPTS = ["-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15"]
SSH = ["ssh", "-i", KEY] + OPTS
SCP = ["scp", "-i", KEY] + OPTS


def run(args):
    r = subprocess.run(args, capture_output=True, text=True)
    if r.returncode != 0:
        raise SystemExit(f"failed: {args[0]}\n{r.stdout}\n{r.stderr}")
    return r.stdout.strip()


def main():
    if not HOST:
        raise SystemExit("请先设置 TANGBOT_HOST，例如 set TANGBOT_HOST=root@1.2.3.4")
    binary = sys.argv[1] if len(sys.argv) > 1 else DEFAULT_BIN
    data = open(binary, "rb").read()
    sha = hashlib.sha256(data).hexdigest()
    tmp = tempfile.mkdtemp(prefix="tangbot-deploy-")
    parts = []
    for i, off in enumerate(range(0, len(data), CHUNK)):
        p = os.path.join(tmp, f"part{i:02d}")
        open(p, "wb").write(data[off:off + CHUNK])
        parts.append(p)
    for p in parts:
        run(SCP + [p, f"{HOST}:/tmp/{os.path.basename(p)}"])
    names = " ".join(f"/tmp/{os.path.basename(p)}" for p in parts)
    remote_sha = run(SSH + [HOST, f"cat {names} > /tmp/tangbot-new && sha256sum /tmp/tangbot-new | cut -d' ' -f1 && rm -f {names}"])
    if remote_sha != sha:
        raise SystemExit(f"sha mismatch: local {sha} remote {remote_sha}")
    out = run(SSH + [HOST,
        "set -e; ts=$(date +%Y%m%d%H%M); cp {r} {r}.bak-$ts; install -m 755 /tmp/tangbot-new {r}; rm -f /tmp/tangbot-new; "
        "systemctl restart tangbot; sleep 4; systemctl is-active tangbot; sha256sum {r} | cut -d' ' -f1".format(r=REMOTE)])
    print(out)
    print("local sha256:", sha)


if __name__ == "__main__":
    main()
