package main

// TangBot 安全监控：只读链上数据，发现监控地址的 FT 代币或 DAI gas 异常转出时，
// 通过 DeBox 私聊 / Telegram 推送提醒。
//
// 只使用 eth_blockNumber / eth_call / eth_getTransactionCount / eth_getLogs 等只读 RPC，
// 不需要任何私钥，不会发送链上交易。
//
// 运行：tangbot-monitor -config config.json [-once] [-test] [-say "消息"]
//
// DeBox 强制仅私聊：只读取 TANGBOT_DEBOX_APP_KEY / TANGBOT_DEBOX_CHAT_ID，
// 如果 TANGBOT_DEBOX_CHAT_TYPE 被设成非 private 会直接跳过，绝不发群。

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type Watched struct {
	Address string `json:"address"`
	Group   string `json:"group"`
	Label   string `json:"label"`
	Kind    string `json:"kind"` // master / member / mentor
}

type Config struct {
	RPC          []string  `json:"rpc"`
	PollSeconds  int       `json:"pollSeconds"`
	Token        string    `json:"token"`       // FT 代币；未公布就留空，FT 监控关闭
	TokenSymbol  string    `json:"tokenSymbol"` // 消息里显示的名称，默认 FT
	GasToken     string    `json:"gasToken"`    // DAI gas；默认链级 DAI
	MinToken     float64   `json:"minToken"`    // 低于这个数量的 FT 转出不报
	MinGas       float64   `json:"minGas"`      // DAI 下降达到这个数量才检查
	GasPerTx     float64   `json:"gasPerTx"`    // 1 笔交易允许的 gas 估算（DAI）
	StateFile    string    `json:"stateFile"`
	EnvFile      string    `json:"envFile"`
	NotifyStart  bool      `json:"notifyStart"`
	ExplorerBase string    `json:"explorerBase"`
	Watched      []Watched `json:"watched"`
	Known        []Watched `json:"known"`
	GasPeers     []Watched `json:"gasPeers"`
}

type State struct {
	LastBlock   uint64            `json:"lastBlock"`
	Gas         map[string]string `json:"gas"`
	Nonce       map[string]uint64 `json:"nonce"`
	SeenLogs    []string          `json:"seenLogs"`
	Initialized bool              `json:"initialized"`
}

const (
	transferTopic      = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"
	balanceOfSel       = "0x70a08231"
	defaultGasToken    = "0x83fd06F0846d9D90B3016bF670Efe2E0B11cDe14"
	defaultMinToken    = 0.01
	defaultMinGas      = 0.1
	defaultGasPerTx    = 0.05
	defaultPollSeconds = 60
	defaultMaxLogRange = 3000
	maxLogTopicChunk   = 100
)

// 默认 RPC 与 TangBot 主程序相同：Anubis 主网。
var defaultRPCs = []string{
	"https://rpc3.anubispace.org",
	"https://rpc2.anubispace.org",
	"https://rpc4.anubispace.org",
	"https://rpc.anubispace.org",
	"https://rpc1.anubispace.org",
}

var (
	cfg        Config
	state      State
	rpcIdx     int
	httpClient = &http.Client{Timeout: 30 * time.Second}
)

