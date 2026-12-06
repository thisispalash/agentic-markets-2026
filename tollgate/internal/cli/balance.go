package cli

import (
	"context"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"gopkg.in/yaml.v3"
)

func cmdBalance(args []string, stdout, stderr io.Writer) int {
	flags, err := parseFlags(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	cfgPath := flags["config"]
	if cfgPath == "" {
		fmt.Fprintln(stderr, "balance requires --config")
		return 2
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var doc struct {
		Asset string `yaml:"asset"`
		Pot   string `yaml:"pot"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil || !common.IsHexAddress(doc.Pot) || !common.IsHexAddress(doc.Asset) {
		fmt.Fprintln(stderr, "config needs pot and asset addresses")
		return 1
	}
	key := os.Getenv("TOLLGATE_CLERK_KEY")
	if key == "" {
		key, err = promptSecret(stderr, "Private key")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	hexKey := strings.TrimPrefix(strings.TrimSpace(key), "0x")
	priv, err := crypto.HexToECDSA(hexKey)
	if err != nil {
		fmt.Fprintln(stderr, "invalid private key")
		return 1
	}
	who := crypto.PubkeyToAddress(priv.PublicKey)
	rpc := os.Getenv("TOLLGATE_RPC")
	if rpc == "" {
		rpc = "https://ethereum-sepolia-rpc.publicnode.com"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	eth, err := ethclient.DialContext(ctx, rpc)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer eth.Close()
	pot := common.HexToAddress(doc.Pot)
	usdc := common.HexToAddress(doc.Asset)
	viewABI, err := abi.JSON(strings.NewReader(`[
	  {"type":"function","name":"livePoints","stateMutability":"view","inputs":[{"name":"payer","type":"address"}],"outputs":[{"type":"uint256"}]},
	  {"type":"function","name":"pointsAlive","stateMutability":"view","inputs":[],"outputs":[{"type":"uint256"}]},
	  {"type":"function","name":"usdcHeld","stateMutability":"view","inputs":[],"outputs":[{"type":"uint256"}]},
	  {"type":"function","name":"quote","stateMutability":"view","inputs":[{"name":"usdcValue","type":"uint256"}],"outputs":[{"type":"uint256"}]},
	  {"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"name":"account","type":"address"}],"outputs":[{"type":"uint256"}]}
	]`))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	call := func(to common.Address, method string, args ...any) ([]byte, error) {
		data, err := viewABI.Pack(method, args...)
		if err != nil {
			return nil, err
		}
		return eth.CallContract(ctx, ethereum.CallMsg{To: &to, Data: data}, nil)
	}
	unpack := func(method string, out []byte) *big.Int {
		vals, err := viewABI.Unpack(method, out)
		if err != nil || len(vals) == 0 {
			return big.NewInt(0)
		}
		n, _ := vals[0].(*big.Int)
		if n == nil {
			return big.NewInt(0)
		}
		return n
	}
	ethBal, err := eth.BalanceAt(ctx, who, nil)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	usdcRaw, err := call(usdc, "balanceOf", who)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	liveRaw, err := call(pot, "livePoints", who)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	aliveRaw, _ := call(pot, "pointsAlive")
	heldRaw, _ := call(pot, "usdcHeld")
	quoteRaw, quoteErr := call(pot, "quote", big.NewInt(1_000_000))
	head, err := eth.HeaderByNumber(ctx, nil)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	from := new(big.Int).Sub(head.Number, big.NewInt(50000))
	if from.Sign() < 0 {
		from = big.NewInt(0)
	}
	minted := crypto.Keccak256Hash([]byte("Minted(bytes32,address,uint256,uint64)"))
	logs, err := eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: from,
		Addresses: []common.Address{pot},
		Topics:    [][]common.Hash{{minted}, nil, {common.BytesToHash(who.Bytes())}},
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	now := time.Now()
	fmt.Fprintf(stdout, "address     %s\n", who.Hex())
	fmt.Fprintf(stdout, "eth         %s\n", formatEther(ethBal))
	fmt.Fprintf(stdout, "usdc        %s\n", formatUSDC(unpack("balanceOf", usdcRaw)))
	fmt.Fprintf(stdout, "live points %s\n", unpack("livePoints", liveRaw))
	fmt.Fprintf(stdout, "pot points  %s\n", unpack("pointsAlive", aliveRaw))
	fmt.Fprintf(stdout, "pot usdc    %s\n", formatUSDC(unpack("usdcHeld", heldRaw)))
	if quoteErr != nil {
		fmt.Fprintln(stdout, "points per $1  unavailable")
	} else {
		fmt.Fprintf(stdout, "points per $1  %s\n", unpack("quote", quoteRaw))
	}
	if len(logs) == 0 {
		fmt.Fprintln(stdout, "lots        none in the last 50k blocks")
		return 0
	}
	fmt.Fprintln(stdout, "lots")
	for _, lg := range logs {
		if len(lg.Data) < 64 {
			continue
		}
		points := new(big.Int).SetBytes(lg.Data[:32])
		expires := new(big.Int).SetBytes(lg.Data[32:64]).Int64()
		when := time.Unix(expires, 0)
		state := "live"
		if !when.After(now) {
			state = "expired"
		}
		fmt.Fprintf(stdout, "  %s points  %s  %s\n", points, when.Format(time.RFC3339), state)
	}
	return 0
}

func formatUSDC(n *big.Int) string {
	if n == nil {
		return "0"
	}
	whole := new(big.Int).Div(n, big.NewInt(1_000_000))
	frac := new(big.Int).Mod(n, big.NewInt(1_000_000))
	return fmt.Sprintf("%s.%06d", whole, frac.Int64())
}

func formatEther(wei *big.Int) string {
	if wei == nil {
		return "0"
	}
	whole := new(big.Int).Div(wei, big.NewInt(1e18))
	return whole.String() + " ETH"
}
