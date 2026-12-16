# TangBot

凌烟阁决（funtang.gg）多账号代打助手。基于 FunBot（Anubis / Fun Longinus）与 DreamBot（Polygon / DramaChain）的 EIP-7702 多号框架合并改造。

> **当前状态：游戏合约尚未公布**。程序里所有游戏地址都留空；等官方公布后填入 `game.json` 即可。合约公布前，游戏相关的写操作全部被拒绝，只保留账号/密钥/分组/委托/交易兜底等基础功能。

## 下载

- GitHub Releases：<https://github.com/Arpheis9527/tangbot/releases/latest>
- 产物：`TangBot.exe`（Windows）、`TangBot-mac-amd64` / `TangBot-mac-arm64`（macOS Intel / Apple 芯片）、`tangbot-linux-amd64`（服务器）、`TangBot-v0.2.0-android.apk`（安卓）。
- Windows 便携包：`TangBot-v0.2.0-windows.zip`，内含 `TangBot.exe` 与同目录的 `bot-guide.html`。
- 机器人教程：`bot-guide.html`（也可以从程序内的“服务器”页直接打开）。

## 硬规则（写在代码里，不是提示）

1. **小号只绑本组主号**。任何"写上级/介绍人"的参数只来自本组主号；请求里带别的地址会被拒绝。
2. **主号没绑定上级时只提醒，不代绑**。部署 / 准备 / 开打前会查询主号上级；为空就暂停并提示"请手动完成主号的绑定"，程序不会给主号绑定任何地址或合约。
3. **没有任何默认游戏地址**。`arena` / `token` / `relations` / `uplineOf` 默认全空；没填齐前所有游戏写操作被拒绝。
4. **Squad 的上级（SHIFU）必须等于本组主号**，并在可信字节码校验里钉死。
5. **宗门（1–24）必须由用户手动选择**，没有默认值。

## 合约配置

程序同目录下的 `game.json`（首次启动会自动生成空模板）：

```json
{
  "enabled": false,
  "chainId": 6714,
  "arena": "",
  "token": "",
  "relations": "",
  "uplineOf": "",
  "gasToken": "0x83fd06F0846d9D90B3016bF670Efe2E0B11cDe14"
}
```

| 字段 | 说明 |
|---|---|
| `enabled` | 填完地址后改为 `true` |
| `arena` | 对局合约 |
| `token` | 通宝（FT）代币合约 |
| `relations` | 上级/宗门关系合约；留空时用 `arena` |
| `uplineOf` | 查上级的函数签名，例如 `masterOf(address)` |
| `gasToken` | 链级 gas 代币（Anubis 的 DAI），一般不用改 |

填好后在界面点「待公布」横幅旁的刷新，或调用 `POST /api/game/reload`，或在启动时自动读取。
`GET /api/relations/check` 可只读查询主号当前绑定的上级（为空表示未绑定）。
`GET /api/bindings/check` 只读检查全部小号是否绑定到本组主号。

## 数据与隔离

- 数据目录：程序同目录的 `data/<账号组>/keys.json`；`game.json` 在程序同目录。
- 默认监听 `127.0.0.1:8977`。
- 与 FunBot / DreamBot 不共用账号、密钥、配置、端口。

## 功能

- 账号：主号/子号导入、助记词派生、多账号组隔离、keystore 加密、改密/备份/恢复。
- 链上：EIP-7702 委托 / 取消委托、Squad 合约部署与可信字节码校验、批量入场、归集。
- 交易兜底：待确认交易的检查/重发、加速、撤回、撤回并重新部署；`-fix-pending`、`-force-deploy`；忙碌状态自动复位。
- 安全：删号前检查代币与 gas 余额；绑定检查只提示不代绑；`game.json` 未填齐拒绝一切游戏写操作。
- 界面：内嵌 Web 控制台（默认只监听本机），Windows 桌面窗口 / 浏览器模式 / 服务器模式。
- 安卓：可打包 APK（本地引擎 + WebView）。
- 服务器操作面板：界面“服务器”页内配置服务器、选择/导入本地账号组，通过 SSH 部署带 systemd 限制和守护的 TangBot；支持 DeBox / Telegram 推送和拉取收益结果。

## 服务器操作面板

程序中的“服务器”页包含本地版本的全部功能，并增加：