func main() {
	cfgPath := flag.String("config", "config.json", "配置文件")
	once := flag.Bool("once", false, "只跑一轮（诊断用）")
	test := flag.Bool("test", false, "发一条测试消息（DeBox 仅私聊）")
	say := flag.String("say", "", "发送一条自定义消息")
	flag.Parse()

	if err := loadConfig(*cfgPath); err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	loadEnv(cfg.EnvFile)
	loadState()

	if *say != "" {
		if sendAll(*say) {
			fmt.Println("消息已发送")
		} else {
			fmt.Println("没有可用的推送配置，未发送")
		}
		return
	}
	if *test {
		if sendAll(testMessage()) {
			fmt.Println("测试消息已发送")
		} else {
			fmt.Println("没有可用的推送配置，未发送")
		}
		return
	}

	log.Printf("TangBot监控启动：%d 个监控地址，轮询 %ds，状态文件 %s", len(cfg.Watched), cfg.PollSeconds, cfg.StateFile)
	if cfg.Token == "" {
		log.Printf("FT token 未配置：只监控 DAI gas 异常减少（FT 地址公布后在 config.json 的 token 填入）")
	} else {
		log.Printf("FT token=%s（%s），gas=DAI %s", cfg.Token, cfg.TokenSymbol, cfg.GasToken)
	}
	if len(cfg.Watched) == 0 {
		log.Printf("警告：watched 为空，监控只在空转")
	}
	if !hasNotificationSink() {
		log.Printf("未配置可用的 DeBox 私聊 / Telegram 推送（异常仍写入本进程日志）")
	}

	first := !state.Initialized
	block, lines := poll(first)
	reportAlerts(block, lines)
	if *once {
		return
	}
	if first && cfg.NotifyStart && state.Initialized {
		sendAll(startMessage())
	}
	for {
		time.Sleep(time.Duration(cfg.PollSeconds) * time.Second)
		block, lines = poll(false)
		reportAlerts(block, lines)
	}
}

func loadConfig(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return err
	}
	if len(cfg.RPC) == 0 {
		cfg.RPC = append([]string(nil), defaultRPCs...)
	}
	if cfg.PollSeconds <= 0 {
		cfg.PollSeconds = defaultPollSeconds
	}
	if cfg.Token != "" {
		norm, ok := normalizeAddress(cfg.Token)
		if !ok {
			return fmt.Errorf("token 地址不合法: %q", cfg.Token)
		}
		cfg.Token = norm
	}
	if cfg.GasToken == "" {
		cfg.GasToken = defaultGasToken
	}
	gas, ok := normalizeAddress(cfg.GasToken)
	if !ok {
		return fmt.Errorf("gasToken 地址不合法: %q", cfg.GasToken)
	}
	cfg.GasToken = gas
	if cfg.TokenSymbol == "" {
		cfg.TokenSymbol = "FT"
	}
	if cfg.MinToken == 0 {
		cfg.MinToken = defaultMinToken
	}
	if cfg.MinGas == 0 {
		cfg.MinGas = defaultMinGas
	}
	if cfg.GasPerTx == 0 {
		cfg.GasPerTx = defaultGasPerTx
	}
	if cfg.MinToken < 0 || cfg.MinGas < 0 || cfg.GasPerTx < 0 {
		return fmt.Errorf("minToken / minGas / gasPerTx 不能为负数")
	}
	if cfg.StateFile == "" {
		cfg.StateFile = "monitor-state.json"
	}
	if cfg.ExplorerBase == "" {
		cfg.ExplorerBase = "https://browser.anubispace.org"
	}
	cfg.ExplorerBase = strings.TrimRight(cfg.ExplorerBase, "/")
	if cfg.ExplorerBase == "" {
		cfg.ExplorerBase = "https://browser.anubispace.org"
	}

	if cfg.Watched, err = normalizeWatched("watched", cfg.Watched); err != nil {
		return err
	}
	if cfg.Known, err = normalizeWatched("known", cfg.Known); err != nil {
		return err
	}
	if cfg.GasPeers, err = normalizeWatched("gasPeers", cfg.GasPeers); err != nil {
		return err
	}
	for _, w := range cfg.Watched {
		if w.Kind == "" {
			log.Printf("提示：watched 地址 %s 没有写 kind（master/member/mentor）", w.Address)
		}
	}
	return nil
}

func normalizeWatched(name string, in []Watched) ([]Watched, error) {
	out := make([]Watched, 0, len(in))
	seen := map[string]bool{}
	for i, w := range in {
		a, ok := normalizeAddress(w.Address)
		if !ok {
			return nil, fmt.Errorf("%s[%d] 地址不合法: %q", name, i, w.Address)
		}
		if seen[a] {
			log.Printf("提示：%s 中地址 %s 重复，已忽略后一条", name, a)
			continue
		}
		seen[a] = true
		w.Address = a
		out = append(out, w)
	}
	return out, nil
}

