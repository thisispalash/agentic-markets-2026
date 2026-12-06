package chain

import (
	"context"
	"crypto/ecdsa"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

//go:embed bytecode/*.bin
var bins embed.FS

const (
	hookMask  = uint64((1 << 14) - 1)
	hookFlags = uint64((1 << 13) | (1 << 11) | (1 << 10) | (1 << 9) | (1 << 8) | (1 << 7) | (1 << 6))
)

var (
	sepoliaChain       = big.NewInt(11155111)
	mainnetChain       = big.NewInt(1)
	circleUSDC         = common.HexToAddress("0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238")
	sepoliaPoolManager = common.HexToAddress("0xE03A1074c86CFeDd5C142C4F04F1a1536e203543")
	pointsPerUsdc      = big.NewInt(100)
	emptyPointUsdc     = big.NewInt(10000)
	onePoint           = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
)

// DeployRequest is the developer's choices. The key that dials is the provider,
// the clerk, and the account that pays gas. The key is not stored.
type DeployRequest struct {
	TokenName     string
	TokenSymbol   string
	ExpirySeconds uint64
	PoolOpen      bool
	PoolManager   common.Address
}

// DeployResult is the five values written into tollgate.yaml.
type DeployResult struct {
	Asset common.Address
	PayTo common.Address
	Pot   common.Address
	Hook  common.Address
	Pool  common.Hash
}

// Deployer sends the creation transactions with go-ethereum. It does not shell out.
type Deployer struct {
	eth     *ethclient.Client
	key     *ecdsa.PrivateKey
	from    common.Address
	chainID *big.Int
	calls   abi.ABI
}

// DialDeployer connects to rpc and loads the key.
func DialDeployer(ctx context.Context, rpc, keyHex string) (*Deployer, error) {
	hexKey := strings.TrimPrefix(strings.TrimSpace(keyHex), "0x")
	key, err := crypto.HexToECDSA(hexKey)
	if err != nil {
		return nil, errors.New("invalid private key")
	}
	eth, err := ethclient.DialContext(ctx, rpc)
	if err != nil {
		return nil, err
	}
	parsed, err := abi.JSON(strings.NewReader(deployABI))
	if err != nil {
		return nil, err
	}
	id, err := eth.ChainID(ctx)
	if err != nil {
		return nil, err
	}
	return &Deployer{
		eth: eth, key: key, from: crypto.PubkeyToAddress(key.PublicKey), chainID: id, calls: parsed,
	}, nil
}

// PlanChain picks USDC and the pool manager. Chain id 1 is refused.
// Sepolia uses Circle USDC and the Uniswap v4 PoolManager. Any other chain
// deploys TestUSDC and requires --pool-manager.
func PlanChain(id *big.Int, override common.Address) (usdc common.Address, deployTest bool, manager common.Address, err error) {
	if id == nil || id.Cmp(mainnetChain) == 0 {
		return common.Address{}, false, common.Address{}, errors.New("refusing chain id 1")
	}
	if id.Cmp(sepoliaChain) == 0 {
		usdc = circleUSDC
		manager = sepoliaPoolManager
	} else {
		deployTest = true
	}
	if override != (common.Address{}) {
		manager = override
	}
	if manager == (common.Address{}) {
		return usdc, deployTest, manager, errors.New("pool manager is required on this chain")
	}
	return usdc, deployTest, manager, nil
}

// Deploy creates the pot, the hook, and the pool, then wires them.
func (d *Deployer) Deploy(ctx context.Context, req DeployRequest) (DeployResult, error) {
	if req.TokenName == "" {
		req.TokenName = "Reward Points"
	}
	if req.TokenSymbol == "" {
		req.TokenSymbol = "RPTS"
	}
	if req.ExpirySeconds == 0 {
		return DeployResult{}, errors.New("expiry_seconds must be positive")
	}
	usdc, deployTest, manager, err := PlanChain(d.chainID, req.PoolManager)
	if err != nil {
		return DeployResult{}, err
	}
	nonce, err := d.eth.PendingNonceAt(ctx, d.from)
	if err != nil {
		return DeployResult{}, err
	}
	if deployTest {
		addr, err := d.create(ctx, &nonce, mustBytes("TestUSDC.bin"), nil)
		if err != nil {
			return DeployResult{}, err
		}
		usdc = addr
	}
	pointsArgs, err := ctorPack("address", "string", "string")(d.from, req.TokenName, req.TokenSymbol)
	if err != nil {
		return DeployResult{}, err
	}
	points, err := d.create(ctx, &nonce, mustBytes("PointsToken.bin"), pointsArgs)
	if err != nil {
		return DeployResult{}, err
	}
	splitArgs, err := ctorPack("address", "address", "address")(usdc, d.from, d.from)
	if err != nil {
		return DeployResult{}, err
	}
	splitter, err := d.create(ctx, &nonce, mustBytes("Splitter.bin"), splitArgs)
	if err != nil {
		return DeployResult{}, err
	}
	potArgs, err := ctorPack("address", "address", "address", "address", "address", "uint256", "uint64")(
		usdc, points, splitter, d.from, d.from, pointsPerUsdc, req.ExpirySeconds,
	)
	if err != nil {
		return DeployResult{}, err
	}
	pot, err := d.create(ctx, &nonce, mustBytes("Pot.bin"), potArgs)
	if err != nil {
		return DeployResult{}, err
	}
	if err := d.transact(ctx, &nonce, &splitter, mustPack(d.calls, "setPot", pot)); err != nil {
		return DeployResult{}, fmt.Errorf("splitter.setPot: %w", err)
	}
	if err := d.transact(ctx, &nonce, &points, mustPack(d.calls, "setPot", pot)); err != nil {
		return DeployResult{}, fmt.Errorf("points.setPot: %w", err)
	}

	factory := crypto.CreateAddress(d.from, nonce)
	hookArgs, err := ctorPack("address", "address", "address", "address")(manager, pot, points, d.from)
	if err != nil {
		return DeployResult{}, err
	}
	hookInit := append(mustBytes("RewardHook.bin"), hookArgs...)
	hook, salt, err := mineHook(factory, crypto.Keccak256Hash(hookInit), hookFlags)
	if err != nil {
		return DeployResult{}, err
	}
	gotFactory, err := d.create(ctx, &nonce, mustBytes("Create2.bin"), nil)
	if err != nil {
		return DeployResult{}, err
	}
	if gotFactory != factory {
		return DeployResult{}, fmt.Errorf("create2 factory %s, predicted %s", gotFactory.Hex(), factory.Hex())
	}
	deployData, err := d.calls.Pack("deploy", salt, hookInit)
	if err != nil {
		return DeployResult{}, err
	}
	if err := d.transact(ctx, &nonce, &factory, deployData); err != nil {
		return DeployResult{}, fmt.Errorf("hook: %w", err)
	}
	code, err := d.eth.CodeAt(ctx, hook, nil)
	if err != nil {
		return DeployResult{}, err
	}
	if len(code) == 0 {
		return DeployResult{}, fmt.Errorf("hook %s has no code", hook.Hex())
	}

	sqrt := floorSqrt(points, usdc)
	initData, err := packInitialize(points, usdc, hook, sqrt)
	if err != nil {
		return DeployResult{}, err
	}
	if err := d.transact(ctx, &nonce, &manager, initData); err != nil {
		return DeployResult{}, fmt.Errorf("initialize: %w", err)
	}
	if err := d.transact(ctx, &nonce, &pot, mustPack(d.calls, "setHook", hook)); err != nil {
		return DeployResult{}, fmt.Errorf("setHook: %w", err)
	}
	if err := d.transact(ctx, &nonce, &points, mustPack(d.calls, "setResale", true, hook, manager)); err != nil {
		return DeployResult{}, fmt.Errorf("setResale: %w", err)
	}
	if err := d.transact(ctx, &nonce, &hook, mustPack(d.calls, "setClerk", d.from)); err != nil {
		return DeployResult{}, fmt.Errorf("setClerk: %w", err)
	}
	if err := d.transact(ctx, &nonce, &hook, mustPack(d.calls, "setPoolOpen", req.PoolOpen)); err != nil {
		return DeployResult{}, fmt.Errorf("setPoolOpen: %w", err)
	}
	return DeployResult{
		Asset: usdc,
		PayTo: splitter,
		Pot:   pot,
		Hook:  hook,
		Pool:  poolID(points, usdc, hook),
	}, nil
}

func floorSqrt(points, usdc common.Address) *big.Int {
	if points.Cmp(usdc) < 0 {
		return sqrtPriceX96(emptyPointUsdc, onePoint)
	}
	return sqrtPriceX96(onePoint, emptyPointUsdc)
}

func sqrtPriceX96(amount1, amount0 *big.Int) *big.Int {
	ratio := new(big.Int).Lsh(new(big.Int).Set(amount1), 192)
	ratio.Div(ratio, amount0)
	return sqrtBig(ratio)
}

func sqrtBig(x *big.Int) *big.Int {
	if x.Sign() == 0 {
		return big.NewInt(0)
	}
	z := new(big.Int).Add(x, big.NewInt(1))
	z.Rsh(z, 1)
	y := new(big.Int).Set(x)
	for z.Cmp(y) < 0 {
		y.Set(z)
		z.Quo(x, z)
		z.Add(z, y)
		z.Rsh(z, 1)
	}
	return y
}

func poolID(points, usdc, hook common.Address) common.Hash {
	c0, c1 := usdc, points
	if points.Cmp(usdc) < 0 {
		c0, c1 = points, usdc
	}
	packed, err := ctorPack("address", "address", "uint24", "int24", "address")(c0, c1, big.NewInt(0), big.NewInt(60), hook)
	if err != nil {
		return common.Hash{}
	}
	return crypto.Keccak256Hash(packed)
}

func mineHook(deployer common.Address, init common.Hash, flags uint64) (common.Address, [32]byte, error) {
	var salt [32]byte
	for i := uint64(0); i < 200_000; i++ {
		binary.BigEndian.PutUint64(salt[24:], i)
		addr := crypto.CreateAddress2(deployer, salt, init.Bytes())
		low := uint64(binary.BigEndian.Uint16(addr[18:]))
		if low&hookMask == flags {
			return addr, salt, nil
		}
	}
	return common.Address{}, salt, errors.New("no hook salt")
}

func (d *Deployer) create(ctx context.Context, nonce *uint64, code, args []byte) (common.Address, error) {
	data := append(append([]byte{}, code...), args...)
	receipt, err := d.send(ctx, nonce, nil, data)
	if err != nil {
		return common.Address{}, err
	}
	if receipt.ContractAddress == (common.Address{}) {
		return common.Address{}, errors.New("creation returned no address")
	}
	return receipt.ContractAddress, nil
}

func (d *Deployer) transact(ctx context.Context, nonce *uint64, to *common.Address, data []byte) error {
	_, err := d.send(ctx, nonce, to, data)
	return err
}

func (d *Deployer) send(ctx context.Context, nonce *uint64, to *common.Address, data []byte) (*types.Receipt, error) {
	msg := ethereum.CallMsg{From: d.from, To: to, Data: data}
	gas, err := d.eth.EstimateGas(ctx, msg)
	if err != nil {
		return nil, err
	}
	gas = gas * 12 / 10
	head, err := d.eth.HeaderByNumber(ctx, nil)
	if err != nil {
		return nil, err
	}
	var tx *types.Transaction
	n := *nonce
	if head.BaseFee != nil {
		tip, err := d.eth.SuggestGasTipCap(ctx)
		if err != nil {
			return nil, err
		}
		feeCap := new(big.Int).Add(new(big.Int).Mul(head.BaseFee, big.NewInt(2)), tip)
		tx = types.NewTx(&types.DynamicFeeTx{
			ChainID: d.chainID, Nonce: n, GasTipCap: tip, GasFeeCap: feeCap, Gas: gas, To: to, Data: data,
		})
	} else {
		price, err := d.eth.SuggestGasPrice(ctx)
		if err != nil {
			return nil, err
		}
		tx = types.NewTx(&types.LegacyTx{Nonce: n, GasPrice: price, Gas: gas, To: to, Data: data})
	}
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(d.chainID), d.key)
	if err != nil {
		return nil, err
	}
	if err := d.eth.SendTransaction(ctx, signed); err != nil {
		return nil, err
	}
	*nonce = n + 1
	return d.wait(ctx, signed.Hash())
}

