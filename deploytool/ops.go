package main

import (
	"embed"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
)

//go:embed assets
var assets embed.FS

type stepResult struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Out  string `json:"out,omitempty"`
}

type installReq struct {
	Host            string `json:"host"`
	User            string `json:"user"`
	Password        string `json:"password"`
	KeyPath         string `json:"keyPath"`
	Unlock          string `json:"unlock"`
	VaultB64        string `json:"vaultB64"`
	SettingsB64     string `json:"settingsB64"`
	At              string `json:"at"`
	DisablePassword bool   `json:"disablePassword"`
	TgToken         string `json:"tgToken"`
	TgChat          string `json:"tgChat"`
}

func trimUser(u string) string {
	if strings.TrimSpace(u) == "" {
		return "root"
	}
	return strings.TrimSpace(u)
}

func asset(name string) []byte {
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		return nil
	}
	return b
}

// probeServer 只做查看，不改任何文件。
func probeServer(t sshTarget) ([]stepResult, error) {
	c, err := t.dial()
	if err != nil {
		return nil, fmt.Errorf("SSH 连接失败：%w", err)
	}
	defer c.Close()

	var steps []stepResult
	add := func(name, cmd string) {
		out, err := runOutput(c, cmd)
		r := stepResult{Name: name, OK: err == nil, Out: strings.TrimSpace(out)}
		if err != nil {
			r.Out = strings.TrimSpace(out) + " " + err.Error()
		}
		steps = append(steps, r)
	}
	add("系统", "grep PRETTY_NAME /etc/os-release | cut -d= -f2 | tr -d '\"'")
	add("CPU/内存", "nproc; free -m | awk 'NR==2{print $2\" MB\"}'")
	add("磁盘", "df -h / | tail -1")
	add("systemd", "systemctl --version | head -1")
	add("已有 TangBot", "systemctl is-active tangbot 2>/dev/null || echo 未安装")
	add("端口", "ss -lnt | awk 'NR>1{print $4}' | grep -E ':(22|8977)$' | sort -u")
	return steps, nil
}

