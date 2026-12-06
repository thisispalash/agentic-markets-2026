// Package config loads tollgate.yaml and merges it with an OpenAPI spec.
package config

import (
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"tollgate/internal/match"
	"tollgate/internal/rate"
	"tollgate/internal/spec"
)

const (
	DefaultProvider = "acme"
	// Ethereum Sepolia. DefaultAsset is Circle USDC on that chain.
	DefaultNetwork = "eip155:11155111"
	DefaultAsset   = "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238"
	DefaultPayTo   = "0x0000000000000000000000000000000000000001"
	DefaultPot     = "0x0000000000000000000000000000000000000000"
	DefaultHook    = "0x0000000000000000000000000000000000000000"
	DefaultPoints  = 100
	DefaultExpiry  = "7d"
	DefaultExpiryS = 604800
	DefaultName    = "Reward Points"
	DefaultSymbol  = "RPTS"
)

var (
	networkRe = regexp.MustCompile(`^eip155:([1-9][0-9]*|0)$`)
	addrRe    = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
	priceRe   = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,6})?$`)
	expiryRe  = regexp.MustCompile(`^[1-9][0-9]*[smhd]$`)
	zeroAddr  = "0x0000000000000000000000000000000000000000"
)

// Operation is one priced or free route after yaml and extensions merge.
type Operation struct {
	Method       string
	Path         string
	Summary      string
	Price        string
	Atomic       *big.Int
	RebateBps    int
	Fee          *big.Int
	Rebate       *big.Int
	Mint         *big.Int
	AcceptPoints bool
	Slug         string
}

// Key is the yaml operation key.
func (o Operation) Key() string {
	return o.Method + " " + o.Path
}

// File is a validated tollgate config merged with its spec.
type File struct {
	Provider      string
	Network       string
	ChainID       *big.Int
	Asset         string
	PayTo         string
	Pot           string
	Hook          string
	Pool          string
	PointsPerUsdc int64
	Expiry        time.Duration
	ExpirySeconds int64
	TokenName     string
	TokenSymbol   string
	PoolOpen      bool
	RebateBps     int
	Operations    []Operation
}

// Example is true when pot is the zero address.
func (f *File) Example() bool {
	return strings.EqualFold(f.Pot, zeroAddr)
}

// Load merges spec operations with config YAML. Yaml wins when both set a field.
func Load(ops []spec.Operation, raw []byte) (*File, error) {
	doc, err := parseYAML(raw)
	if err != nil {
		return nil, err
	}
	yamlOps, err := doc.operations()
	if err != nil {
		return nil, err
	}
	f := &File{
		Provider:      doc.provider,
		Network:       doc.network,
		Asset:         doc.asset,
		PayTo:         doc.payTo,
		Pot:           doc.pot,
		Hook:          doc.hook,
		Pool:          doc.pool,
		PointsPerUsdc: doc.points,
		Expiry:        doc.expiry,
		ExpirySeconds: doc.expirySeconds,
		TokenName:     doc.tokenName,
		TokenSymbol:   doc.tokenSymbol,
		PoolOpen:      doc.poolOpen,
		RebateBps:     doc.rebate,
	}
	if err := f.validateTop(); err != nil {
		return nil, err
	}
	per := big.NewInt(f.PointsPerUsdc)
	for _, sp := range ops {
		key := sp.Method + " " + sp.Path
		price := "0"
		rebateBps := 0
		accept := false
		slug := ""
		if sp.ExtPrice != nil {
			price = *sp.ExtPrice
		}
		if sp.ExtRebate != nil {
			rebateBps = *sp.ExtRebate
		}
		if doc.hasRebate {
			rebateBps = doc.rebate
		}
		if sp.ExtPoints != nil {
			accept = *sp.ExtPoints
		}
		if y, ok := yamlOps[key]; ok {
			if y.hasPrice {
				price = y.price
			}
			if y.hasRebate {
				rebateBps = y.rebate
			}
			if y.hasPoints {
				accept = y.points
			}
			slug = y.slug
			delete(yamlOps, key)
		}
		atomic, err := ParseAtomic(price)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		if rebateBps < 0 || rebateBps > 10_000 {
			return nil, fmt.Errorf("%s: rebate_bps %d is outside 0..10000", key, rebateBps)
		}
		fee, rebate := rate.Split(atomic, int64(rebateBps))
		f.Operations = append(f.Operations, Operation{
			Method:       sp.Method,
			Path:         sp.Path,
			Summary:      sp.Summary,
			Price:        price,
			Atomic:       atomic,
			RebateBps:    rebateBps,
			Fee:          fee,
			Rebate:       rebate,
			Mint:         rate.MintSize(rebate, per),
			AcceptPoints: accept,
			Slug:         slug,
		})
	}
	if len(yamlOps) > 0 {
		extra := ""
		for k := range yamlOps {
			extra = k
			break
		}
		return nil, fmt.Errorf("yaml operation %s is not in the spec", extra)
	}
	tmpls := make([]match.Template, len(f.Operations))
	for i, op := range f.Operations {
		tmpls[i] = match.Compile(op.Method, op.Path)
	}
	if err := match.Ambiguous(tmpls); err != nil {
		return nil, err
	}
	return f, nil
}

// WriteCheck prints one line per operation whose atomic price is above zero.
func (f *File) WriteCheck(w io.Writer) error {
	if _, err := fmt.Fprintf(w, "expiry_seconds=%d pool_open=%t\n", f.ExpirySeconds, f.PoolOpen); err != nil {
		return err
	}
	for _, op := range f.Operations {
		if op.Atomic.Sign() == 0 {
			continue
		}
		if _, err := fmt.Fprintf(w, "%s %s  price=%s  rebate_bps=%d  rebate=%s  mint=%s\n", op.Method, op.Path, op.Atomic, op.RebateBps, op.Rebate, op.Mint); err != nil {
			return err
		}
	}
	return nil
}

// InitYAML writes a config with every operation free.
func InitYAML(ops []spec.Operation) ([]byte, error) {
	slugs := spec.AssignSlugs(ops)
	opsNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i, op := range ops {
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: op.Method + " " + op.Path, Style: yaml.DoubleQuotedStyle}
		body := mapping(
			"price", strNode("0"),
			"rebate_bps", intNode(0),
			"accept_points", boolNode(false),
			"slug", strNode(slugs[i]),
		)
		opsNode.Content = append(opsNode.Content, key, body)
	}
	root := mapping(
		"provider", strNode(DefaultProvider),
		"network", strNode(DefaultNetwork),
		"asset", strNode(DefaultAsset),
		"pay_to", strNode(DefaultPayTo),
		"pot", strNode(DefaultPot),
		"points_per_usdc", intNode(DefaultPoints),
		"expiry", strNode(DefaultExpiry),
		"expiry_seconds", intNode(DefaultExpiryS),
		"token_name", strNode(DefaultName),
		"token_symbol", strNode(DefaultSymbol),
		"pool_open", boolNode(false),
		"rebate_bps", intNode(0),
		"hook", strNode(DefaultHook),
		"operations", opsNode,
	)
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
	return yaml.Marshal(doc)
}

// ParseAtomic converts a decimal price string into 6-decimal atomic units.
func ParseAtomic(s string) (*big.Int, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "$") {
		return nil, fmt.Errorf("price %q must not include $", s)
	}
	if !priceRe.MatchString(s) {
		return nil, fmt.Errorf("price %q is not a non-negative decimal with at most 6 fractional digits", s)
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac = (frac + "000000")[:6]
	w, ok := new(big.Int).SetString(whole+frac, 10)
	if !ok {
		return nil, fmt.Errorf("price %q", s)
	}
	return w, nil
}

func (f *File) validateTop() error {
	if strings.TrimSpace(f.Provider) == "" {
		return fmt.Errorf("provider is required")
	}
	m := networkRe.FindStringSubmatch(f.Network)
	if m == nil {
		return fmt.Errorf("network %q must look like eip155:<chainId>", f.Network)
	}
	id, ok := new(big.Int).SetString(m[1], 10)
	if !ok {
		return fmt.Errorf("network %q has a bad chain id", f.Network)
	}
	f.ChainID = id
	var err error
	if f.Asset, err = parseAddr("asset", f.Asset); err != nil {
		return err
	}
	if f.PayTo, err = parseAddr("pay_to", f.PayTo); err != nil {
		return err
	}
	if f.Pot, err = parseAddr("pot", f.Pot); err != nil {
		return err
	}
	if f.Hook, err = parseAddr("hook", f.Hook); err != nil {
		return err
	}
	if f.Pool != "" {
		if _, err = parseHex("pool", f.Pool, 20, 32); err != nil {
			return err
		}
	}
	if f.PointsPerUsdc <= 0 {
		return fmt.Errorf("points_per_usdc must be a positive integer")
	}
	return nil
}

func parseAddr(name, s string) (string, error) {
	if !addrRe.MatchString(s) {
		return "", fmt.Errorf("%s must be 0x and 40 hex digits", name)
	}
	return s, nil
}

func parseHex(name, s string, sizes ...int) (string, error) {
	raw, ok := strings.CutPrefix(s, "0x")
	if !ok || len(raw) == 0 || len(raw)%2 != 0 {
		return "", fmt.Errorf("%s must be 0x hex", name)
	}
	if _, err := hex.DecodeString(raw); err != nil {
		return "", fmt.Errorf("%s must be 0x hex", name)
	}
	for _, n := range sizes {
		if len(raw) == n*2 {
			return s, nil
		}
	}
	return "", fmt.Errorf("%s has a bad length", name)
}

// DeployFill is what tollgate deploy writes into an existing config.
// A nil pointer leaves that key untouched. Addresses are always written.
type DeployFill struct {
	Asset         string
	PayTo         string
	Pot           string
	Hook          string
	Pool          string
	TokenName     *string
	TokenSymbol   *string
	ExpirySeconds *int64
	RebateBps     *int
	PoolOpen      *bool
}

// FillDeploy writes addresses and any non-nil choices. Operation prices and
// per-endpoint rebate_bps are not touched.
func FillDeploy(raw []byte, fill DeployFill) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config: document must be a mapping")
	}
	root := doc.Content[0]
	put(root, "asset", strNode(fill.Asset))
	put(root, "pay_to", strNode(fill.PayTo))
	put(root, "pot", strNode(fill.Pot))
	put(root, "hook", strNode(fill.Hook))
	put(root, "pool", strNode(fill.Pool))
	if fill.TokenName != nil {
		put(root, "token_name", strNode(*fill.TokenName))
	}
	if fill.TokenSymbol != nil {
		put(root, "token_symbol", strNode(*fill.TokenSymbol))
	}
	if fill.ExpirySeconds != nil {
		put(root, "expiry_seconds", intNode(int(*fill.ExpirySeconds)))
	}
	if fill.RebateBps != nil {
		put(root, "rebate_bps", intNode(*fill.RebateBps))
	}
	if fill.PoolOpen != nil {
		put(root, "pool_open", boolNode(*fill.PoolOpen))
	}
	return yaml.Marshal(&doc)
}

// HasKey reports whether the top-level yaml mapping contains key.
func HasKey(raw []byte, key string) (bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return false, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return false, fmt.Errorf("config: document must be a mapping")
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			return true, nil
		}
	}
	return false, nil
}

func put(root *yaml.Node, key string, val *yaml.Node) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content[i+1] = val
			return
		}
	}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, val)
}

type parsed struct {
	provider      string
	network       string
	asset         string
	payTo         string
	pot           string
	hook          string
	pool          string
	points        int64
	expiry        time.Duration
	expirySeconds int64
	hasExpiry     bool
	hasExpirySecs bool
	tokenName     string
	tokenSymbol   string
	poolOpen      bool
	rebate        int
	hasRebate     bool
	ops           *yaml.Node
}

type rawOp struct {
	hasPrice  bool
	price     string
	hasRebate bool
	rebate    int
	hasPoints bool
	points    bool
	slug      string
}

func parseYAML(raw []byte) (*parsed, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config: document must be a mapping")
	}
	root := doc.Content[0]
	p := &parsed{}
	seen := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i].Value
		v := root.Content[i+1]
		if seen[k] {
			return nil, fmt.Errorf("config: duplicate %s", k)
		}
		seen[k] = true
		switch k {
		case "provider":
			p.provider = v.Value
		case "network":
			p.network = v.Value
		case "asset":
			p.asset = v.Value
		case "facilitator":
			return nil, fmt.Errorf("config: tollgate settles USDC itself; remove facilitator")
		case "pay_to":
			p.payTo = v.Value
		case "pot":
			p.pot = v.Value
		case "hook":
			p.hook = v.Value
		case "pool":
			p.pool = v.Value
		case "points_per_usdc":
			n, err := strconv.ParseInt(v.Value, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("points_per_usdc: %w", err)
			}
			p.points = n
		case "expiry":
			d, err := parseExpiry(v.Value)
			if err != nil {
				return nil, err
			}
			p.hasExpiry = true
			p.expiry = d
		case "expiry_seconds":
			n, err := strconv.ParseInt(v.Value, 10, 64)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("expiry_seconds must be a positive integer")
			}
			p.hasExpirySecs = true
			p.expirySeconds = n
		case "token_name":
			p.tokenName = v.Value
		case "token_symbol":
			p.tokenSymbol = v.Value
		case "pool_open":
			b, err := strconv.ParseBool(v.Value)
			if err != nil {
				return nil, fmt.Errorf("pool_open: %w", err)
			}
			p.poolOpen = b
		case "rebate_bps":
			n, err := strconv.Atoi(v.Value)
			if err != nil || n < 0 || n > 10_000 {
				return nil, fmt.Errorf("rebate_bps must be an integer from 0 to 10000")
			}
			p.hasRebate = true
			p.rebate = n
		case "operations":
			p.ops = v
		default:
			return nil, fmt.Errorf("config: unknown field %s", k)
		}
	}
	for _, req := range []string{"provider", "network", "asset", "pay_to", "pot", "points_per_usdc", "operations"} {
		if !seen[req] {
			return nil, fmt.Errorf("config: missing %s", req)
		}
	}
	if !p.hasExpiry && !p.hasExpirySecs {
		return nil, fmt.Errorf("config: missing expiry")
	}
	if p.hasExpirySecs {
		p.expiry = time.Duration(p.expirySeconds) * time.Second
	} else {
		p.expirySeconds = int64(p.expiry / time.Second)
	}
	if p.tokenName == "" {
		p.tokenName = DefaultName
	}
	if p.tokenSymbol == "" {
		p.tokenSymbol = DefaultSymbol
	}
	if p.hook == "" {
		p.hook = zeroAddr
	}
	return p, nil
}

func (p *parsed) operations() (map[string]rawOp, error) {
	out := map[string]rawOp{}
	if p.ops.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("operations must be a mapping")
	}
	if p.ops.Content == nil {
		return out, nil
	}
	for i := 0; i+1 < len(p.ops.Content); i += 2 {
		key := p.ops.Content[i].Value
		method, path, err := splitKey(key)
		if err != nil {
			return nil, err
		}
		norm := method + " " + path
		if _, ok := out[norm]; ok {
			return nil, fmt.Errorf("duplicate operation %s", norm)
		}
		op, err := decodeOp(p.ops.Content[i+1])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", norm, err)
		}
		out[norm] = op
	}
	return out, nil
}

func splitKey(key string) (string, string, error) {
	method, path, ok := strings.Cut(key, " ")
	if !ok || strings.Contains(path, " ") || !strings.HasPrefix(path, "/") || !knownMethod(method) {
		return "", "", fmt.Errorf("operation key %q must be METHOD /path", key)
	}
	return method, path, nil
}

func knownMethod(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func decodeOp(n *yaml.Node) (rawOp, error) {
	var op rawOp
	if n.Kind != yaml.MappingNode {
		return op, fmt.Errorf("operation must be a mapping")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i].Value
		v := n.Content[i+1]
		switch k {
		case "price":
			op.hasPrice = true
			op.price = v.Value
		case "rebate_bps":
			n, err := strconv.Atoi(v.Value)
			if err != nil {
				return op, fmt.Errorf("rebate_bps: %w", err)
			}
			op.hasRebate = true
			op.rebate = n
		case "accept_points":
			b, err := strconv.ParseBool(v.Value)
			if err != nil {
				return op, fmt.Errorf("accept_points: %w", err)
			}
			op.hasPoints = true
			op.points = b
		case "slug":
			op.slug = v.Value
		default:
			return op, fmt.Errorf("unknown field %s", k)
		}
	}
	return op, nil
}

func parseExpiry(s string) (time.Duration, error) {
	if !expiryRe.MatchString(s) {
		return 0, fmt.Errorf("expiry %q must be a positive integer plus s, m, h, or d", s)
	}
	n, err := strconv.ParseInt(s[:len(s)-1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("expiry: %w", err)
	}
	switch s[len(s)-1] {
	case 's':
		return time.Duration(n) * time.Second, nil
	case 'm':
		return time.Duration(n) * time.Minute, nil
	case 'h':
		return time.Duration(n) * time.Hour, nil
	case 'd':
		return time.Duration(n) * 24 * time.Hour, nil
	default:
		return 0, fmt.Errorf("expiry %q", s)
	}
}

func mapping(pairs ...any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i < len(pairs); i += 2 {
		n.Content = append(n.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: pairs[i].(string)},
			pairs[i+1].(*yaml.Node),
		)
	}
	return n
}

func strNode(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s, Style: yaml.DoubleQuotedStyle}
}

func intNode(n int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(n)}
}

func boolNode(b bool) *yaml.Node {
	v := "false"
	if b {
		v = "true"
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: v}
}
