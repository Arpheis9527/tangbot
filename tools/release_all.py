# -*- coding: utf-8 -*-
"""一条命令把当前构建发布到 vps1 与 GitHub（不再逐项确认）。

用法：
  python tools/release_all.py 1.34 35 35 "更新说明"

前提：已构建好
  out/TangBot.exe、out/tangbot-linux-amd64、dist/TangBot-android.apk、
  dist/TangBot-macOS-intel.zip、dist/TangBot-macOS-arm64.zip
环境变量：GH_TOK（GitHub token）、TANGBOT_SSH_KEY（部署私钥路径）
"""
import json
import os
import re
import subprocess
import sys
import urllib.request

REPO = "Arpheis9527/tangbot"
API = f"https://api.github.com/repos/{REPO}"
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DIST = os.path.join(os.path.dirname(ROOT), "dist")
OUT = os.path.join(os.path.dirname(ROOT), "out")
TOKEN = os.environ.get("GH_TOK", "")
H = {"Authorization": "token " + TOKEN, "User-Agent": "dsh", "Accept": "application/vnd.github+json"}
PY = sys.executable


def run(cmd, **kw):
    print("+", " ".join(cmd))
    subprocess.run(cmd, check=True, **kw)


def gh(url, obj=None, method="GET"):
    data = None if obj is None else json.dumps(obj, ensure_ascii=False).encode("utf-8")
    req = urllib.request.Request(url, data=data, headers={**H, "Content-Type": "application/json"}, method=method)
    return json.loads(urllib.request.urlopen(req, timeout=120).read().decode("utf-8"))


def upload(rel_id, path, name, ctype="application/octet-stream"):
    data = open(path, "rb").read()
    req = urllib.request.Request(
        f"https://uploads.github.com/repos/{REPO}/releases/{rel_id}/assets?name={name}",
        data=data,
        headers={"Authorization": "token " + TOKEN, "User-Agent": "dsh", "Content-Type": ctype},
        method="POST",
    )
    asset = json.loads(urllib.request.urlopen(req, timeout=600).read().decode("utf-8"))
    print("  uploaded", asset["name"], asset["size"])


def main():
    version, code, pc_code, note = sys.argv[1:5]
    ver = f"v{version}"
    apk = os.path.join(DIST, "TangBot-android.apk")
    win = os.path.join(OUT, "TangBot.exe")
    linux = os.path.join(OUT, "tangbot-linux-amd64")
    macs = [os.path.join(DIST, "TangBot-macOS-intel.zip"), os.path.join(DIST, "TangBot-macOS-arm64.zip")]

    # 1. 服务器：APK、PC、macOS、服务端
    run([PY, os.path.join(os.path.dirname(ROOT), "publish_apk.py"), apk, code, version, note])
    env = dict(os.environ, TANGBOT_BASE_URL="https://example.com/tangbot", PYTHONIOENCODING="utf-8")
    env.setdefault("TANGBOT_SSH_KEY", os.environ.get("TANGBOT_SSH_KEY", ""))
    run([PY, os.path.join(ROOT, "tools", "publish_pc.py"), win, pc_code, version, note], env=env)
    run([PY, os.path.join(os.path.dirname(ROOT), "deploy_server.py"), linux], env=env)
    key = os.environ.get("TANGBOT_SSH_KEY", "")
    if key:
        run(["scp", "-i", key, "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes", *macs,
             "root@your-server:/opt/tangbot-download/"])

    # 2. Git 提交并推送
    run(["git", "-C", ROOT, "add", "-A"])
    run(["git", "-C", ROOT, "-c", "user.name=TangBot", "-c", "user.email=tangbot@example.com",
         "commit", "-m", f"release: v{version} {note}"], env=dict(os.environ))
    push = ["git", "-C", ROOT, "push", "origin", "release/v1.9"]
    if subprocess.run(push).returncode != 0:
        proxy = ["git", "-C", ROOT, "-c", "http.proxy=http://127.0.0.1:7890",
                 "-c", "https.proxy=http://127.0.0.1:7890", "push", "origin", "release/v1.9"]
        subprocess.run(proxy, check=True)

    # 3. GitHub Release + 资产
    body = f"## TangBot {ver}\n\n{note}\n\n安卓安装包：`TangBot-android.apk`（versionCode {code}）\n"
    try:
        rel = gh(f"{API}/releases/tags/{ver}")
    except Exception:
        rel = gh(f"{API}/releases", {
            "tag_name": ver, "target_commitish": "release/v1.9", "name": f"TangBot {ver}",
            "body": body, "draft": False, "prerelease": False,
        }, "POST")
    have = {a["name"] for a in rel.get("assets", [])}
    for path, name, ctype in [
        (apk, "TangBot-android.apk", "application/vnd.android.package-archive"),
        (macs[0], "TangBot-macOS-intel.zip", "application/zip"),
        (macs[1], "TangBot-macOS-arm64.zip", "application/zip"),
        (win, "TangBot.exe", "application/vnd.microsoft.portable-executable"),
    ]:
        if os.path.exists(path) and name not in have:
            upload(rel["id"], path, name, ctype)

    # 4. 只保留最新 Release
    try:
        releases = gh(f"{API}/releases?per_page=100")
        for r in releases:
            if r["tag_name"] != ver:
                gh(f"{API}/releases/{r['id']}", method="DELETE")
                try:
                    gh(f"{API}/git/refs/tags/{r['tag_name']}", method="DELETE")
                except Exception:
                    pass
                print("  removed", r["tag_name"])
    except Exception as e:
        print("  cleanup skipped:", e)
    print("done", ver)


if __name__ == "__main__":
    main()