func (d *Deployer) wait(ctx context.Context, hash common.Hash) (*types.Receipt, error) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		receipt, err := d.eth.TransactionReceipt(ctx, hash)
		if err == nil {
			if receipt.Status == 0 {
				return nil, fmt.Errorf("transaction %s reverted", hash.Hex())
			}
			return receipt, nil
		}
		if !errors.Is(err, ethereum.NotFound) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}

func ctorPack(types ...string) func(...any) ([]byte, error) {
	args := make(abi.Arguments, len(types))
	for i, name := range types {
		typ, err := abi.NewType(name, "", nil)
		if err != nil {
			return func(...any) ([]byte, error) { return nil, err }
		}
		args[i] = abi.Argument{Type: typ}
	}
	return func(vals ...any) ([]byte, error) {
		return args.Pack(vals...)
	}
}

func mustPack(parsed abi.ABI, name string, args ...any) []byte {
	data, err := parsed.Pack(name, args...)
	if err != nil {
		panic(err)
	}
	return data
}

func mustBytes(name string) []byte {
	raw, err := bins.ReadFile("bytecode/" + name)
	if err != nil {
		panic(err)
	}
	text := strings.TrimSpace(string(raw))
	text = strings.TrimPrefix(text, "0x")
	out, err := hex.DecodeString(text)
	if err != nil {
		panic(err)
	}
	return out
}

