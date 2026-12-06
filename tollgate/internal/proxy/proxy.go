// Package proxy is the tollgate HTTP handler.
package proxy

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"tollgate/internal/chain"
	"tollgate/internal/config"
	"tollgate/internal/match"
	"tollgate/internal/pay"
	"tollgate/internal/points"
	"tollgate/internal/rate"
)

// Handler proxies a matched free request and answers 402 for an unpaid priced one.
type Handler struct {
	ops     []config.Operation
	byKey   map[string]config.Operation
	tmpls   []match.Template
	settler pay.Settler
	chain   chain.Chain
	burns   chain.Chain
	example bool
	asset   string
	payTo   string
	pot     string
	network string
	perUsdc int64
	quotes  points.Store
	proxy   *httputil.ReverseProxy
	now     func() time.Time
}

// Options builds a Handler. Chain is not called when Example is true.
// Burns verifies a points transaction. In chain mode it is the same client.
type Options struct {
	Operations []config.Operation
	Upstream   *url.URL
	Settler    pay.Settler
	Chain      chain.Chain
	Burns      chain.Chain
	Example    bool
	Asset      string
	PayTo      string
	Pot        string
	Network    string
	PerUsdc    int64
	Now        func() time.Time
}

// New returns the proxy handler.
func New(opt Options) *Handler {
	h := &Handler{
		ops:     opt.Operations,
		byKey:   map[string]config.Operation{},
		settler: opt.Settler,
		chain:   opt.Chain,
		burns:   opt.Burns,
		example: opt.Example,
		asset:   opt.Asset,
		payTo:   opt.PayTo,
		pot:     opt.Pot,
		network: opt.Network,
		perUsdc: opt.PerUsdc,
		now:     opt.Now,
	}
	if h.now == nil {
		h.now = time.Now
	}
	for _, op := range opt.Operations {
		h.byKey[op.Key()] = op
		h.tmpls = append(h.tmpls, match.Compile(op.Method, op.Path))
	}
	upstream := *opt.Upstream
	upstream.Path = ""
	upstream.RawPath = ""
	upstream.RawQuery = ""
	h.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&upstream)
			pr.Out.URL.Path = pr.In.URL.Path
			pr.Out.URL.RawPath = pr.In.URL.RawPath
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			pr.Out.Host = upstream.Host
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		},
	}
	return h
}

// ServeHTTP matches, charges, and proxies.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	path := r.URL.Path
	tmpl, ok := match.Best(method, path, h.tmpls)
	if !ok {
		h.log(method, path, "pass", "free")
		strip(r)
		h.proxy.ServeHTTP(w, r)
		return
	}
	op := h.byKey[tmpl.Method+" "+tmpl.Path]
	label := op.Key()
	if op.Atomic.Sign() == 0 {
		h.log(method, path, label, "free")
		strip(r)
		h.proxy.ServeHTTP(w, r)
		return
	}
	cash := new(big.Int).Set(op.Atomic)
	var burnID [32]byte
	haveBurn := false
	if op.AcceptPoints && strings.TrimSpace(r.Header.Get("X-Tollgate-Points")) != "" {
		id, liability, err := h.readBurn(r)
		if err != nil {
			h.log(method, path, label, "reject")
			h.write402(w, r, op, op.Atomic, true)
			return
		}
		haveBurn = true
		burnID = id
		if liability.Cmp(op.Atomic) >= 0 {
			if err := h.quotes.Take(burnID, h.now()); err != nil {
				h.log(method, path, label, "reject")
				h.write402(w, r, op, op.Atomic, true)
				return
			}
			h.log(method, path, label, "points")
			strip(r)
			h.proxy.ServeHTTP(w, r)
			return
		}
		cash = new(big.Int).Sub(op.Atomic, liability)
	}
	if strings.TrimSpace(r.Header.Get(pay.PaymentHeader)) != "" {
		payer, txHash, settled, err := h.settler.Settle(r.Context(), r, h.pricedAmount(r, op, cash))
		if err != nil || !settled {
			h.log(method, path, label, "reject")
			h.write402(w, r, op, cash, !haveBurn)
			return
		}
		if !h.example {
			if err := h.account(r.Context(), op, payer, txHash, cash); err != nil {
				h.log(method, path, label, "reject")
				h.write402(w, r, op, cash, !haveBurn)
				return
			}
		}
		if haveBurn {
			// Mint already succeeded. A repeated take must not turn the response into a 402.
			_ = h.quotes.Take(burnID, h.now())
		}
		h.log(method, path, label, "settled")
		strip(r)
		h.proxy.ServeHTTP(w, r)
		return
	}
	h.log(method, path, label, "unpaid")
	h.write402(w, r, op, cash, !haveBurn)
}

func (h *Handler) readBurn(r *http.Request) ([32]byte, *big.Int, error) {
	var id [32]byte
	header := r.Header.Get("X-Tollgate-Points")
	if _, err := decode32(header); err != nil {
		return id, nil, err
	}
	if h.burns == nil {
		return id, nil, errors.New("no burn checker")
	}
	gotID, _, liability, ok, err := h.burns.VerifyBurn(r.Context(), header)
	if err != nil {
		return id, nil, err
	}
	if !ok {
		return id, nil, errors.New("burn was not verified")
	}
	if err := h.quotes.Known(gotID, h.now()); err != nil {
		return id, nil, err
	}
	if liability == nil {
		liability = big.NewInt(0)
	}
	return gotID, liability, nil
}