func normalizeAddress(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) != 42 || !strings.HasPrefix(s, "0x") {
		return "", false
	}
	for i := 2; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", false
		}
	}
	return s, true
}

func loadEnv(path string) {
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("读取环境文件失败（忽略）：%v", err)
		}
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "="); i > 0 {
			os.Setenv(strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:]))
		}
	}
}

func loadState() {
	if state.Gas == nil {
		state.Gas = map[string]string{}
	}
	if state.Nonce == nil {
		state.Nonce = map[string]uint64{}
	}
	b, err := os.ReadFile(cfg.StateFile)
	if err == nil {
		if uerr := json.Unmarshal(b, &state); uerr != nil {
			log.Printf("读取状态文件失败（将从基线重新开始）：%v", uerr)
		}
	}
	if state.Gas == nil {
		state.Gas = map[string]string{}
	}
	if state.Nonce == nil {
		state.Nonce = map[string]uint64{}
	}
}

func saveState() {
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		log.Printf("保存状态失败：%v", err)
		return
	}
	if err := os.WriteFile(cfg.StateFile, b, 0o600); err != nil {
		log.Printf("保存状态失败：%v", err)
	}
}

// ---------- JSON-RPC ----------

type rpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

func rpcBatch(reqs []rpcReq) ([]json.RawMessage, error) {
	var lastErr error
	// 每次请求内部把 id 重新编号为 0..n-1，避免分批发请求时 id 与返回数组错位。
	local := make([]rpcReq, len(reqs))
	for i, r := range reqs {
		local[i] = rpcReq{JSONRPC: "2.0", ID: i, Method: r.Method, Params: r.Params}
	}
	body, _ := json.Marshal(local)
	for attempt := 0; attempt < len(cfg.RPC)*2; attempt++ {
		if len(cfg.RPC) == 0 {
			return nil, fmt.Errorf("没有配置 RPC")
		}
		rpc := cfg.RPC[rpcIdx%len(cfg.RPC)]
		rpcIdx++
		resp, err := httpClient.Post(rpc, "application/json", bytes.NewReader(body))
		if err != nil {
			lastErr = err
			continue
		}
		rb, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(rb), 160))
			if resp.StatusCode == 429 || resp.StatusCode == 503 {
				time.Sleep(2 * time.Second)
			}
			continue
		}
		var raw []map[string]json.RawMessage
		if err := json.Unmarshal(rb, &raw); err != nil {
			lastErr = err
			continue
		}
		res := make([]json.RawMessage, len(reqs))
		got := 0
		bad := false
		for _, m := range raw {
			var id int
			if err := json.Unmarshal(m["id"], &id); err != nil {
				continue
			}
			if id >= 0 && id < len(res) {
				res[id] = m["result"]
				got++
			}
			if e := m["error"]; e != nil && string(e) != "null" {
				bad = true
				lastErr = fmt.Errorf("rpc error: %s", truncate(string(e), 160))
			}
		}
		if bad || got != len(reqs) {
			continue
		}
		return res, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("unknown rpc error")
	}
	return nil, lastErr
}

func rpcCallOne(method string, params ...any) (json.RawMessage, error) {
	res, err := rpcBatch([]rpcReq{{JSONRPC: "2.0", ID: 0, Method: method, Params: params}})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("empty result")
	}
	return res[0], nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func hexUint(s string) uint64 {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "0x"), "0X")
	if s == "" {
		return 0
	}
	v, err := strconv.ParseUint(s, 16, 64)
	if err != nil {
		return 0
	}
	return v
}

func rawHexUint(raw json.RawMessage) uint64 {
	return hexUint(strings.Trim(string(raw), "\""))
}

func hexBig(s string) *big.Int {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "0x"), "0X")
	v, ok := new(big.Int).SetString(s, 16)
	if !ok {
		return new(big.Int)
	}
	return v
}

func rawHexBig(raw json.RawMessage) *big.Int {
	return hexBig(strings.Trim(string(raw), "\""))
}

// ---------- 链上读取 ----------

