# TangBot 安全监控（只读）

`TangBotMonitor` / `tangbot-monitor` 是独立运行的只读链上监控进程，移植 DreamBot 的
`monitor`：监控配置里的地址是否把 **FT**（游戏代币）转给未知地址，或 **DAI gas** 余额异常减少。
它不需要私钥，不发链上交易，只调用只读 RPC，并通过 **DeBox 私聊 / Telegram** 推送。

## 原则

- **DeBox 只私聊，绝不发群**：只读 `TANGBOT_DEBOX_APP_KEY`、`TANGBOT_DEBOX_CHAT_ID`。
  如果 `TANGBOT_DEBOX_CHAT_TYPE` 为空或 `private`，按私聊发送；如果是 `group` 等其他值，
  本进程会跳过 DeBox 推送并记录警告，不会改发群聊。
- **不猜游戏合约**：`token`（FT）默认留空。官方公布并确认后自行填写；留空时只监控 DAI gas。
- DAI 是 Anubis 链的 gas 代币，地址默认 `0x83fd06F0846d9D90B3016bF670Efe2E0B11cDe14`。
- 只读：仅使用 `eth_blockNumber`、`eth_call`、`eth_getTransactionCount`、`eth_getLogs`。
- 监控名单、已知地址和 gas 配对地址都在 `config.json` 里手工维护；不要放私钥或助记词。

## 配置

复制 `config.example.json` 为 `config.json`，把 `watched` 换成你实际要监控的地址。
`watched` 的 `address` 必须是不含标签的地址，`kind` 建议写 `master` / `member` / `mentor`；
`group` 和 `label` 只用于提醒文字。

主要字段：

| 字段 | 说明 |
|---|---|
| `rpc` | Anubis RPC 列表；留空使用内置五个 |
| `pollSeconds` | 轮询间隔，默认 60 秒 |
| `token` | FT 代币地址；留空则关闭 FT 转账监控 |
| `tokenSymbol` | 提醒里显示的代币名称，默认 `FT` |
| `gasToken` | DAI 地址；默认是 Anubis 链级 DAI |
| `minToken` | 小于这个数量的 FT 转出不告警 |
| `minGas` | DAI 下降达到这个值才进入告警判断 |
| `gasPerTx` | 每笔交易允许扣除的 gas 估算（DAI）；和 nonce 增量一起扣减 |
| `stateFile` | 状态文件，保存上次区块、余额/ nonce 快照；建议放受限目录并备份 |
| `envFile` | 可选，加载 `TANGBOT_DEBOX_*` / `TANGBOT_TG_*` 等环境变量 |
| `explorerBase` | 交易链接前缀，默认 `https://browser.anubispace.org` |
| `watched` | 被监控地址（主号、队员、可选星探） |
| `known` | 已知地址（如 Arena、Lineage、Squad、归集钱包等）；从监控地址转到这些地址不告警 |
| `gasPeers` | 其它组的资金/归集地址；它们的 DAI 增加会用来识别“组间内部转账” |

### 通知环境变量

```text
TANGBOT_DEBOX_APP_KEY=...
TANGBOT_DEBOX_CHAT_ID=...
# 可留空或设为 private；任何非 private 值都会让监控跳过 DeBox
TANGBOT_DEBOX_CHAT_TYPE=private
TANGBOT_TG_TOKEN=...
TANGBOT_TG_CHAT=...
```

DeBox 私聊对象就是 `TANGBOT_DEBOX_CHAT_ID`；不要填群 ID。没有配置时监控仍会记录异常日志。

## 构建

在 TangBot 仓库根目录：

```powershell
# Windows
go build -trimpath -ldflags "-s -w" -o TangBotMonitor.exe ./monitor

# Linux 服务器
$env:GOOS="linux"; $env:GOARCH="amd64"
go build -trimpath -ldflags "-s -w" -o tangbot-monitor-linux-amd64 ./monitor

# macOS
$env:GOOS="darwin"; $env:GOARCH="amd64"
go build -trimpath -ldflags "-s -w" -o TangBotMonitor-mac-amd64 ./monitor
$env:GOARCH="arm64"
go build -trimpath -ldflags "-s -w" -o TangBotMonitor-mac-arm64 ./monitor
```

仓库里的 `tools/build_all_targets.ps1` 也会一并构建这四个监控二进制。

## 运行

```powershell
# 先跑一轮诊断（不进入常驻循环）
./TangBotMonitor.exe -config config.json -once

# 发一条测试消息（仍只走私聊）
./TangBotMonitor.exe -config config.json -test

# 常驻
./TangBotMonitor.exe -config config.json
```

Linux 可用 `tangbot-monitor.service` 示例：把二进制、`config.json`、`config.json` 指向的
环境文件放到 `/opt/tangbot-monitor`（环境文件也可放 `/opt/tangbot`），然后：

```bash
sudo install -m 0600 config.json /opt/tangbot-monitor/config.json
sudo install -m 0644 tangbot-monitor.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now tangbot-monitor
```

如环境文件权限受限，请让服务运行用户有读取权限，或改用 systemd 的 `EnvironmentFile=`。

## 说明

- 首次运行只建立基线并记录上次区块，不告警；之后按区块/余额变化检测。
- FT 只查已监控地址转出的转账日志；转到 `watched` 内其他地址或 `known` 中的地址不告警。
- DAI 查所有 `watched` 与 `gasPeers` 的 ERC-20 余额，并用 `watched` 的 nonce 增量估算 gas；
  如果一笔交易 gas 明显超过 `gasPerTx`，可调大该值；gas 代币余额异常减少仍会报。
- 本监控与 TangBot 主程序、服务器面板是独立进程；当前需要手动部署，不包含在面板的一键部署里。
- 不包含任何私钥；`watched` 地址可从 TangBot 界面或 `/api/state` 中导出。
