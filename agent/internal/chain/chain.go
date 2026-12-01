// Package chain is a tiny, dependency-free gno.land client: read-only queries
// over JSON-RPC, and writes by shelling out to gnokey (so keys never leave
// gnokey's keybase).
package chain

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Client talks to one chain.
type Client struct {
	Remote  string // e.g. https://rpc.onyx.testnets.gno.land:443
	ChainID string // e.g. onyx-1

	// Signing (only needed for Call).
	Gnokey       string // path to gnokey, default "gnokey"
	KeyName      string // gnokey key name
	KeyHome      string // gnokey -home, optional
	PasswordFile string // file holding the key password, optional
	GasWanted    int64
	GasFee       string

	HTTP *http.Client
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// Query runs an abci_query (e.g. "vm/qrender") and returns the raw data.
func (c *Client) Query(ctx context.Context, path, data string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "abci_query",
		"params": map[string]any{"path": path, "data": base64.StdEncoding.EncodeToString([]byte(data))},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Remote, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	var out struct {
		Error  *struct{ Message, Data string } `json:"error"`
		Result struct {
			Response struct {
				ResponseBase struct {
					Error any    `json:"Error"`
					Data  []byte `json:"Data"`
					Log   string `json:"Log"`
				} `json:"ResponseBase"`
			} `json:"response"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decode rpc response: %w", err)
	}
	if out.Error != nil {
		return "", fmt.Errorf("rpc error: %s %s", out.Error.Message, out.Error.Data)
	}
	rb := out.Result.Response.ResponseBase
	if rb.Error != nil {
		return "", fmt.Errorf("query %s failed: %s", path, logReason(rb.Log))
	}
	return string(rb.Data), nil
}

// Render returns Render(path) of a realm.
func (c *Client) Render(ctx context.Context, pkgpath, path string) (string, error) {
	return c.Query(ctx, "vm/qrender", pkgpath+":"+path)
}

// Files lists a package's files.
func (c *Client) Files(ctx context.Context, pkgpath string) ([]string, error) {
	out, err := c.Query(ctx, "vm/qfile", pkgpath)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(strings.TrimSpace(out), "\n") {
		if f = strings.TrimSpace(f); f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// File returns one file of a package.
func (c *Client) File(ctx context.Context, pkgpath, name string) (string, error) {
	return c.Query(ctx, "vm/qfile", pkgpath+"/"+name)
}

// Balance returns the ugnot balance of addr.
func (c *Client) Balance(ctx context.Context, addr string) (int64, error) {
	out, err := c.Query(ctx, "bank/balances/"+addr, "")
	if err != nil {
		return 0, err
	}
	var coins string
	_ = json.Unmarshal([]byte(out), &coins)
	if coins == "" {
		coins = strings.Trim(out, "\"")
	}
	for _, c := range strings.Split(coins, ",") {
		if strings.HasSuffix(c, "ugnot") {
			var n int64
			_, err := fmt.Sscanf(strings.TrimSuffix(c, "ugnot"), "%d", &n)
			return n, err
		}
	}
	return 0, nil
}

// TxResult is what gnokey reported for a broadcast transaction.
type TxResult struct {
	Hash       string
	GasUsed    string
	StorageFee string // deposit locked (or refunded, negative) for state growth
	Output     string
}

var (
	reHash = regexp.MustCompile(`TX HASH:\s+(\S+)`)
	reGas  = regexp.MustCompile(`GAS USED:\s+(\d+)`)
	reFee  = regexp.MustCompile(`STORAGE FEE:\s+(\S+)`)
)

// ErrTx is returned when the chain rejected the transaction.
var ErrTx = errors.New("transaction failed")

// Call broadcasts MsgCall pkgpath.fn(args...) signed by KeyName.
func (c *Client) Call(ctx context.Context, pkgpath, fn string, send string, args ...string) (TxResult, error) {
	if c.KeyName == "" {
		return TxResult{}, errors.New("no signing key configured")
	}
	bin := c.Gnokey
	if bin == "" {
		bin = "gnokey"
	}
	gas := c.GasWanted
	if gas == 0 {
		gas = 30_000_000
	}
	fee := c.GasFee
	if fee == "" {
		fee = fmt.Sprintf("%dugnot", gas/1000+1000)
	}
	argv := []string{"maketx", "call"}
	if c.KeyHome != "" {
		argv = append(argv, "-home", c.KeyHome)
	}
	if c.PasswordFile != "" {
		argv = append(argv, "-insecure-password-stdin")
	}
	argv = append(argv, "-pkgpath", pkgpath, "-func", fn)
	for _, a := range args {
		argv = append(argv, "-args", a)
	}
	if send != "" {
		argv = append(argv, "-send", send)
	}
	argv = append(argv, "-gas-fee", fee, "-gas-wanted", fmt.Sprint(gas),
		"-broadcast", "-chainid", c.ChainID, "-remote", c.Remote, c.KeyName)
	cmd := exec.CommandContext(ctx, bin, argv...)
	if c.PasswordFile != "" {
		pw, err := os.ReadFile(c.PasswordFile)
		if err != nil {
			return TxResult{}, fmt.Errorf("read password file: %w", err)
		}
		cmd.Stdin = bytes.NewReader(pw)
	}
	outb, err := cmd.CombinedOutput()
	out := string(outb)
	res := TxResult{Output: out}
	if m := reHash.FindStringSubmatch(out); m != nil {
		res.Hash = m[1]
	}
	if m := reGas.FindStringSubmatch(out); m != nil {
		res.GasUsed = m[1]
	}
	if m := reFee.FindStringSubmatch(out); m != nil {
		res.StorageFee = m[1]
	}
	if err != nil || !strings.Contains(out, "OK!") {
		return res, fmt.Errorf("%w: %s", ErrTx, explain(out))
	}
	return res, nil
}

// explain pulls the human reason out of gnokey's error dump.
func explain(out string) string {
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "Data:") && !strings.Contains(l, "{") {
			return strings.TrimSpace(strings.TrimPrefix(l, "Data:"))
		}
	}
	for _, key := range []string{"panic:", "Exception:", "Error"} {
		if i := strings.Index(out, key); i >= 0 {
			return firstLine(out[i:])
		}
	}
	return firstLine(out)
}

// logReason pulls "package not found: x" out of a tm2 error log.
func logReason(log string) string {
	for _, l := range strings.Split(log, "\n") {
		if i := strings.LastIndex(l, ".go:"); i >= 0 {
			if j := strings.Index(l[i:], " - "); j >= 0 {
				return strings.TrimSpace(l[i+j+3:])
			}
		}
	}
	return firstLine(log)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
