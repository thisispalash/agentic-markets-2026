// Package cli is the tollgate command line.
package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"tollgate/internal/chain"
	"tollgate/internal/config"
	"tollgate/internal/pay"
	"tollgate/internal/proxy"
	"tollgate/internal/spec"
)

const helpText = `tollgate proxies an HTTP API and charges USDC or points per operation.

Usage:
  tollgate init --spec openapi.yaml [--out tollgate.yaml]
  tollgate check --spec openapi.yaml --config tollgate.yaml
  tollgate deploy --spec openapi.yaml [--config tollgate.yaml]
  tollgate pay URL
  tollgate balance --config tollgate.yaml
  tollgate serve --spec openapi.yaml --config tollgate.yaml --upstream http://127.0.0.1:8080 [--listen 127.0.0.1:4020]
`

// Run executes one invocation. args are the arguments after the program name.
func Run(args []string, stdout, stderr io.Writer) int {
	loadEnv()
	if len(args) == 0 {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	switch args[0] {
	case "init":
		return cmdInit(args[1:], stdout, stderr)
	case "check":
		return cmdCheck(args[1:], stdout, stderr)
	case "deploy":
		return cmdDeploy(args[1:], stdout, stderr)
	case "serve":
		return cmdServe(args[1:], stdout, stderr)
	case "pay":
		return cmdPay(args[1:], stdout, stderr)
	case "balance":
		return cmdBalance(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, helpText)
		return 0
	default:
		fmt.Fprint(stderr, helpText)
		return 2
	}
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	flags, err := parseFlags(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprint(stderr, helpText)
		return 2
	}
	specPath, ok := flags["spec"]
	if !ok || extra(flags, "spec", "out") {
		fmt.Fprintln(stderr, "init requires --spec")
		return 1
	}
	out := flags["out"]
	if out == "" {
		out = "tollgate.yaml"
	}
	ops, err := readSpec(specPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	body, err := config.InitYAML(ops)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			fmt.Fprintln(stderr, out)
			return 1
		}
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer f.Close()
	if _, err := f.Write(body); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(stdout, out)
	return 0
}

func cmdCheck(args []string, stdout, stderr io.Writer) int {
	flags, err := parseFlags(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprint(stderr, helpText)
		return 2
	}
	if extra(flags, "spec", "config") || flags["spec"] == "" || flags["config"] == "" {
		fmt.Fprintln(stderr, "check requires --spec and --config")
		return 1
	}
	file, err := load(flags["spec"], flags["config"])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := file.WriteCheck(stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func cmdServe(args []string, stdout, stderr io.Writer) int {
	flags, err := parseFlags(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprint(stderr, helpText)
		return 2
	}
	if extra(flags, "spec", "config", "upstream", "listen") || flags["spec"] == "" || flags["config"] == "" || flags["upstream"] == "" {
		fmt.Fprintln(stderr, "serve requires --spec, --config, and --upstream")
		return 1
	}
	listen := flags["listen"]
	if listen == "" {
		listen = "127.0.0.1:4020"
	}
	upstream, err := parseUpstream(flags["upstream"])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	file, err := load(flags["spec"], flags["config"])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	rpc := os.Getenv("TOLLGATE_RPC")
	facKey := os.Getenv("TOLLGATE_FACILITATOR_KEY")
	clerkKey := os.Getenv("TOLLGATE_CLERK_KEY")
	if !file.Example() && (rpc == "" || facKey == "" || clerkKey == "") {
		fmt.Fprintln(stderr, "TOLLGATE_RPC, TOLLGATE_FACILITATOR_KEY, and TOLLGATE_CLERK_KEY are required when pot is set")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var signer *pay.Signer
	if rpc != "" && facKey != "" {
		signer, err = pay.DialSigner(ctx, rpc, facKey)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if signer.ChainID().Cmp(file.ChainID) != 0 {
			fmt.Fprintln(stderr, "TOLLGATE_RPC chain id does not match network")
			return 1
		}
	} else {
		fmt.Fprintln(stderr, "USDC settlement is off until TOLLGATE_RPC and TOLLGATE_FACILITATOR_KEY are set")
	}
	var ch chain.Chain
	if !file.Example() {
		client, err := chain.Dial(ctx, rpc, clerkKey, common.HexToAddress(file.PayTo), common.HexToAddress(file.Pot), common.HexToAddress(file.Hook), file.ChainID)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		onChain, err := client.ExpirySeconds(ctx)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if onChain != uint64(file.ExpirySeconds) {
			fmt.Fprintf(stderr, "expiry_seconds pot=%d config=%d\n", onChain, file.ExpirySeconds)
			return 1
		}
		if common.HexToAddress(file.Hook) != (common.Address{}) {
			open, err := client.PoolOpen(ctx)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			if open != file.PoolOpen {
				if err := client.SetPoolOpen(ctx, file.PoolOpen); err != nil {
					fmt.Fprintln(stderr, err)
					return 1
				}
			}
		}
		ch = client
	}
	var settler pay.Settler = pay.NewSDK(file.Network, file.Asset, nil)
	if signer != nil {
		settler = pay.NewSDK(file.Network, file.Asset, signer)
	}
	h := proxy.New(proxy.Options{
		Operations: file.Operations,
		Upstream:   upstream,
		Settler:    settler,
		Chain:      ch,
		Burns:      ch,
		Example:    file.Example(),
		Asset:      file.Asset,
		PayTo:      file.PayTo,
		Pot:        file.Pot,
		Network:    file.Network,
		PerUsdc:    file.PointsPerUsdc,
	})
	fmt.Fprintf(stdout, "tollgate listening on %s\n", listen)
	if err := http.ListenAndServe(listen, h); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func load(specPath, configPath string) (*config.File, error) {
	ops, err := readSpec(specPath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	return config.Load(ops, raw)
}

func readSpec(path string) ([]spec.Operation, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return spec.Parse(raw)
}

func parseUpstream(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("upstream: %w", err)
	}
	if u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("upstream must be an absolute http or https URL")
	}
	if u.Path != "" && u.Path != "/" {
		return nil, fmt.Errorf("upstream path %q is not supported", u.Path)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("upstream must not include a query or fragment")
	}
	u.Path = ""
	u.RawPath = ""
	return u, nil
}

func parseFlags(args []string) (map[string]string, error) {
	out := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || !strings.HasPrefix(a, "--") || len(a) == 2 {
			return nil, fmt.Errorf("unexpected %s", a)
		}
		name := strings.TrimPrefix(a, "--")
		if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			return nil, fmt.Errorf("missing value for --%s", name)
		}
		i++
		if _, ok := out[name]; ok {
			return nil, fmt.Errorf("duplicate --%s", name)
		}
		out[name] = args[i]
	}
	return out, nil
}

func extra(flags map[string]string, allow ...string) bool {
	ok := map[string]bool{}
	for _, a := range allow {
		ok[a] = true
	}
	for k := range flags {
		if !ok[k] {
			return true
		}
	}
	return false
}
