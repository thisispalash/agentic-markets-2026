package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tollgate/internal/config"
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
  /items/{item_id}:
    get:
      operationId: item
  /health:
    get:
      operationId: health
`

func TestHelp(t *testing.T) {
	var out, err bytes.Buffer
	if code := Run(nil, &out, &err); code != 0 || !strings.Contains(out.String(), "tollgate init") || err.Len() != 0 {
		t.Fatalf("code %d out %q err %q", code, out.String(), err.String())
	}
	out.Reset()
	err.Reset()
	if code := Run([]string{"nope"}, &out, &err); code != 2 || out.Len() != 0 || !strings.Contains(err.String(), "tollgate check") {
		t.Fatalf("code %d out %q err %q", code, out.String(), err.String())
	}
}

func TestInitRoundTrip(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "openapi.yaml")
	outPath := filepath.Join(dir, "tollgate.yaml")
	if err := os.WriteFile(specPath, []byte(demoSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"init", "--spec", specPath, "--out", outPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("init %d %s", code, stderr.String())
	}
	body, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := spec.Parse([]byte(demoSpec))
	if err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(ops, body)
	if err != nil {
		t.Fatalf("round trip: %v\n%s", err, body)
	}
	for _, op := range file.Operations {
		if op.Atomic.Sign() != 0 || op.RebateBps != 0 || op.AcceptPoints {
			t.Fatalf("init op not free: %+v", op)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"check", "--spec", specPath, "--config", outPath}, &stdout, &stderr); code != 0 || stdout.Len() != 0 {
		t.Fatalf("check %d %q %q", code, stdout.String(), stderr.String())
	}
	before := append([]byte(nil), body...)
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"init", "--spec", specPath, "--out", outPath}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), outPath) {
		t.Fatalf("overwrite %d %q", code, stderr.String())
	}
	after, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("init overwrote the file")
	}
}

func TestCheckPricedAndInvalid(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "openapi.yaml")
	cfgPath := filepath.Join(dir, "tollgate.yaml")
	if err := os.WriteFile(specPath, []byte(demoSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	good := `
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
    rebate_bps: 1000
    accept_points: true
  "GET /health":
    price: "0"
  "GET /items/{item_id}":
    price: "0"
`
	if err := os.WriteFile(cfgPath, []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"check", "--spec", specPath, "--config", cfgPath}, &stdout, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	if stdout.String() != "GET /weather  price=1000000  rebate=100000  mint=10\n" {
		t.Fatalf("%q", stdout.String())
	}

	badRebate := strings.Replace(good, "rebate_bps: 1000", "rebate_bps: 10001", 1)
	if err := os.WriteFile(cfgPath, []byte(badRebate), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"check", "--spec", specPath, "--config", cfgPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("rebate code %d", code)
	}

	missing := strings.Replace(good, `"GET /health":`, `"POST /missing":`, 1)
	if err := os.WriteFile(cfgPath, []byte(missing), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"check", "--spec", specPath, "--config", cfgPath}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "POST /missing") {
		t.Fatalf("missing code %d %s", code, stderr.String())
	}
}

func TestServeRejectsPathAndMissingEnv(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "openapi.yaml")
	cfgPath := filepath.Join(dir, "tollgate.yaml")
	if err := os.WriteFile(specPath, []byte(demoSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := `
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"
pot: "0x0000000000000000000000000000000000000002"
points_per_usdc: 100
expiry: 7d
operations:
  "GET /health":
    price: "0"
`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOLLGATE_CLERK_KEY", "")
	t.Setenv("TOLLGATE_RPC", "")
	var stdout, stderr bytes.Buffer
	args := []string{"serve", "--spec", specPath, "--config", cfgPath, "--upstream", "http://127.0.0.1:9"}
	if code := Run(args, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "TOLLGATE_CLERK_KEY") {
		t.Fatalf("env code %d %s", code, stderr.String())
	}
	zero := strings.Replace(cfg, "0002", "0000", 1)
	if err := os.WriteFile(cfgPath, []byte(zero), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	args = []string{"serve", "--spec", specPath, "--config", cfgPath, "--upstream", "http://127.0.0.1:9/api"}
	if code := Run(args, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "path") {
		t.Fatalf("path code %d %s", code, stderr.String())
	}
}