func (h *Handler) account(ctx context.Context, op config.Operation, payer, txHash string, cash *big.Int) error {
	if h.chain == nil {
		return errors.New("no chain")
	}
	addr := common.HexToAddress(payer)
	hash := common.HexToHash(txHash)
	sum, err := rate.PaymentID(addr, hash)
	if err != nil {
		return err
	}
	var id [32]byte
	copy(id[:], sum.Bytes())
	fee, rebate := rate.Split(cash, int64(op.RebateBps))
	if err := h.chain.AccountAndMint(ctx, id, addr, cash, fee, rebate); err != nil {
		return err
	}
	if rebate.Sign() > 0 {
		if err := h.chain.AllowAndSeed(ctx, addr, rebate); err != nil {
			log.Printf("seed-failed")
		}
	}
	return nil
}

func (h *Handler) write402(w http.ResponseWriter, r *http.Request, op config.Operation, cash *big.Int, offerPoints bool) {
	ctx := r.Context()
	sdkBody, err := h.settler.Challenge(ctx, h.pricedAmount(r, op, cash))
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		return
	}
	toll := any(map[string]any{"acceptPoints": false})
	if offerPoints {
		toll, err = h.tollgate(ctx, op)
	}
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		return
	}
	body, err := mergeToll(sdkBody, toll)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("PAYMENT-REQUIRED", base64.StdEncoding.EncodeToString(sdkBody))
	w.WriteHeader(http.StatusPaymentRequired)
	_, _ = w.Write(body)
}

func (h *Handler) tollgate(ctx context.Context, op config.Operation) (any, error) {
	if !op.AcceptPoints {
		return map[string]any{"acceptPoints": false}, nil
	}
	pts, err := h.quotePoints(ctx, op.Atomic)
	if err != nil {
		return nil, err
	}
	id, err := h.quotes.Issue(pts, h.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"acceptPoints": true,
		"scheme":       "points",
		"pot":          h.pot,
		"asset":        h.asset,
		"payTo":        h.payTo,
		"network":      h.network,
		"paymentId":    id,
		"points":       pts.String(),
		"usdcValue":    op.Atomic.String(),
	}, nil
}

func (h *Handler) quotePoints(ctx context.Context, usdc *big.Int) (*big.Int, error) {
	if h.example {
		return rate.New(h.perUsdc).Quote(usdc, h.now().Unix())
	}
	if h.chain == nil {
		return nil, errors.New("no chain")
	}
	return h.chain.Quote(ctx, usdc)
}

func (h *Handler) pricedAmount(r *http.Request, op config.Operation, atomic *big.Int) pay.PricedOp {
	p := h.priced(r, op)
	p.Price = "$" + formatUSDC(atomic)
	return p
}

func formatUSDC(atomic *big.Int) string {
	if atomic == nil {
		return "0"
	}
	sign := ""
	v := new(big.Int).Set(atomic)
	if v.Sign() < 0 {
		sign = "-"
		v.Abs(v)
	}
	unit := big.NewInt(1_000_000)
	whole := new(big.Int).Quo(v, unit)
	frac := new(big.Int).Mod(v, unit)
	if frac.Sign() == 0 {
		return sign + whole.String()
	}
	fracText := fmt.Sprintf("%06d", frac.Int64())
	fracText = strings.TrimRight(fracText, "0")
	return sign + whole.String() + "." + fracText
}

func (h *Handler) priced(r *http.Request, op config.Operation) pay.PricedOp {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	summary := op.Summary
	if summary == "" {
		summary = op.Key()
	}
	return pay.PricedOp{
		PayTo:   h.payTo,
		Price:   "$" + op.Price,
		Network: h.network,
		Asset:   h.asset,
		URL:     scheme + "://" + r.Host + r.URL.Path,
		Summary: summary,
	}
}

func (h *Handler) log(method, path, template, outcome string) {
	log.Printf("%s %s %s %s", method, path, template, outcome)
}

func strip(r *http.Request) {
	r.Header.Del("X-Tollgate-Points")
	r.Header.Del(pay.PaymentHeader)
}

func mergeToll(sdkBody []byte, toll any) ([]byte, error) {
	var parsed any
	if err := json.Unmarshal(sdkBody, &parsed); err != nil {
		return json.Marshal(map[string]any{"x402": string(sdkBody), "tollgate": toll})
	}
	if obj, ok := parsed.(map[string]any); ok {
		obj["tollgate"] = toll
		return json.Marshal(obj)
	}
	return json.Marshal(map[string]any{"x402": parsed, "tollgate": toll})
}

func decode32(s string) ([32]byte, error) {
	raw := strings.TrimSpace(s)
	raw = strings.TrimPrefix(raw, "0x")
	raw = strings.TrimPrefix(raw, "0X")
	var out [32]byte
	if len(raw) != 64 {
		return out, errors.New("want 32 bytes")
	}
	b, err := hex.DecodeString(raw)
	if err != nil {
		return out, err
	}
	copy(out[:], b)
	return out, nil
}