func word(addr string) string {
	a := strings.ToLower(strings.TrimPrefix(addr, "0x"))
	return strings.Repeat("0", 64-len(a)) + a
}

func toFloat(wei *big.Int) float64 {
	f := new(big.Float).SetInt(wei)
	f.Quo(f, new(big.Float).SetInt(big.NewInt(1_000_000_000_000_000_000)))
	v, _ := f.Float64()
	return v
}

func fmtAmount(f float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.6f", f), "0"), ".")
}

func parseF(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}

func formatGasBalance(v float64) string {
	return strconv.FormatFloat(v, 'f', 8, 64)
}

type snapshot struct {
	gas   map[string]float64
	nonce map[string]uint64
	block uint64
}

func fetchSnapshot() (*snapshot, error) {
	latest, err := rpcCallOne("eth_blockNumber")
	if err != nil {
		return nil, err
	}
	block := rawHexUint(latest)
	s := &snapshot{gas: map[string]float64{}, nonce: map[string]uint64{}, block: block}
	type meta struct {
		addr string
		kind int // 1 = DAI balance, 2 = nonce
	}
	var reqs []rpcReq
	var metas []meta
	if cfg.GasToken != "" {
		seenGas := map[string]bool{}
		for _, w := range cfg.Watched {
			if seenGas[w.Address] {
				continue
			}
			seenGas[w.Address] = true
			reqs = append(reqs, rpcReq{JSONRPC: "2.0", Method: "eth_call", Params: []any{
				map[string]any{"to": cfg.GasToken, "data": balanceOfSel + word(w.Address)}, "latest",
			}})
			metas = append(metas, meta{w.Address, 1})
		}
		for _, w := range cfg.GasPeers {
			if seenGas[w.Address] {
				continue
			}
			seenGas[w.Address] = true
			reqs = append(reqs, rpcReq{JSONRPC: "2.0", Method: "eth_call", Params: []any{
				map[string]any{"to": cfg.GasToken, "data": balanceOfSel + word(w.Address)}, "latest",
			}})
			metas = append(metas, meta{w.Address, 1})
		}
		for _, w := range cfg.Watched {
			reqs = append(reqs, rpcReq{JSONRPC: "2.0", Method: "eth_getTransactionCount", Params: []any{w.Address, "latest"}})
			metas = append(metas, meta{w.Address, 2})
		}
	}
	var results []json.RawMessage
	for i := 0; i < len(reqs); i += 10 {
		end := i + 10
		if end > len(reqs) {
			end = len(reqs)
		}
		part, err := rpcBatch(reqs[i:end])
		if err != nil {
			return nil, err
		}
		results = append(results, part...)
		if end < len(reqs) {
			time.Sleep(80 * time.Millisecond)
		}
	}
	if len(results) != len(metas) {
		return nil, fmt.Errorf("RPC 结果数量不符")
	}
	for i, m := range metas {
		switch m.kind {
		case 1:
			s.gas[m.addr] = toFloat(rawHexBig(results[i]))
		case 2:
			s.nonce[m.addr] = rawHexUint(results[i])
		}
	}
	return s, nil
}

type transferLog struct {
	From   string
	To     string
	Amount float64
	TxHash string
	LogIdx uint64
}

