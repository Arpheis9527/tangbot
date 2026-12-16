# tools

构建、发布、部署辅助脚本。所有服务器地址与密钥都通过环境变量传入，仓库内不含真实值。

## deploy_server.py

分片上传 `tangbot-linux-amd64` 到服务器，校验 sha256 后替换二进制并重启 systemd 服务。

```powershell
$env:TANGBOT_SSH_KEY="$HOME\.ssh\id_ed25519"
$env:TANGBOT_HOST="root@your-server"
python tools/deploy_server.py out/tangbot-linux-amd64
```

可选：`TANGBOT_REMOTE`（默认 `/opt/tangbot/tangbot`）。

## publish_apk.py

上传 APK 和 `version.json`，供 App 内自动更新。

```powershell
$env:TANGBOT_HOST="root@your-server"
$env:TANGBOT_SSH_KEY="$HOME\.ssh\id_ed25519"
$env:TANGBOT_BASE_URL="https://example.com/tangbot"
python tools/publish_apk.py dist/TangBot-android.apk 10 1.9 "更新说明"
```

可选：`TANGBOT_REMOTE_DIR`（默认 `/opt/tangbot-download`）。

## build_apk.py

用 NDK 编译 `libtangbot.so`，再用 aapt2/javac/d8/apksigner 打包签名 APK。

```powershell
$env:TANGBOT_KS_PASS="你的签名密码"
python tools/build_apk.py
```

签名文件默认在 `out/tangbot.jks`，不会入库。

## keccak_check.py

计算函数选择器、事件 topic，调试合约用。

## publish_pc.py

上传 PC 版 `TangBot.exe` 和 `pc-version.json`，供 PC 客户端自动更新。

```powershell
$env:TANGBOT_HOST="root@your-server"
$env:TANGBOT_SSH_KEY="$HOME\.ssh\id_ed25519"
$env:TANGBOT_BASE_URL="https://example.com/tangbot"
python tools/publish_pc.py out/TangBot.exe 13 1.12 "更新说明"
```

客户端启动后请求 `pc-version.json`，版本号更大时弹窗确认，下载校验 sha256 后自动替换并重启。
