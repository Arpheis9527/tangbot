package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type sshTarget struct {
	Host     string
	User     string
	Password string
	KeyPath  string
	Timeout  time.Duration
}

func (t sshTarget) address() string {
	host := strings.TrimSpace(t.Host)
	if !strings.Contains(host, ":") {
		host += ":22"
	}
	return host
}

func (t sshTarget) dial() (*ssh.Client, error) {
	timeout := t.Timeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	var auths []ssh.AuthMethod
	if t.KeyPath != "" {
		if raw, err := os.ReadFile(t.KeyPath); err == nil {
			if signer, err := ssh.ParsePrivateKey(raw); err == nil {
				auths = append(auths, ssh.PublicKeys(signer))
			}
		}
	}
	if t.Password != "" {
		auths = append(auths, ssh.Password(t.Password))
	}
	if len(auths) == 0 {
		return nil, fmt.Errorf("没有可用的认证方式（密码或私钥）")
	}
	cfg := &ssh.ClientConfig{
		User:            t.User,
		Auth:            auths,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         timeout,
	}
	return ssh.Dial("tcp", t.address(), cfg)
}

func runOutput(c *ssh.Client, cmd string) (string, error) {
	sess, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	out, err := sess.CombinedOutput(cmd)
	return string(out), err
}

func runInput(c *ssh.Client, cmd string, input []byte) (string, error) {
	sess, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	sess.Stdin = strings.NewReader(string(input))
	out, err := sess.CombinedOutput(cmd)
	return string(out), err
}

// upload 通过 cat 写入远端文件（避免依赖 sftp/scp）。
func upload(c *ssh.Client, remote string, data []byte, mode string) error {
	sess, err := c.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	sess.Stdin = strings.NewReader(string(data))
	if out, err := sess.CombinedOutput("cat > " + shellQuote(remote)); err != nil {
		return fmt.Errorf("上传 %s 失败：%v %s", remote, err, strings.TrimSpace(string(out)))
	}
	if _, err := runOutput(c, "chmod "+mode+" "+shellQuote(remote)); err != nil {
		return fmt.Errorf("chmod %s 失败：%v", remote, err)
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// deployKeyPath 返回本地部署私钥；不存在则生成 ed25519。
func deployKeyPath() (string, error) {
	dir := filepath.Join(configDir(), "TangBotDeploy")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "id_ed25519")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "tangbot-deploy")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		return "", err
	}
	return path, nil
}

func authorizedKey(privPath string) (string, error) {
	raw, err := os.ReadFile(privPath)
	if err != nil {
		return "", err
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}

func configDir() string {
	if d := os.Getenv("TANGBOT_DEPLOY_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("APPDATA"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return home
}

func localIPs() []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, i := range ifaces {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				out = append(out, ipnet.IP.String())
			}
		}
	}
	return out
}
