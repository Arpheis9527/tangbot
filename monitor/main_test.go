package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeReceipt struct {
	Topics          []string `json:"topics"`
	Data            string   `json:"data"`
	TransactionHash string   `json:"transactionHash"`
	LogIndex        string   `json:"logIndex"`
}

func padAddress(a string) string {
	return "0x" + strings.Repeat("0", 24) + strings.TrimPrefix(strings.ToLower(a), "0x")
}

func wei(n int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(n), big.NewInt(1_000_000_000_000_000_000))
}

func TestPollFTAndGasAlerts(t *testing.T) {
	const (
		master  = "0xf39fd6e51aad88f6f4ce6ab8827279cfffb92266"
		member  = "0x70997970c51812dc3a010c7d01b50e0d17dc79c8"
		arena   = "0x1000000000000000000000000000000000000001"
		token   = "0x1000000000000000000000000000000000000002"
		unknown = "0x1000000000000000000000000000000000000003"
	)
	f := &fakeRPC{
		block: 100,
		balances: map[string]*big.Int{
			master: wei(10),
			member: wei(5),
		},
		nonces: map[string]uint64{master: 0, member: 0},
	}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	defer server.Close()

	cfg = Config{
		RPC:          []string{server.URL},
		Token:        token,
		TokenSymbol:  "FT",
		GasToken:     defaultGasToken,
		MinToken:     1,
		MinGas:       0.1,
		GasPerTx:     0.05,
		StateFile:    filepath.Join(t.TempDir(), "state.json"),
		ExplorerBase: "https://browser.example",
		Watched: []Watched{
			{Address: master, Group: "测试组", Label: "主号", Kind: "master"},
			{Address: member, Group: "测试组", Label: "队员", Kind: "member"},
		},
		Known: []Watched{{Address: arena, Label: "Arena"}},
	}
	state = State{}
	rpcIdx = 0
	loadState()

	if block, lines := poll(true); block != 100 || len(lines) != 0 {
		t.Fatalf("first poll: block=%d lines=%v", block, lines)
	}
	if !state.Initialized {
		t.Fatal("state should be initialized after the baseline poll")
	}

	f.block = 101
	// 主号减少 0.5 DAI；同一轮有 2 笔交易，gas 估算 2 × 0.05 = 0.1 DAI，
	// 剩余 0.4 DAI 超过 minGas，应告警。另外两笔 FT 转账分别转给已知 Arena 和组内队员，不告警。
	f.balances[master] = new(big.Int).Sub(wei(10), new(big.Int).Div(wei(1), big.NewInt(2))) // 9.5 DAI
	f.nonces[master] = 2
	f.logs = []fakeReceipt{
		{Topics: []string{transferTopic, padAddress(master), padAddress(unknown)}, Data: "0x" + wei(2).Text(16), TransactionHash: "0x" + strings.Repeat("a", 64), LogIndex: "0x0"},
		{Topics: []string{transferTopic, padAddress(master), padAddress(arena)}, Data: "0x" + wei(5).Text(16), TransactionHash: "0x" + strings.Repeat("b", 64), LogIndex: "0x1"},
		{Topics: []string{transferTopic, padAddress(master), padAddress(member)}, Data: "0x" + wei(1).Text(16), TransactionHash: "0x" + strings.Repeat("c", 64), LogIndex: "0x2"},
	}

	block, lines := poll(false)
	if block != 101 {
		t.Fatalf("second poll block=%d", block)
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "2 FT") {
		t.Errorf("missing token alert: %s", joined)
	}
	if !strings.Contains(joined, "0.4 DAI") {
		t.Errorf("missing gas alert after gas allowance (drop 0.5 DAI, nonce 2 => 0.4 remaining): %s", joined)
	}
	if strings.Contains(joined, "5 FT") || strings.Contains(joined, "1 FT") {
		t.Errorf("known/internal token transfer should not alert: %s", joined)
	}
	if len(lines) != 2 {
		t.Errorf("want 2 alert lines, got %d: %s", len(lines), joined)
	}
}

type fakeRPC struct {
	block    uint64
	balances map[string]*big.Int
	nonces   map[string]uint64
	logs     []fakeReceipt
}

func (f *fakeRPC) serve(w http.ResponseWriter, r *http.Request) {
	var reqs []struct {
		ID     int               `json:"id"`
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&reqs); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	out := make([]map[string]any, 0, len(reqs))
	for _, req := range reqs {
		var result any
		switch req.Method {
		case "eth_blockNumber":
			result = fmt.Sprintf("0x%x", f.block)
		case "eth_call":
			var call struct {
				Data string `json:"data"`
			}
			if len(req.Params) > 0 {
				_ = json.Unmarshal(req.Params[0], &call)
			}
			addr := "0x" + strings.TrimPrefix(call.Data[len(call.Data)-40:], "0x")
			addr = strings.ToLower(addr)
			bal := f.balances[addr]
			if bal == nil {
				bal = new(big.Int)
			}
			result = "0x" + bal.Text(16)
		case "eth_getTransactionCount":
			var addr string
			if len(req.Params) > 0 {
				_ = json.Unmarshal(req.Params[0], &addr)
			}
			result = fmt.Sprintf("0x%x", f.nonces[strings.ToLower(addr)])
		case "eth_getLogs":
			result = f.logs
		}
		out = append(out, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
	_ = json.NewEncoder(w).Encode(out)
}

func TestDeboxChatTypeAllowed(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"", true},
		{"private", true},
		{"PRIVATE", true},
		{"group", false},
		{"GROUP", false},
	} {
		if got := deboxChatTypeAllowed(tc.in); got != tc.want {
			t.Errorf("deboxChatTypeAllowed(%q)=%v want %v", tc.in, got, tc.want)
		}
	}
}

func TestLoadConfigDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	body := `{"watched":[{"address":"0xF39FD6E51AAD88F6F4CE6AB8827279CFFFB92266","kind":"master"}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg = Config{}
	if err := loadConfig(path); err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "" {
		t.Fatalf("token should stay empty until configured, got %q", cfg.Token)
	}
	if !strings.EqualFold(cfg.GasToken, defaultGasToken) {
		t.Fatalf("gas token=%q", cfg.GasToken)
	}
	if cfg.PollSeconds != 60 || cfg.MinToken != 0.01 || cfg.MinGas != 0.1 || cfg.GasPerTx != 0.05 {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	if len(cfg.RPC) == 0 || len(cfg.Watched) != 1 || cfg.Watched[0].Address != "0xf39fd6e51aad88f6f4ce6ab8827279cfffb92266" {
		t.Fatalf("normalized config unexpected: %+v", cfg)
	}
	if cfg.ExplorerBase != "https://browser.anubispace.org" {
		t.Fatalf("explorer=%q", cfg.ExplorerBase)
	}

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"token":"0x123","watched":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadConfig(bad); err == nil {
		t.Fatal("invalid token address should be rejected")
	}
}
