# -*- coding: utf-8 -*-
"""发布安卓安装包：上传 APK 和 version.json，供 App 内自动更新检查。

用法：
    set TANGBOT_HOST=root@your-server
    set TANGBOT_SSH_KEY=C:\\path\\to\\id_ed25519
    python publish_apk.py <apk路径> <versionCode> <versionName> [更新说明]

环境变量：
    TANGBOT_SSH_KEY   SSH 私钥路径（默认 ~/.ssh/id_ed25519）
    TANGBOT_HOST      服务器地址，如 root@1.2.3.4
    TANGBOT_BASE_URL  下载地址前缀（默认 https://example.com/tangbot）
    TANGBOT_REMOTE_DIR 远端目录（默认 /opt/tangbot-download）
"""
import hashlib
import json
import os
import subprocess
import sys

KEY = os.environ.get("TANGBOT_SSH_KEY", os.path.expanduser("~/.ssh/id_ed25519"))
HOST = os.environ.get("TANGBOT_HOST", "")
BASE = os.environ.get("TANGBOT_BASE_URL", "https://example.com/tangbot").rstrip("/")
REMOTE_DIR = os.environ.get("TANGBOT_REMOTE_DIR", "/opt/tangbot-download")
URL = BASE + ".apk"
VERSION_URL = BASE + "/version.json"


def main():
    if len(sys.argv) < 4:
        raise SystemExit(__doc__)
    if not HOST:
        raise SystemExit("请先设置 TANGBOT_HOST，例如 set TANGBOT_HOST=root@1.2.3.4")
    apk = sys.argv[1]
    code = int(sys.argv[2])
    name = sys.argv[3]
    notes = sys.argv[4] if len(sys.argv) > 4 else ""
    data = open(apk, "rb").read()
    sha = hashlib.sha256(data).hexdigest()
    meta = {"versionCode": code, "versionName": name, "url": URL, "sha256": sha, "notes": notes}
    tmp = os.path.join(os.path.dirname(apk) or ".", "version.json")
    with open(tmp, "w", encoding="utf-8", newline="\n") as f:
        json.dump(meta, f, ensure_ascii=False, separators=(",", ":"))
    opts = ["-i", KEY, "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes"]
    subprocess.run(["scp"] + opts + [apk, HOST + ":/tmp/TangBot-android.apk"], check=True, capture_output=True)
    subprocess.run(["scp"] + opts + [tmp, HOST + ":/tmp/version.json"], check=True, capture_output=True)
    remote = (
        f"install -m 644 /tmp/TangBot-android.apk {REMOTE_DIR}/TangBot-android.apk && "
        f"install -m 644 /tmp/version.json {REMOTE_DIR}/version.json && "
        "rm -f /tmp/TangBot-android.apk /tmp/version.json && "
        f"sha256sum {REMOTE_DIR}/TangBot-android.apk | cut -d' ' -f1"
    )
    out = subprocess.run(["ssh"] + opts + [HOST, remote], check=True, capture_output=True, text=True)
    print("remote sha256:", out.stdout.strip())
    print("version:", name, code, "sha:", sha)
    print("check:", VERSION_URL)


if __name__ == "__main__":
    main()