// installServer 上传并安装 systemd 服务。
func installServer(req installReq, log func(string)) ([]stepResult, error) {
	var steps []stepResult
	add := func(name string, ok bool, out string) {
		steps = append(steps, stepResult{Name: name, OK: ok, Out: out})
		log(fmt.Sprintf("[%s] %s %s", map[bool]string{true: "OK", false: "FAIL"}[ok], name, out))
	}

	// vault 可选：先装服务、稍后在界面导入账号
	vault, _ := base64.StdEncoding.DecodeString(req.VaultB64)
	var settings []byte
	if req.SettingsB64 != "" {
		settings, _ = base64.StdEncoding.DecodeString(req.SettingsB64)
	}
	bin := asset("tangbot-linux-amd64")
	if len(bin) == 0 {
		return steps, fmt.Errorf("部署工具缺少 Linux 主程序（打包时未嵌入）")
	}

	t := sshTarget{Host: req.Host, User: trimUser(req.User), Password: req.Password, KeyPath: req.KeyPath}
	c, err := t.dial()
	if err != nil {
		return steps, fmt.Errorf("SSH 连接失败：%w", err)
	}
	defer c.Close()
	add("SSH 连接", true, t.address())

	// 1) 安装公钥
	priv, err := deployKeyPath()
	if err != nil {
		return steps, err
	}
	pub, err := authorizedKey(priv)
	if err != nil {
		return steps, err
	}
	cmd := `mkdir -p ~/.ssh && chmod 700 ~/.ssh && touch ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys && ` +
		`grep -qxF ` + shellQuote(pub) + ` ~/.ssh/authorized_keys || echo ` + shellQuote(pub) + ` >> ~/.ssh/authorized_keys`
	out, err := runOutput(c, cmd)
	add("安装 SSH 公钥", err == nil, strings.TrimSpace(out))

	// 2) 验证公钥能登录
	keyClient, err := sshTarget{Host: req.Host, User: trimUser(req.User), KeyPath: priv}.dial()
	if err != nil {
		return steps, fmt.Errorf("公钥登录验证失败，已中止（密码登录仍可用）：%w", err)
	}
	defer keyClient.Close()
	add("公钥登录验证", true, "ok")

	// 3) 上传文件
	installSh := asset("install.sh")
	unit := asset("tangbot.service.tmpl")
	if len(installSh) == 0 || len(unit) == 0 {
		return steps, fmt.Errorf("部署工具缺少安装脚本模板")
	}
	files := []struct {
		remote string
		data   []byte
		mode   string
	}{
		{"/tmp/tangbot.bin", bin, "0755"},
		{"/tmp/tangbot.keys.json", vault, "0600"}, // 可能为空，install.sh 会跳过
		{"/tmp/tangbot-install.sh", installSh, "0755"},
		{"/tmp/tangbot.service.tmpl", unit, "0644"},
		{"/tmp/tangbot.secret.new", []byte(req.Unlock), "0600"}, // 可能为空，install.sh 会跳过
	}
	if len(settings) > 0 {
		files = append(files, struct {
			remote string
			data   []byte
			mode   string
		}{"/tmp/tangbot.settings.json", settings, "0600"})
	}
	for _, f := range files {
		if err := upload(c, f.remote, f.data, f.mode); err != nil {
			add("上传 "+f.remote, false, err.Error())
			return steps, err
		}
	}
	add("上传程序与密文", true, fmt.Sprintf("%d 个文件", len(files)))

	// 4) 执行安装
	settingArg := "-"
	if len(settings) > 0 {
		settingArg = "/tmp/tangbot.settings.json"
	}
	at := strings.TrimSpace(req.At)
	if at == "" {
		at = "01:00"
	}
	envArg := "-"
	if strings.TrimSpace(req.TgToken) != "" && strings.TrimSpace(req.TgChat) != "" {
		env := "TANGBOT_TG_TOKEN=" + strings.TrimSpace(req.TgToken) + "\n" +
			"TANGBOT_TG_CHAT=" + strings.TrimSpace(req.TgChat) + "\n"
		if err := upload(c, "/tmp/tangbot.env", []byte(env), "0600"); err != nil {
			add("上传通知配置", false, err.Error())
			return steps, err
		}
		envArg = "/tmp/tangbot.env"
		add("上传通知配置", true, "Telegram")
	}
	vaultArg := "/tmp/tangbot.keys.json"
	if len(vault) == 0 {
		vaultArg = "-"
	}
	runCmd := fmt.Sprintf("bash /tmp/tangbot-install.sh /tmp/tangbot.bin %s %s %s main %s", vaultArg, settingArg, at, envArg)
	out, err = runOutput(keyClient, runCmd)
	add("安装 systemd 服务", err == nil, strings.TrimSpace(out))
	if err != nil {
		return steps, fmt.Errorf("安装脚本失败：%v", err)
	}

	// 5) 关密码登录（确认公钥可用之后）
	if req.DisablePassword {
		conf := "PasswordAuthentication no\nKbdInteractiveAuthentication no\nPubkeyAuthentication yes\n"
		cmd = "mkdir -p /etc/ssh/sshd_config.d && cat > /etc/ssh/sshd_config.d/99-tangbot-hardening.conf <<'EOF'\n" + conf + "EOF\n" +
			"sshd -t && (systemctl reload ssh 2>/dev/null || systemctl reload sshd 2>/dev/null || true)"
		out, err = runOutput(keyClient, cmd)
		add("关闭密码登录", err == nil, strings.TrimSpace(out))
	}

	// 6) 验证
	time.Sleep(2 * time.Second)
	out, err = runOutput(keyClient, "systemctl is-active tangbot; systemctl show -p SubState --value tangbot")
	add("服务状态", err == nil && strings.Contains(out, "active"), strings.TrimSpace(out))
	out, _ = runOutput(keyClient, "ls -l /opt/tangbot/data/main/.token 2>/dev/null | awk '{print $1, $5}'")
	add("token 文件", strings.Contains(out, "-rw"), strings.TrimSpace(out))
	return steps, nil
}

