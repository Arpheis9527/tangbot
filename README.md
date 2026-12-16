# TangBot

凌烟阁决（funtang.gg）多账号代打助手。基于 FunBot（Anubis / Fun Longinus）与 DreamBot（Polygon / DramaChain）的 EIP-7702 多号框架合并改造。

> **当前状态：游戏合约尚未公布**。程序里所有游戏地址都留空；等官方公布后填入 `game.json` 即可。合约公布前，游戏相关的写操作全部被拒绝，只保留账号/密钥/分组/委托/交易兜底等基础功能。

> **服务器面板是独立程序**：远程服务器管理与部署不在本地 TangBot 内，见 [tangbot-serverpanel](https://github.com/Arpheis9527/tangbot-serverpanel)。本地版只保留本地“开始/设置”功能。

当前版本：**v0.2.3**（修复广播失败后待确认记录不释放的问题；Windows 命令行修复程序纳入构建；补齐多项历史回归测试）。

## 下载

- GitHub Releases：<https://github.com/Arpheis9527/tangbot/releases/latest>
- 主程序产物：`TangBot.exe`（Windows）、`TangBot-cli.exe`（Windows 命令行修复程序）、`TangBot-mac-amd64` / `TangBot-mac-arm64`（macOS Intel / Apple 芯片）、`tangbot-linux-amd64`（服务器）、`TangBot-v0.2.3-android.apk`（安卓）。
- Windows 命令行修复程序：`TangBot-cli.exe`（控制台子系统；和 GUI 共用同一份源码、同一版本号）。
- 安全监控产物：`TangBotMonitor.exe`、`TangBotMonitor-mac-amd64` / `TangBotMonitor-mac-arm64`、`tangbot-monitor-linux-amd64`；配置见 [monitor/README.md](monitor/README.md)。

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
- 账号组之间可转移队员账号（只移动本机密钥文件；链上名册、7702 委托、账户资产留在原地址）。
- 链上：EIP-7702 委托 / 取消委托、Squad 合约部署与可信字节码校验、批量入场、归集。
- 交易兜底：待确认交易的检查/重发、加速、撤回、撤回并重新部署；广播失败立即释放待确认记录，不再永久拦截后续交易；`-fix-pending`、`-force-deploy`；忙碌状态自动复位。
- Windows 另提供控制台修复程序 `TangBot-cli.exe`，可用 `-fix-pending`、`-force-deploy`、`-remove-seats`、改密/校验口令等需要看终端输出的命令；GUI 程序 `TangBot.exe` 不带控制台窗口。
- 安全：删号前检查代币与 gas 余额；绑定检查只提示不代绑；`game.json` 未填齐拒绝一切游戏写操作。
- 安全监控（独立进程）：只读监控 FT 转出和 DAI gas 异常减少，DeBox 仅私聊 / Telegram 推送。
- 界面：内嵌 Web 控制台（默认只监听本机），Windows 桌面窗口 / 浏览器模式 / 服务器模式。
- 安卓：可打包 APK（本地引擎 + WebView）。

## 构建

需要 Go 1.26+。

```powershell
# Windows 桌面端
go build -trimpath -ldflags "-s -w -H=windowsgui" -o TangBot.exe .
# Windows 命令行修复程序（不加 -H=windowsgui，终端能看到输出）
go build -trimpath -ldflags "-s -w" -o TangBot-cli.exe .
# macOS Intel / ARM
GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o TangBot-mac-amd64 .
GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o TangBot-mac-arm64 .
# 服务器（Linux）
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o tangbot-linux-amd64 .
```

或直接跑 `tools/build_all_targets.ps1` 一次出四个主程序 + 一个 Windows 命令行版本 + 四个监控程序（输出到 `dist/`）。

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

## 安全监控（只读，独立程序）

仓库的 `monitor/` 是从 DreamBot 移植的只读安全监控，独立运行，不修改 TangBot 的数据或配置：

- 监控 `watched` 地址的 FT 代币转出（转给未知地址时提示；转给监控内地址或 `known` 中的已知地址不提示）。
- 监控 DAI gas 异常减少：读取 DAI 余额，并用每地址 nonce 增量扣减 gas 估算；疑似转出时提示。
- 提醒通过 **DeBox 私聊** 或 Telegram；DeBox 强制只读 `private`，任何非 private 的 chat 类型会直接跳过，不会发群。
- FT 地址未公布时 `token` 留空，只监控 DAI gas，不猜旧币地址。
- 需要给出 `watched` 地址名单；监控不使用私钥，也不发链上交易。

构建：

```powershell
go build -trimpath -ldflags "-s -w" -o TangBotMonitor.exe ./monitor
```

详细配置、环境变量和 systemd 示例见 [monitor/README.md](monitor/README.md)。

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
monitor/              只读安全监控（独立进程、独立配置）
tools/                构建、发布、部署辅助脚本
cmd/                  离线工具（派生私钥、改密启动器、测试链）
deploy/               服务器 systemd 模板与安装脚本
deploytool/           本地部署工具（源码）
```

## 许可与致谢

- MIT，见 [LICENSE](LICENSE)。本项目基于 [fun-tool/funbot](https://github.com/fun-tool/funbot) 的 MIT 许可代码改造，并合入了 DreamBot 的部分功能；原版权声明保留。
- 界面视觉素材（`public/assets/` 下的印章、字体、背景图）来自 funtang.gg，仅作界面演示，**不在 MIT 许可覆盖范围内**；如需分发请自行替换或取得授权。
- 仅供技术研究与自用。多号参与、代打可能违反游戏规则，风险自担。
