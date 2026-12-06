package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"golang.org/x/term"

	"tollgate/internal/chain"
	"tollgate/internal/config"
)

type poolDeployer interface {
	Deploy(ctx context.Context, req chain.DeployRequest) (chain.DeployResult, error)
}

var newDeployer = func(ctx context.Context, rpc, key string) (poolDeployer, error) {
	return chain.DialDeployer(ctx, rpc, key)
}

func cmdDeploy(args []string, stdout, stderr io.Writer) int {
	flags, err := parseFlags(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprint(stderr, helpText)
		return 2
	}
	if extra(flags, "spec", "config", "rpc", "private-key", "token-name", "token-symbol", "expiry-seconds", "rebate-bps", "pool-open", "pool-manager") || flags["spec"] == "" {
		fmt.Fprintln(stderr, "deploy requires --spec")
		return 1
	}
	cfgPath := flags["config"]
	if cfgPath == "" {
		cfgPath = "tollgate.yaml"
	}
	if _, err := os.Stat(cfgPath); err != nil {
		if !os.IsNotExist(err) {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if code := cmdInit([]string{"--spec", flags["spec"], "--out", cfgPath}, stdout, stderr); code != 0 {
			return code
		}
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	file, err := load(flags["spec"], cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	rpc, err := flagOrPrompt(flags, "rpc", raw, "", stdout, stderr, "RPC URL")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	key, err := flagOrPrompt(flags, "private-key", nil, "", stdout, stderr, "Private key hex")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fill := config.DeployFill{}
	name := file.TokenName
	if v, ok := flags["token-name"]; ok {
		name = v
		fill.TokenName = &name
	}
	symbol := file.TokenSymbol
	if v, ok := flags["token-symbol"]; ok {
		symbol = v
		fill.TokenSymbol = &symbol
	} else if !keyPresent(raw, "token_symbol") {
		line, err := prompt(stdout, stderr, "Reward token symbol")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		typedName, typedSymbol := splitToken(line)
		symbol = typedSymbol
		fill.TokenSymbol = &symbol
		if !keyPresent(raw, "token_name") && flags["token-name"] == "" {
			name = typedName
			fill.TokenName = &name
		}
	}
	expiry := uint64(file.ExpirySeconds)
	if v, ok := flags["expiry-seconds"]; ok {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil || n == 0 {
			fmt.Fprintln(stderr, "expiry_seconds must be a positive integer")
			return 1
		}
		expiry = n
		secs := int64(n)
		fill.ExpirySeconds = &secs
	} else if !keyPresent(raw, "expiry_seconds") {
		line, err := prompt(stdout, stderr, "Expiry in seconds")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		n, err := strconv.ParseUint(strings.TrimSpace(line), 10, 64)
		if err != nil || n == 0 {
			fmt.Fprintln(stderr, "expiry_seconds must be a positive integer")
			return 1
		}
		expiry = n
		secs := int64(n)
		fill.ExpirySeconds = &secs
	}
	rebate := file.RebateBps
	if v, ok := flags["rebate-bps"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 10_000 {
			fmt.Fprintln(stderr, "rebate_bps must be an integer from 0 to 10000")
			return 1
		}
		rebate = n
		fill.RebateBps = &rebate
	} else if !keyPresent(raw, "rebate_bps") {
		line, err := prompt(stdout, stderr, "Rebate bps for every endpoint that does not already set one")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		n, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || n < 0 || n > 10_000 {
			fmt.Fprintln(stderr, "rebate_bps must be an integer from 0 to 10000")
			return 1
		}
		rebate = n
		fill.RebateBps = &rebate
	}
	open := file.PoolOpen
	if v, ok := flags["pool-open"]; ok {
		b, err := parseYes(v)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		open = b
		fill.PoolOpen = &open
	} else if !keyPresent(raw, "pool_open") {
		line, err := prompt(stdout, stderr, "Pool open? yes or no")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		b, err := parseYes(line)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		open = b
		fill.PoolOpen = &open
	}
	var manager common.Address
	if v := flags["pool-manager"]; v != "" {
		if !common.IsHexAddress(v) {
			fmt.Fprintln(stderr, "pool manager must be an address")
			return 1
		}
		manager = common.HexToAddress(v)
	}
	ctx := context.Background()
	dep, err := newDeployer(ctx, rpc, key)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	res, err := dep.Deploy(ctx, chain.DeployRequest{
		TokenName:     name,
		TokenSymbol:   symbol,
		ExpirySeconds: expiry,
		PoolOpen:      open,
		PoolManager:   manager,
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fill.Asset = res.Asset.Hex()
	fill.PayTo = res.PayTo.Hex()
	fill.Pot = res.Pot.Hex()
	fill.Hook = res.Hook.Hex()
	fill.Pool = res.Pool.Hex()
	body, err := config.FillDeploy(raw, fill)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := os.WriteFile(cfgPath, body, 0o644); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "asset %s\npay_to %s\npot %s\nhook %s\npool %s\n", fill.Asset, fill.PayTo, fill.Pot, fill.Hook, fill.Pool)
	return 0
}

func flagOrPrompt(flags map[string]string, name string, raw []byte, fileKey string, stdout, stderr io.Writer, label string) (string, error) {
	if v, ok := flags[name]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v), nil
	}
	if fileKey != "" && keyPresent(raw, fileKey) {
		return "", nil
	}
	return prompt(stdout, stderr, label)
}

func keyPresent(raw []byte, key string) bool {
	ok, err := config.HasKey(raw, key)
	return err == nil && ok
}

func prompt(stdout, stderr io.Writer, label string) (string, error) {
	if strings.Contains(strings.ToLower(label), "key") {
		return promptSecret(stderr, label)
	}
	fmt.Fprintln(stdout, label)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && len(strings.TrimSpace(line)) == 0 {
		fmt.Fprintln(stderr, label)
		return "", fmt.Errorf("missing %s", label)
	}
	return strings.TrimSpace(line), nil
}

func promptSecret(stderr io.Writer, label string) (string, error) {
	fmt.Fprintf(stderr, "%s: ", label)
	buf, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf("missing %s", label)
	}
	line := strings.TrimSpace(string(buf))
	if line == "" {
		return "", fmt.Errorf("missing %s", label)
	}
	return line, nil
}

func splitToken(line string) (name, symbol string) {
	line = strings.TrimSpace(line)
	if i := strings.LastIndex(line, " "); i > 0 {
		return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
	}
	return config.DefaultName, line
}

func parseYes(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true", "y":
		return true, nil
	case "no", "false", "n":
		return false, nil
	default:
		return false, fmt.Errorf("pool open must be yes or no")
	}
}