type poolKeyABI struct {
	Currency0   common.Address
	Currency1   common.Address
	Fee         *big.Int
	TickSpacing *big.Int
	Hooks       common.Address
}

func packInitialize(points, usdc, hook common.Address, sqrt *big.Int) ([]byte, error) {
	c0, c1 := usdc, points
	if points.Cmp(usdc) < 0 {
		c0, c1 = points, usdc
	}
	parsed, err := abi.JSON(strings.NewReader(`[{
		"type":"function","name":"initialize","inputs":[
			{"name":"key","type":"tuple","components":[
				{"name":"currency0","type":"address"},
				{"name":"currency1","type":"address"},
				{"name":"fee","type":"uint24"},
				{"name":"tickSpacing","type":"int24"},
				{"name":"hooks","type":"address"}
			]},
			{"name":"sqrtPriceX96","type":"uint160"}
		],"outputs":[{"name":"tick","type":"int24"}]}]`))
	if err != nil {
		return nil, err
	}
	return parsed.Pack("initialize", poolKeyABI{
		Currency0: c0, Currency1: c1, Fee: big.NewInt(0), TickSpacing: big.NewInt(60), Hooks: hook,
	}, sqrt)
}

const deployABI = `[
  {"type":"function","name":"setPot","inputs":[{"name":"next","type":"address"}],"outputs":[]},
  {"type":"function","name":"setHook","inputs":[{"name":"next","type":"address"}],"outputs":[]},
  {"type":"function","name":"setResale","inputs":[
    {"name":"open","type":"bool"},
    {"name":"hook","type":"address"},
    {"name":"poolManager","type":"address"}
  ],"outputs":[]},
  {"type":"function","name":"setClerk","inputs":[{"name":"next","type":"address"}],"outputs":[]},
  {"type":"function","name":"setPoolOpen","inputs":[{"name":"open","type":"bool"}],"outputs":[]},
  {"type":"function","name":"deploy","inputs":[
    {"name":"salt","type":"bytes32"},
    {"name":"initCode","type":"bytes"}
  ],"outputs":[{"name":"addr","type":"address"}]}
]`