- 服务器列表、SSH 密码（可选“记住”，仅保存在本机）、本机部署公钥；服务器多于一台时用下拉选择，只有一台时不显示下拉。
- 本地账号组路径读取、多选/全选、新建空组，以及把外部路径选中的组导入本机默认账号组目录。
- 账号解锁口令用密码框隐藏、带小眼睛按钮。口令只在当前运行内存中校验，**不写入本机配置**；确认能解锁后才随部署上传，服务器端保存在 `/opt/tangbot/secrets/unlock.secret`，不再放在账号组目录。
- 账号组上传：主账号组映射为服务器的 `main` 组，其余选中组保留组名；只运行本次选中的组，未选中的现有服务器账号组会移到 `/opt/tangbot/disabled-groups/<时间>/` 停用而不会直接删除。
- 系统服务：自动安装/更新 Linux 程序、systemd 资源限制、2 分钟健康与内存守护；部署中途失败会尽量恢复原来的 TangBot 服务。
- 机器人推送：可配置 DeBox 或 Telegram，一键测试。DeBox 通知固定使用私聊（`private`），不会发到群聊。DeBox 创建流程、Telegram 流程和可选的域名/反向代理说明在 `bot-guide.html`，也内嵌在程序中。
- 拉取服务器记录的结果：默认保存到系统下载目录，也可以在界面里指定本机目录；同名文件不会覆盖。

> 注意：服务器需要 Linux + systemd，并且登录用户要能使用 `systemctl`、写 `/opt` 和 `/etc/systemd/system`（通常为 root）。当前 SSH 连接不校验主机密钥指纹，只适合在自己的可信网络中使用；确认无误后再部署。账号解锁口令必须能同时解锁本次选中的账号组。

## 构建

需要 Go 1.26+。

```powershell
# Windows 桌面端
go build -trimpath -ldflags "-s -w -H=windowsgui" -o TangBot.exe .
# macOS Intel / ARM
GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o TangBot-mac-amd64 .
GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o TangBot-mac-arm64 .
# 服务器（Linux）
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o tangbot-linux-amd64 .
```

或直接跑 `tools/build_all_targets.ps1` 一次出四个（输出到 `dist/`）。

### 安卓

仓库包含 Android 工程源码 `android/`（包名 `gg.tangbot.mobile`），但不含构建产物和签名密钥。

```powershell
# 1) 用 NDK 编译 JNI 库（arm64）；把路径换成你的 NDK
$env:CC="<ndk>/toolchains/llvm/prebuilt/windows-x86_64/bin/aarch64-linux-android26-clang.cmd"
$env:CGO_ENABLED=1; $env:GOOS=android; $env:GOARCH=arm64
go build -buildmode=c-shared -tags androidlib -trimpath -ldflags "-s -w" `
  -o android/app/src/main/jniLibs/arm64-v8a/libtangbot.so .

# 2) 准备签名密钥（首次；之后一直用同一把，务必备份）
keytool -genkeypair -keystore android/out/tangbot.jks -alias tangbot `
  -keyalg RSA -keysize 2048 -validity 10000

# 3) 打包并签名
$env:ANDROID_SDK_ROOT="<android sdk>"
$env:JAVA_HOME="<jdk 17>"
$env:TANGBOT_ANDROID_ROOT="android"
$env:TANGBOT_KS_PASS="你的签名口令"
python tools/build_apk.py
```

> 目前 Squad 合约的不可变量还沿用旧游戏的值，只有在拿到新 ABI 重新生成 `squad_gen.go` 后才能部署/连接；在那之前部署按钮会因 `game.json` 未填而被拒绝。

## 自动更新

客户端启动/点「检查更新」会读取本仓库 `update/` 下的清单：

- `update/pc-version.json`（Windows）
- `update/mac-version.json`（macOS）
- `update/version.json`（安卓）

清单里的 `url` 指向 GitHub Releases 的产物，`sha256` 为对应文件的校验值。发布新版本时同步更新这些文件即可。

## 目录

```
*.go                  Go 后端：账号、委托、批量打局、交易管线、更新等
public/               内嵌 Web 界面
contracts/            Squad 合约源码
android/              安卓工程（Java + WebView）
tools/                构建、发布、部署辅助脚本
cmd/                  离线工具（派生私钥、改密启动器、测试链）
deploy/               服务器 systemd 模板与安装脚本
deploytool/           本地部署工具（源码）
```

## 许可与致谢

- MIT，见 [LICENSE](LICENSE)。本项目基于 [fun-tool/funbot](https://github.com/fun-tool/funbot) 的 MIT 许可代码改造，并合入了 DreamBot 的部分功能；原版权声明保留。
- 界面视觉素材（`public/assets/` 下的印章、字体、背景图）来自 funtang.gg，仅作界面演示，**不在 MIT 许可覆盖范围内**；如需分发请自行替换或取得授权。
- 仅供技术研究与自用。多号参与、代打可能违反游戏规则，风险自担。
