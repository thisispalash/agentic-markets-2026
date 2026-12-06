package proxy_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"

	"tollgate/internal/chain"
	"tollgate/internal/config"
	"tollgate/internal/pay"
	"tollgate/internal/proxy"
	"tollgate/internal/spec"
)

const (
	vectorPayer = "0x1111111111111111111111111111111111111111"
	vectorTx    = "0x2222222222222222222222222222222222222222222222222222222222222222"
	vectorPayID = "0xf4f69ba108f6504dc58f181a5b843d353a4b9b2ec8149a50e0822656df2c3a8c"
	payTo       = "0x0000000000000000000000000000000000000001"
	asset       = "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238"
	network     = "eip155:11155111"

	demoSpec = `
openapi: 3.0.3
info: {title: demo, version: "1"}
paths:
  /weather:
    get:
      operationId: weather
      summary: Weather
  /items/{item_id}:
    get:
      operationId: item
  /health:
    get:
      operationId: health
`
)

type hit struct {
	n      int
	path   string
	query  string
	pay    string
	points string
	body   string
}

func newUpstream(t *testing.T) (*httptest.Server, *hit) {
	t.Helper()
	h := &hit{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.n++
		h.path = r.URL.Path
		h.query = r.URL.RawQuery
		h.pay = r.Header.Get(pay.PaymentHeader)
		h.points = r.Header.Get("X-Tollgate-Points")
		buf, _ := io.ReadAll(r.Body)
		h.body = string(buf)
		switch r.URL.Path {
		case "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case "/weather":
			_, _ = io.WriteString(w, `{"weather":"foggy"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, h
}

type fakePay struct {
	payer      string
	tx         string
	ok         bool
	err        error
	challenges int
	settles    int
	price      string
}

func (f *fakePay) Challenge(_ context.Context, op pay.PricedOp) ([]byte, error) {
	f.challenges++
	f.price = op.Price
	return []byte(`{"accepts":[{"scheme":"exact","payTo":"` + payTo + `","network":"` + network + `"}]}`), nil
}

func (f *fakePay) Settle(context.Context, *http.Request, pay.PricedOp) (string, string, bool, error) {
	f.settles++
	return f.payer, f.tx, f.ok, f.err
}

type fatalChain struct{ t *testing.T }

func (f fatalChain) Quote(context.Context, *big.Int) (*big.Int, error) {
	f.t.Fatal("Quote called")
	return nil, nil
}

func (f fatalChain) AccountAndMint(context.Context, [32]byte, common.Address, *big.Int, *big.Int, *big.Int) error {
	f.t.Fatal("AccountAndMint called")
	return nil
}

func (f fatalChain) VerifyBurn(context.Context, string) ([32]byte, *big.Int, *big.Int, bool, error) {
	f.t.Fatal("VerifyBurn called")
	return [32]byte{}, nil, nil, false, nil
}

func (f fatalChain) AllowAndSeed(context.Context, common.Address, *big.Int) error {
	f.t.Fatal("AllowAndSeed called")
	return nil
}

type acct struct {
	id             [32]byte
	payer          common.Address
	usdc, fee, reb *big.Int
}

type recChain struct {
	quote    *big.Int
	mintErr  error
	seedErr  error
	calls    []acct
	seeds    int
	burnID   [32]byte
	burnPt   *big.Int
	burnUSDC *big.Int
}

func (c *recChain) Quote(context.Context, *big.Int) (*big.Int, error) {
	return new(big.Int).Set(c.quote), nil
}

func (c *recChain) AccountAndMint(_ context.Context, id [32]byte, payer common.Address, usdc, fee, rebate *big.Int) error {
	c.calls = append(c.calls, acct{
		id: id, payer: payer,
		usdc: new(big.Int).Set(usdc), fee: new(big.Int).Set(fee), reb: new(big.Int).Set(rebate),
	})
	return c.mintErr
}

func (c *recChain) VerifyBurn(context.Context, string) ([32]byte, *big.Int, *big.Int, bool, error) {
	pt := c.burnPt
	if pt == nil {
		pt = big.NewInt(0)
	}
	usdc := c.burnUSDC
	if usdc == nil {
		usdc = big.NewInt(0)
	}
	return c.burnID, new(big.Int).Set(pt), new(big.Int).Set(usdc), true, nil
}

func (c *recChain) AllowAndSeed(context.Context, common.Address, *big.Int) error {
	c.seeds++
	return c.seedErr
}

func load(t *testing.T, pot, opsYAML string) *config.File {
	t.Helper()
	ops, err := spec.Parse([]byte(demoSpec))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`
provider: acme
network: eip155:11155111
asset: "` + asset + `"
pay_to: "` + payTo + `"
pot: "` + pot + `"
points_per_usdc: 100
expiry: 7d
operations:
` + opsYAML)
	f, err := config.Load(ops, raw)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const pricedOps = `
  "GET /weather":
    price: "1"
    rebate_bps: 1000
    accept_points: true
  "GET /health":
    price: "0"
  "GET /items/{item_id}":
    price: "1"
`

func handler(t *testing.T, file *config.File, up *url.URL, settler pay.Settler, ch, burns chain.Chain) http.Handler {
	t.Helper()
	return proxy.New(proxy.Options{
		Operations: file.Operations,
		Upstream:   up,
		Settler:    settler,
		Chain:      ch,
		Burns:      burns,
		Example:    file.Example(),
		Asset:      file.Asset,
		PayTo:      file.PayTo,
		Pot:        file.Pot,
		Network:    file.Network,
		PerUsdc:    file.PointsPerUsdc,
	})
}

func do(h http.Handler, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func toll(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	got, ok := doc["tollgate"].(map[string]any)
	if !ok {
		t.Fatalf("body %s", body)
	}
	return got
}

func TestExampleMode(t *testing.T) {
	srv, up := newUpstream(t)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	file := load(t, "0x0000000000000000000000000000000000000000", pricedOps)
	settler := &fakePay{payer: vectorPayer, tx: vectorTx, ok: true}
	h := handler(t, file, u, settler, fatalChain{t}, fatalChain{t})

	rec := do(h, http.MethodGet, "/health?q=1", map[string]string{
		pay.PaymentHeader:   "secret",
		"X-Tollgate-Points": "0x" + strings.Repeat("ab", 32),
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("health %d %s", rec.Code, rec.Body.String())
	}
	if up.path != "/health" || up.query != "q=1" || up.pay != "" || up.points != "" {
		t.Fatalf("upstream %+v", up)
	}
	if settler.settles != 0 {
		t.Fatal("settled a free call")
	}

	rec = do(h, http.MethodGet, "/weather", nil)
	if rec.Code != 402 {
		t.Fatalf("weather %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), payTo) || !strings.Contains(rec.Body.String(), network) {
		t.Fatalf("body %s", rec.Body.String())
	}
	body := toll(t, rec.Body.Bytes())
	if body["acceptPoints"] != true || body["points"] != "100" || body["usdcValue"] != "1000000" {
		t.Fatalf("tollgate %#v", body)
	}
	if body["points"] == "10" {
		t.Fatal("quoted the mint")
	}
	id1, _ := body["paymentId"].(string)
	if len(id1) != 66 || !strings.HasPrefix(id1, "0x") {
		t.Fatalf("paymentId %q", id1)
	}
	rec = do(h, http.MethodGet, "/weather", nil)
	id2, _ := toll(t, rec.Body.Bytes())["paymentId"].(string)
	if id1 == id2 || rec.Code != 402 {
		t.Fatalf("ids %s %s", id1, id2)
	}
	if up.n != 1 {
		t.Fatalf("unpaid was proxied, hits %d", up.n)
	}

	rec = do(h, http.MethodGet, "/weather", map[string]string{pay.PaymentHeader: "payload"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "foggy") {
		t.Fatalf("settled %d %s", rec.Code, rec.Body.String())
	}
	if up.pay != "" || up.points != "" || up.path != "/weather" {
		t.Fatalf("settled upstream %+v", up)
	}

	settler.ok = false
	before := up.n
	rec = do(h, http.MethodGet, "/weather", map[string]string{pay.PaymentHeader: "payload"})
	if rec.Code != 402 || up.n != before {
		t.Fatalf("reject %d hits %d", rec.Code, up.n)
	}

	rec = do(h, http.MethodGet, "/items/42", nil)
	if rec.Code != 402 {
		t.Fatalf("items %d", rec.Code)
	}
	if toll(t, rec.Body.Bytes())["acceptPoints"] != false {
		t.Fatal("items accept points")
	}

	rec = do(h, http.MethodGet, "/no/such", nil)
	if rec.Code != 404 || up.path != "/no/such" {
		t.Fatalf("unknown %d %s", rec.Code, up.path)
	}
}

func TestPointsBurnOnce(t *testing.T) {
	srv, up := newUpstream(t)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	file := load(t, "0x0000000000000000000000000000000000000000", pricedOps)
	settler := &fakePay{payer: vectorPayer, tx: vectorTx, ok: true}
	burns := &recChain{quote: big.NewInt(1), burnPt: big.NewInt(0)}
	h := handler(t, file, u, settler, fatalChain{t}, burns)

	rec := do(h, http.MethodGet, "/weather", nil)
	if rec.Code != 402 {
		t.Fatal(rec.Code)
	}
	idText := toll(t, rec.Body.Bytes())["paymentId"].(string)
	raw, err := hex.DecodeString(strings.TrimPrefix(idText, "0x"))
	if err != nil || len(raw) != 32 {
		t.Fatal(err)
	}
	copy(burns.burnID[:], raw)
	tx := "0x" + strings.Repeat("ab", 32)

	burns.burnUSDC = big.NewInt(999_999)
	before := up.n
	rec = do(h, http.MethodGet, "/weather", map[string]string{"X-Tollgate-Points": tx})
	if rec.Code != 402 || up.n != before || settler.settles != 0 {
		t.Fatalf("short burn %d hits %d settles %d", rec.Code, up.n, settler.settles)
	}

	burns.burnUSDC = big.NewInt(1_000_000)
	rec = do(h, http.MethodGet, "/weather", map[string]string{"X-Tollgate-Points": tx})
	if rec.Code != 200 || settler.settles != 0 {
		t.Fatalf("burn %d settles %d %s", rec.Code, settler.settles, rec.Body.String())
	}
	if up.points != "" || up.pay != "" {
		t.Fatalf("headers leaked %+v", up)
	}
	paid := up.n
	rec = do(h, http.MethodGet, "/weather", map[string]string{"X-Tollgate-Points": tx})
	if rec.Code != 402 || up.n != paid || settler.settles != 0 {
		t.Fatalf("replay %d hits %d settles %d", rec.Code, up.n, settler.settles)
	}
}

func TestChainMode(t *testing.T) {
	srv, up := newUpstream(t)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	file := load(t, "0x0000000000000000000000000000000000000002", pricedOps)
	if file.Example() {
		t.Fatal("pot should be chain mode")
	}
	settler := &fakePay{payer: vectorPayer, tx: vectorTx, ok: true}
	ch := &recChain{quote: big.NewInt(77), burnPt: big.NewInt(1)}
	h := handler(t, file, u, settler, ch, ch)

	rec := do(h, http.MethodGet, "/weather", nil)
	if rec.Code != 402 {
		t.Fatal(rec.Body.String())
	}
	body := toll(t, rec.Body.Bytes())
	if body["points"] != "77" || body["points"] == "100" || body["usdcValue"] != "1000000" {
		t.Fatalf("quote %#v", body)
	}
	if len(ch.calls) != 0 || up.n != 0 {
		t.Fatalf("unpaid called chain or upstream")
	}

	rec = do(h, http.MethodGet, "/weather", map[string]string{pay.PaymentHeader: "payload"})
	if rec.Code != 200 || up.path != "/weather" {
		t.Fatalf("settled %d %s", rec.Code, rec.Body.String())
	}
	if len(ch.calls) != 1 {
		t.Fatalf("calls %d", len(ch.calls))
	}
	call := ch.calls[0]
	wantID := [32]byte(common.HexToHash(vectorPayID))
	if call.id != wantID {
		t.Fatalf("paymentId %x", call.id)
	}
	if call.payer != common.HexToAddress(vectorPayer) {
		t.Fatal(call.payer.Hex())
	}
	if call.usdc.Cmp(big.NewInt(1_000_000)) != 0 || call.fee.Cmp(big.NewInt(900_000)) != 0 || call.reb.Cmp(big.NewInt(100_000)) != 0 {
		t.Fatalf("usdc %s fee %s rebate %s", call.usdc, call.fee, call.reb)
	}

	ch.mintErr = errMint
	before := up.n
	rec = do(h, http.MethodGet, "/weather", map[string]string{pay.PaymentHeader: "payload"})
	if rec.Code != 402 || up.n != before {
		t.Fatalf("mint error %d hits %d", rec.Code, up.n)
	}
	if len(ch.calls) != 2 {
		t.Fatalf("mint attempts %d", len(ch.calls))
	}
}

func TestPartialPointsThenCashRebate(t *testing.T) {
	srv, up := newUpstream(t)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ops := `
  "GET /weather":
    price: "10"
    rebate_bps: 1000
    accept_points: true
  "GET /health":
    price: "0"
  "GET /items/{item_id}":
    price: "0"
`
	file := load(t, "0x0000000000000000000000000000000000000002", ops)
	settler := &fakePay{payer: vectorPayer, tx: vectorTx, ok: true}
	ch := &recChain{quote: big.NewInt(1000), burnUSDC: big.NewInt(1_000_000)}
	h := handler(t, file, u, settler, ch, ch)

	rec := do(h, http.MethodGet, "/weather", nil)
	if rec.Code != 402 {
		t.Fatal(rec.Body.String())
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(toll(t, rec.Body.Bytes())["paymentId"].(string), "0x"))
	if err != nil || len(raw) != 32 {
		t.Fatal(err)
	}
	copy(ch.burnID[:], raw)
	tx := "0x" + strings.Repeat("cd", 32)

	rec = do(h, http.MethodGet, "/weather", map[string]string{"X-Tollgate-Points": tx})
	if rec.Code != 402 || settler.price != "$9" || up.n != 0 || len(ch.calls) != 0 {
		t.Fatalf("partial %d price %s hits %d calls %d body %s", rec.Code, settler.price, up.n, len(ch.calls), rec.Body.String())
	}
	body := toll(t, rec.Body.Bytes())
	if body["acceptPoints"] != false || body["scheme"] != nil {
		t.Fatalf("points leg %#v", body)
	}

	rec = do(h, http.MethodGet, "/weather", map[string]string{
		"X-Tollgate-Points": tx,
		pay.PaymentHeader:   "payload",
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "foggy") {
		t.Fatalf("settled %d %s", rec.Code, rec.Body.String())
	}
	if len(ch.calls) != 1 {
		t.Fatalf("calls %d", len(ch.calls))
	}
	call := ch.calls[0]
	if call.usdc.Cmp(big.NewInt(9_000_000)) != 0 || call.fee.Cmp(big.NewInt(8_100_000)) != 0 || call.reb.Cmp(big.NewInt(900_000)) != 0 {
		t.Fatalf("usdc %s fee %s rebate %s", call.usdc, call.fee, call.reb)
	}
	if ch.seeds != 1 {
		t.Fatalf("seeds %d", ch.seeds)
	}

	ch.burnUSDC = big.NewInt(10_000_000)
	rec = do(h, http.MethodGet, "/weather", nil)
	raw, _ = hex.DecodeString(strings.TrimPrefix(toll(t, rec.Body.Bytes())["paymentId"].(string), "0x"))
	copy(ch.burnID[:], raw)
	before := len(ch.calls)
	rec = do(h, http.MethodGet, "/weather", map[string]string{"X-Tollgate-Points": tx})
	if rec.Code != 200 || len(ch.calls) != before {
		t.Fatalf("full points %d calls %d", rec.Code, len(ch.calls))
	}
}

func TestSeedFailureStillProxies(t *testing.T) {
	srv, _ := newUpstream(t)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	file := load(t, "0x0000000000000000000000000000000000000002", pricedOps)
	settler := &fakePay{payer: vectorPayer, tx: vectorTx, ok: true}
	ch := &recChain{quote: big.NewInt(1), seedErr: errMint}
	h := handler(t, file, u, settler, ch, ch)
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	rec := do(h, http.MethodGet, "/weather", map[string]string{pay.PaymentHeader: "payload"})
	if rec.Code != 200 || !strings.Contains(buf.String(), "seed-failed") {
		t.Fatalf("code %d log %q", rec.Code, buf.String())
	}
	if len(ch.calls) != 1 {
		t.Fatalf("mint calls %d", len(ch.calls))
	}
}

type mintErr string

func (e mintErr) Error() string { return string(e) }

const errMint mintErr = "account reverted"