func fetchTokenTransfers(fromBlock, toBlock uint64) ([]transferLog, error) {
	if cfg.Token == "" || len(cfg.Watched) == 0 {
		return nil, nil
	}
	if toBlock < fromBlock {
		return nil, nil
	}
	if toBlock-fromBlock > defaultMaxLogRange {
		fromBlock = toBlock - defaultMaxLogRange
	}
	topics := make([]string, 0, len(cfg.Watched))
	seen := map[string]bool{}
	for _, w := range cfg.Watched {
		if seen[w.Address] {
			continue
		}
		seen[w.Address] = true
		topics = append(topics, "0x"+word(w.Address))
	}
	var reqs []rpcReq
	for i := 0; i < len(topics); i += maxLogTopicChunk {
		end := i + maxLogTopicChunk
		if end > len(topics) {
			end = len(topics)
		}
		reqs = append(reqs, rpcReq{JSONRPC: "2.0", Method: "eth_getLogs", Params: []any{map[string]any{
			"fromBlock": fmt.Sprintf("0x%x", fromBlock),
			"toBlock":   fmt.Sprintf("0x%x", toBlock),
			"address":   cfg.Token,
			"topics":    []any{transferTopic, topics[i:end]},
		}}})
	}
	var out []transferLog
	for i := 0; i < len(reqs); i += 4 {
		end := i + 4
		if end > len(reqs) {
			end = len(reqs)
		}
		part, err := rpcBatch(reqs[i:end])
		if err != nil {
			return nil, err
		}
		for _, raw := range part {
			var logs []struct {
				Topics          []string `json:"topics"`
				Data            string   `json:"data"`
				TransactionHash string   `json:"transactionHash"`
				LogIndex        string   `json:"logIndex"`
			}
			if err := json.Unmarshal(raw, &logs); err != nil {
				continue
			}
			for _, l := range logs {
				if len(l.Topics) < 3 {
					continue
				}
				t1 := strings.TrimPrefix(strings.ToLower(l.Topics[1]), "0x")
				t2 := strings.TrimPrefix(strings.ToLower(l.Topics[2]), "0x")
				if len(t1) < 40 || len(t2) < 40 {
					continue
				}
				out = append(out, transferLog{
					From:   "0x" + t1[len(t1)-40:],
					To:     "0x" + t2[len(t2)-40:],
					Amount: toFloat(hexBig(l.Data)),
					TxHash: l.TransactionHash,
					LogIdx: hexUint(l.LogIndex),
				})
			}
		}
	}
	return out, nil
}

// ---------- 轮询 ----------

