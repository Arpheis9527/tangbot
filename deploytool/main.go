package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed ui.html
var uiHTML []byte

var appToken string

func main() {
	log.SetFlags(log.Ltime)
	addr := flag.String("addr", "127.0.0.1:8911", "本地界面监听地址")
	browser := flag.Bool("browser", false, "用系统浏览器打开")
	noOpen := flag.Bool("no-open", false, "不打开窗口（测试用）")
	flag.Parse()

	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		log.Fatal(err)
	}
	appToken = hex.EncodeToString(buf)

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
	}
	url := "http://" + ln.Addr().String() + "/?t=" + appToken

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		page := strings.ReplaceAll(string(uiHTML), "__TOKEN__", appToken)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(page))
	})
	mux.HandleFunc("/api/probe", guard(handleProbe))
	mux.HandleFunc("/api/install", guard(handleInstall))
	mux.HandleFunc("/api/status", guard(handleStatus))
	mux.HandleFunc("/api/action", guard(handleAction))
	mux.HandleFunc("/api/keyinfo", guard(handleKeyInfo))

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Println(err)
		}
	}()
	log.Printf("  部署工具已启动：%s", url)

	if !*noOpen && !*browser && desktopSupported() {
		if err := runWindow(url, "TangBot 一键部署", filepath.Join(configDir(), "TangBotDeploy", "webview2")); err == nil {
			return
		} else {
			log.Printf("  窗口启动失败（%v），改用浏览器", err)
		}
	}
	if !*noOpen {
		openBrowser(url)
	}
	select {}
}

func guard(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != appToken {
			if r.URL.Query().Get("t") != appToken {
				http.Error(w, "forbidden", 403)
				return
			}
		}
		fn(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func readBody[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&v); err != nil {
		writeJSON(w, map[string]string{"error": "请求格式不对"})
		return v, false
	}
	return v, true
}

type probeReq struct {
	Host     string `json:"host"`
	User     string `json:"user"`
	Password string `json:"password"`
	KeyPath  string `json:"keyPath"`
}

func handleProbe(w http.ResponseWriter, r *http.Request) {
	req, ok := readBody[probeReq](w, r)
	if !ok {
		return
	}
	steps, err := probeServer(sshTarget{Host: req.Host, User: trimUser(req.User), Password: req.Password, KeyPath: req.KeyPath})
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"steps": steps})
}

func handleInstall(w http.ResponseWriter, r *http.Request) {
	req, ok := readBody[installReq](w, r)
	if !ok {
		return
	}
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	enc := json.NewEncoder(w)
	var mu sync.Mutex
	send := func(v any) {
		mu.Lock()
		defer mu.Unlock()
		_ = enc.Encode(v)
		if flusher != nil {
			flusher.Flush()
		}
	}
	send(map[string]any{"log": "开始部署…"})
	steps, err := installServer(req, func(s string) {
		send(map[string]any{"log": s})
		log.Println(s)
	})
	resp := map[string]any{"done": true, "steps": steps}
	if err != nil {
		resp["error"] = err.Error()
	}
	send(resp)
}

type connReq struct {
	Host    string `json:"host"`
	User    string `json:"user"`
	KeyPath string `json:"keyPath"`
}

func handleStatus(w http.ResponseWriter, r *http.Request) {
	req, ok := readBody[connReq](w, r)
	if !ok {
		return
	}
	key := req.KeyPath
	if key == "" {
		key, _ = deployKeyPath()
	}
	st, err := statusServer(sshTarget{Host: req.Host, User: trimUser(req.User), KeyPath: key})
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, st)
}

type actionReq struct {
	Host     string `json:"host"`
	User     string `json:"user"`
	KeyPath  string `json:"keyPath"`
	Action   string `json:"action"`
	Password string `json:"password"`
}

func handleAction(w http.ResponseWriter, r *http.Request) {
	req, ok := readBody[actionReq](w, r)
	if !ok {
		return
	}
	key := req.KeyPath
	if key == "" {
		key, _ = deployKeyPath()
	}
	out, err := actionServer(sshTarget{Host: req.Host, User: trimUser(req.User), KeyPath: key}, req.Action, req.Password)
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error(), "out": out})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "out": out})
}

func handleKeyInfo(w http.ResponseWriter, r *http.Request) {
	path, err := deployKeyPath()
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	pub, _ := authorizedKey(path)
	writeJSON(w, map[string]any{"path": path, "public": pub, "ips": localIPs()})
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}