func statusServer(t sshTarget) (map[string]any, error) {
	c, err := t.dial()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	active, _ := runOutput(c, "systemctl is-active tangbot")
	sub, _ := runOutput(c, "systemctl show -p SubState --value tangbot")
	since, _ := runOutput(c, "systemctl show -p ActiveEnterTimestamp --value tangbot")
	token, _ := runOutput(c, "cat /opt/tangbot/data/main/.token 2>/dev/null")
	daily, health := "", ""
	if strings.TrimSpace(token) != "" {
		hdr := shellQuote("X-Token: " + strings.TrimSpace(token))
		daily, _ = runOutput(c, fmt.Sprintf("curl -sS -m 10 -H %s http://127.0.0.1:8977/api/daily/status", hdr))
		health, _ = runOutput(c, fmt.Sprintf("curl -sS -m 12 -H %s http://127.0.0.1:8977/api/health", hdr))
	}
	logs, _ := runOutput(c, "journalctl -u tangbot -n 25 --no-pager")
	check, _ := runOutput(c, "/opt/tangbot/tangbot -server-check -keys /opt/tangbot/data/main/keys.json -password-file /opt/tangbot/data/main/.secret -daily-at 01:00 2>&1")
	ready := strings.Contains(check, "结论：就绪")
	state := "未就绪"
	if ready {
		state = "就绪"
	}
	summary := fmt.Sprintf("服务 %s (%s)，启动于 %s\n自动运行 %s\n健康 %s\n今日 %s",
		strings.TrimSpace(active), strings.TrimSpace(sub), strings.TrimSpace(since), state,
		strings.TrimSpace(health), strings.TrimSpace(daily))
	return map[string]any{
		"active": strings.TrimSpace(active),
		"sub":    strings.TrimSpace(sub),
		"since":  strings.TrimSpace(since),
		"daily":  strings.TrimSpace(daily),
		"health": strings.TrimSpace(health),
		"check":  check,
		"ready":  ready,
		"out":    summary,
		"logs":   logs,
	}, nil
}

func actionServer(t sshTarget, action, password string) (string, error) {
	c, err := t.dial()
	if err != nil {
		return "", err
	}
	defer c.Close()
	switch action {
	case "start", "stop", "restart":
		return runOutput(c, "systemctl "+action+" tangbot && sleep 1 && systemctl is-active tangbot")
	case "update":
		bin := asset("tangbot-linux-amd64")
		if len(bin) == 0 {
			return "", fmt.Errorf("部署工具里没有内置主程序")
		}
		if err := upload(c, "/tmp/tangbot.new", bin, "0755"); err != nil {
			return "", err
		}
		return runOutput(c, "install -m 0755 /tmp/tangbot.new /opt/tangbot/tangbot && rm -f /tmp/tangbot.new && systemctl restart tangbot && sleep 2 && systemctl is-active tangbot")
	case "url":
		return runOutput(c, "journalctl -u tangbot --no-pager | grep -o 'http://127.0.0.1:8977/?t=[0-9a-f]*' | tail -1")
	case "logs":
		return runOutput(c, "journalctl -u tangbot -n 80 --no-pager")
	case "harvest":
		token, err := runOutput(c, "cat /opt/tangbot/data/main/.token 2>/dev/null")
		if err != nil || strings.TrimSpace(token) == "" {
			return "", fmt.Errorf("读不到 token（服务没起来？）")
		}
		body := fmt.Sprintf(`{"password":%q}`, password)
		cmd := fmt.Sprintf(`curl -sS -m 1800 -H %s -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8977/api/harvest/all`,
			shellQuote("X-Token: "+strings.TrimSpace(token)))
		return runInput(c, cmd, []byte(body))
	case "daily":
		token, err := runOutput(c, "cat /opt/tangbot/data/main/.token 2>/dev/null")
		if err != nil || strings.TrimSpace(token) == "" {
			return "", fmt.Errorf("读不到 token")
		}
		body := fmt.Sprintf(`{"password":%q}`, password)
		cmd := fmt.Sprintf(`curl -sS -m 60 -H %s -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8977/api/daily/run`,
			shellQuote("X-Token: "+strings.TrimSpace(token)))
		return runInput(c, cmd, []byte(body))
	}
	return "", fmt.Errorf("未知操作 %q", action)
}