func poll(first bool) (uint64, []string) {
	snap, err := fetchSnapshot()
	if err != nil {
		log.Printf("读取链上数据失败：%v", err)
		return 0, nil
	}
	if state.Gas == nil {
		state.Gas = map[string]string{}
	}
	if state.Nonce == nil {
		state.Nonce = map[string]uint64{}
	}
	if first || !state.Initialized {
		state.Initialized = true
		state.LastBlock = snap.block
		for a, v := range snap.gas {
			state.Gas[a] = formatGasBalance(v)
		}
		for a, v := range snap.nonce {
			state.Nonce[a] = v
		}
		saveState()
		log.Printf("基线已建立：区块 %d，%d 个监控地址", snap.block, len(cfg.Watched))
		return snap.block, nil
	}

	watched := make(map[string]Watched, len(cfg.Watched))
	for _, w := range cfg.Watched {
		watched[w.Address] = w
	}
	known := map[string]string{
		"0x0000000000000000000000000000000000000000": "零地址",
		"0x000000000000000000000000000000000000dead": "销毁地址",
	}
	for _, w := range cfg.Watched {
		known[w.Address] = w.Label
	}
	for _, k := range cfg.Known {
		known[k.Address] = k.Label
	}
	seen := map[string]bool{}
	for _, k := range state.SeenLogs {
		seen[k] = true
	}

	var lines []string
	nextBlock := state.LastBlock
	if snap.block > state.LastBlock {
		if cfg.Token == "" {
			nextBlock = snap.block
		} else {
			logs, lerr := fetchTokenTransfers(state.LastBlock+1, snap.block)
			if lerr != nil {
				// 不推进 lastBlock，下轮重扫这段，避免漏报。
				log.Printf("拉取转账日志失败（下轮重试）：%v", lerr)
			} else {
				nextBlock = snap.block
				for _, tl := range logs {
					key := fmt.Sprintf("%s-%d", tl.TxHash, tl.LogIdx)
					if seen[key] {
						continue
					}
					seen[key] = true
					state.SeenLogs = append(state.SeenLogs, key)
					if tl.Amount < cfg.MinToken {
						continue
					}
					from, watchedFrom := watched[tl.From]
					if !watchedFrom {
						continue
					}
					if _, toKnown := known[tl.To]; toKnown {
						// 监控地址之间互转，或转给已知合约/钱包，不报警。
						continue
					}
					label := from.Label
					if label == "" {
						label = short(tl.From)
					}
					group := from.Group
					if group == "" {
						group = "未分组"
					}
					kind := from.Kind
					if kind == "" {
						kind = "unknown"
					}
					lines = append(lines, fmt.Sprintf("⚠️ 异常转出：%s（%s / %s）→ 未知地址 %s  %s %s\n交易：%s",
						label, group, kind, short(tl.To), fmtAmount(tl.Amount), cfg.TokenSymbol, txURL(tl.TxHash)))
				}
				if len(state.SeenLogs) > 500 {
					state.SeenLogs = state.SeenLogs[len(state.SeenLogs)-500:]
				}
			}
		}
	}

	// DAI gas：内部转账配对 + 每笔交易允许一段 gas 估算，仍异常减少才报警。
	type delta struct {
		addr string
		diff float64
	}
	var drops, gains []delta
	for _, w := range cfg.Watched {
		prev := parseF(state.Gas[w.Address])
		diff := snap.gas[w.Address] - prev
		if diff <= -cfg.MinGas {
			drops = append(drops, delta{w.Address, diff})
		} else if diff >= cfg.MinGas {
			gains = append(gains, delta{w.Address, diff})
		}
	}
	for _, w := range cfg.GasPeers {
		prev := parseF(state.Gas[w.Address])
		diff := snap.gas[w.Address] - prev
		if diff >= cfg.MinGas {
			gains = append(gains, delta{w.Address, diff})
		}
	}
	usedGain := map[string]bool{}
	for _, d := range drops {
		w := watched[d.addr]
		drop := -d.diff
		nonceDiff := uint64(0)
		if snap.nonce[d.addr] > state.Nonce[d.addr] {
			nonceDiff = snap.nonce[d.addr] - state.Nonce[d.addr]
		}
		gasAllow := float64(nonceDiff) * cfg.GasPerTx
		remain := drop - gasAllow
		if remain < cfg.MinGas {
			continue
		}
		matched := false
		for _, g := range gains {
			if usedGain[g.addr] {
				continue
			}
			if g.diff >= remain*0.7 {
				usedGain[g.addr] = true
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		label := w.Label
		if label == "" {
			label = short(d.addr)
		}
		group := w.Group
		if group == "" {
			group = "未分组"
		}
		kind := w.Kind
		if kind == "" {
			kind = "unknown"
		}
		lines = append(lines, fmt.Sprintf("⚠️ DAI(gas) 异常减少：%s（%s / %s）%s -%s DAI（已扣除 %d 笔交易 gas 估算）",
			label, group, kind, short(d.addr), fmtAmount(remain), nonceDiff))
	}
	for a, v := range snap.gas {
		state.Gas[a] = formatGasBalance(v)
	}
	for a, v := range snap.nonce {
		state.Nonce[a] = v
	}
	state.LastBlock = nextBlock
	saveState()
	return snap.block, lines
}

func short(a string) string {
	if len(a) > 10 {
		return a[:8] + "…" + a[len(a)-4:]
	}
	return a
}

func txURL(h string) string {
	if h == "" {
		return ""
	}
	if !strings.HasPrefix(h, "0x") {
		h = "0x" + h
	}
	return cfg.ExplorerBase + "/tx/" + h
}

func formatAlert(block uint64, lines []string) string {
	header := fmt.Sprintf("【TangBot监控】%s 检测到异常（区块 %d）\n", time.Now().Format("2006-01-02 15:04:05"), block)
	return header + strings.Join(lines, "\n")
}

func reportAlerts(block uint64, lines []string) {
	if len(lines) == 0 {
		return
	}
	msg := formatAlert(block, lines)
	log.Printf("发现异常 %d 条：\n%s", len(lines), msg)
	sendAll(msg)
}

func testMessage() string {
	if cfg.Token == "" {
		return "【TangBot监控】测试消息：DAI gas 只读监控已就绪（FT token 尚未配置）。发现异常会在这里提醒。"
	}
	return fmt.Sprintf("【TangBot监控】测试消息：%s / DAI gas 只读监控已就绪。发现异常会在这里提醒。", cfg.TokenSymbol)
}

func startMessage() string {
	if cfg.Token == "" {
		return fmt.Sprintf("【TangBot监控】已启动（只读，共 %d 个地址）：DAI gas 异常减少会在这里提醒；FT token 尚未配置。", len(cfg.Watched))
	}
	return fmt.Sprintf("【TangBot监控】已启动（只读，共 %d 个地址）：%s 异常转出和 DAI gas 异常减少会在这里提醒。", len(cfg.Watched), cfg.TokenSymbol)
}

// ---------- 发送 ----------

func deboxChatTypeAllowed(raw string) bool {
	t := strings.ToLower(strings.TrimSpace(raw))
	return t == "" || t == "private"
}

func hasNotificationSink() bool {
	if strings.TrimSpace(os.Getenv("TANGBOT_DEBOX_APP_KEY")) != "" &&
		strings.TrimSpace(os.Getenv("TANGBOT_DEBOX_CHAT_ID")) != "" &&
		deboxChatTypeAllowed(os.Getenv("TANGBOT_DEBOX_CHAT_TYPE")) {
		return true
	}
	return strings.TrimSpace(os.Getenv("TANGBOT_TG_TOKEN")) != "" && strings.TrimSpace(os.Getenv("TANGBOT_TG_CHAT")) != ""
}

func sendAll(text string) bool {
	delivered := false
	key := strings.TrimSpace(os.Getenv("TANGBOT_DEBOX_APP_KEY"))
	chat := strings.TrimSpace(os.Getenv("TANGBOT_DEBOX_CHAT_ID"))
	if key != "" && chat != "" {
		if !deboxChatTypeAllowed(os.Getenv("TANGBOT_DEBOX_CHAT_TYPE")) {
			log.Printf("DeBox 仅允许私聊，已跳过（TANGBOT_DEBOX_CHAT_TYPE=%q）", os.Getenv("TANGBOT_DEBOX_CHAT_TYPE"))
		} else if err := sendDeBox(key, chat, text); err != nil {
			log.Printf("DeBox 推送失败：%v", err)
		} else {
			log.Printf("DeBox 私聊已推送")
			delivered = true
		}
	}
	tok := strings.TrimSpace(os.Getenv("TANGBOT_TG_TOKEN"))
	tgChat := strings.TrimSpace(os.Getenv("TANGBOT_TG_CHAT"))
	if tok != "" && tgChat != "" {
		if err := sendTelegram(tok, tgChat, text); err != nil {
			log.Printf("Telegram 推送失败：%v", err)
		} else {
			log.Printf("Telegram 已推送")
			delivered = true
		}
	}
	return delivered
}

func clipText(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func sendDeBox(key, chat, text string) error {
	text = clipText(text, 3500)
	body, _ := json.Marshal(map[string]any{
		"chat_id":    chat,
		"chat_type":  "private",
		"content":    text,
		"parse_mode": "richtext",
	})
	req, err := http.NewRequest(http.MethodPost, "https://open.debox.pro/openapi/bot/sendMessage", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-KEY", key)
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var out struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(rb, &out)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(rb), 200))
	}
	if !out.OK {
		if out.Message != "" {
			return fmt.Errorf("DeBox：%s", out.Message)
		}
		return fmt.Errorf("DeBox 返回失败")
	}
	return nil
}

func sendTelegram(tok, chat, text string) error {
	text = clipText(text, 4096)
	body, _ := json.Marshal(map[string]any{
		"chat_id":                  chat,
		"text":                     text,
		"disable_web_page_preview": true,
	})
	req, err := http.NewRequest(http.MethodPost, "https://api.telegram.org/bot"+tok+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(rb), 200))
	}
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(rb, &r)
	if !r.OK {
		if r.Description != "" {
			return fmt.Errorf("Telegram：%s", r.Description)
		}
		return fmt.Errorf("Telegram 返回失败")
	}
	return nil
}
