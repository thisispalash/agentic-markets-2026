package config

import (
	"bytes"
	"strings"
	"testing"

	"tollgate/internal/spec"
)

const demoSpec = `
openapi: 3.0.3
info: {title: demo, version: "1"}
paths:
  /weather:
    get:
      operationId: weather
      summary: Current weather
      x-tollgate-price: "1"
      x-tollgate-rebate-bps: 1000
      x-tollgate-points: true
  /items/{item_id}:
    get:
      operationId: item
  /health:
    get:
      operationId: health
`

func loadDemo(t *testing.T, opsYAML string) *File {
	t.Helper()
	ops, err := spec.Parse([]byte(demoSpec))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"
pot: "0x0000000000000000000000000000000000000000"
points_per_usdc: 100
expiry: 7d
operations:
` + opsYAML)
	f, err := Load(ops, raw)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestWeatherMintLine(t *testing.T) {
	f := loadDemo(t, `
  "GET /weather":
    price: "1"
    rebate_bps: 1000
    accept_points: true
  "GET /health":
    price: "0"
`)
	if !f.Example() {
		t.Fatal("zero pot")
	}
	var weather, health, item *Operation
	for i := range f.Operations {
		op := &f.Operations[i]
		switch op.Path {
		case "/weather":
			weather = op
		case "/health":
			health = op
		case "/items/{item_id}":
			item = op
		}
	}
	if weather == nil || weather.Atomic.Cmp(weather.Mint) == 0 {
		t.Fatal("weather")
	}
	if weather.Mint.Int64() != 10 || weather.Rebate.Int64() != 100_000 || weather.Fee.Int64() != 900_000 {
		t.Fatalf("mint %s rebate %s fee %s", weather.Mint, weather.Rebate, weather.Fee)
	}
	if !weather.AcceptPoints {
		t.Fatal("accept")
	}
	if health == nil || health.Atomic.Sign() != 0 {
		t.Fatal("health should be free")
	}
	if item == nil || item.Path != "/items/{item_id}" || item.Atomic.Sign() != 0 {
		t.Fatal("missing spec op should be free")
	}
	var buf bytes.Buffer
	if err := f.WriteCheck(&buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "GET /weather  price=1000000  rebate=100000  mint=10\n" {
		t.Fatalf("check output %q", buf.String())
	}
}

func TestExtensionAndYamlOverride(t *testing.T) {
	priced := loadDemo(t, `
  "GET /weather":
    rebate_bps: 1000
    accept_points: true
`)
	var weather *Operation
	for i := range priced.Operations {
		if priced.Operations[i].Path == "/weather" {
			weather = &priced.Operations[i]
		}
	}
	if weather.Price != "1" || weather.Atomic.Int64() != 1_000_000 {
		t.Fatalf("extension price %+v", weather)
	}
	free := loadDemo(t, `
  "GET /weather":
    price: "0"
`)
	for _, op := range free.Operations {
		if op.Path == "/weather" && op.Atomic.Sign() != 0 {
			t.Fatalf("yaml zero stayed priced: %s", op.Atomic)
		}
	}
}

func TestRejectsBadConfig(t *testing.T) {
	ops, err := spec.Parse([]byte(demoSpec))
	if err != nil {
		t.Fatal(err)
	}
	cases := []string{
		`
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"
pot: "0x0000000000000000000000000000000000000000"
points_per_usdc: 100
expiry: 7d
operations:
  "GET /weather":
    price: "1"
    rebate_bps: 10001
`,
		`
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"
pot: "0x0000000000000000000000000000000000000000"
points_per_usdc: 100
expiry: 7d
operations:
  "POST /missing":
    price: "1"
`,
		`
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"
pot: "0x0000000000000000000000000000000000000000"
points_per_usdc: 0
expiry: 7d
operations: {}
`,
		`
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"
pot: "0x0000000000000000000000000000000000000000"
points_per_usdc: 100
expiry: 7d
operations:
  "GET /weather":
    price: "$1"
`,
	}
	for i, raw := range cases {
		if _, err := Load(ops, []byte(raw)); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
}

func TestAmbiguousTemplatesFail(t *testing.T) {
	ops, err := spec.Parse([]byte(`
paths:
  /items/{id}:
    get:
      operationId: a
  /items/{name}:
    get:
      operationId: b
`))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"
pot: "0x0000000000000000000000000000000000000000"
points_per_usdc: 100
expiry: 7d
operations:
  "GET /items/{id}":
    price: "0"
  "GET /items/{name}":
    price: "0"
`)
	_, err = Load(ops, raw)
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
}

func TestParseAtomic(t *testing.T) {
	cases := map[string]int64{"0": 0, "1": 1_000_000, "0.1": 100_000, "0.000001": 1}
	for in, want := range cases {
		got, err := ParseAtomic(in)
		if err != nil || got.Int64() != want {
			t.Fatalf("%s -> %v %v", in, got, err)
		}
	}
}

func TestExampleConfig(t *testing.T) {
	ops, err := spec.Parse(mustRead(t, "../../examples/weather/openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Load(ops, mustRead(t, "../../examples/weather/tollgate.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.WriteCheck(&buf); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "GET /weather  price=1000000  rebate=100000  mint=10\n") {
		t.Fatalf("%s", text)
	}
	if !strings.Contains(text, "GET /items/{id}  price=1000000  rebate=0  mint=0\n") {
		t.Fatalf("%s", text)
	}
	if strings.Contains(text, "/health") {
		t.Fatalf("health priced: %s", text)
	}
}
