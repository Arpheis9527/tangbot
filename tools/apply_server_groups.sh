#!/bin/sh
# 把 tangbot.service 切到"组1 当主实例"，口令文件用独立目录（不在 keys.json 旁边）。
set -e

UNIT=/etc/systemd/system/tangbot.service
[ -f "$UNIT.orig" ] || cp "$UNIT" "$UNIT.orig"

cat > "$UNIT" <<'EOF'
[Unit]
Description=TangBot Anubis bot (server mode)
Documentation=https://funverse.gg
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=simple
User=tangbot
Group=tangbot
WorkingDirectory=/opt/tangbot
Environment=TZ=Asia/Shanghai
Environment=GODEBUG=madvdontneed=1
ExecStart=/opt/tangbot/tangbot -server -keys /opt/tangbot/data/组1/keys.json -password-file /etc/tangbot-secret/组1/password -token-file /opt/tangbot/data/组1/.token -daily-at 01:00 -addr 127.0.0.1:8910 -no-update-check
Restart=always
RestartSec=3
TimeoutStopSec=25
KillSignal=SIGTERM
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl restart tangbot
sleep 9
echo '--- 解锁结果 ---'
journalctl -u tangbot -n 60 --no-pager | grep -E '解锁|口令|服务器模式' | tail -5 || true
echo '--- 服务状态 ---'
systemctl is-active tangbot
