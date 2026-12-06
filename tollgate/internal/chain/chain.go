// Package chain talks to the splitter and the pot. Tests use a fake.
package chain

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

// Chain is what the proxy calls. The ethclient implementation is Client.
type Chain interface {
	Quote(ctx context.Context, usdcValue *big.Int) (*big.Int, error)
	AccountAndMint(ctx context.Context, paymentID [32]byte, payer common.Address, usdc, fee, rebate *big.Int) error
	VerifyBurn(ctx context.Context, txHash string) (paymentID [32]byte, points *big.Int, ok bool, err error)
}

// Client signs with the clerk key and waits for each receipt.
type Client struct {
	eth      *ethclient.Client
	key      *ecdsa.PrivateKey
	from     common.Address
	splitter common.Address
	pot      common.Address
	chainID  *big.Int
}

// Dial connects to rpc and loads the clerk key. The key is not logged.
func Dial(ctx context.Context, rpc, keyHex string, splitter, pot common.Address, chainID *big.Int) (*Client, error) {
	hexKey := strings.TrimPrefix(strings.TrimSpace(keyHex), "0x")
	key, err := crypto.HexToECDSA(hexKey)
	if err != nil {
		return nil, errors.New("invalid TOLLGATE_CLERK_KEY")
	}
	eth, err := ethclient.DialContext(ctx, rpc)
	if err != nil {
		return nil, err
	}
	return &Client{
		eth:      eth,
		key:      key,
		from:     crypto.PubkeyToAddress(key.PublicKey),
		splitter: splitter,
		pot:      pot,
		chainID:  chainID,
	}, nil
}

// Quote calls pot.quote.
func (c *Client) Quote(ctx context.Context, usdcValue *big.Int) (*big.Int, error) {
	data, err := parsedABI.Pack("quote", usdcValue)
	if err != nil {
		return nil, err
	}
	out, err := c.eth.CallContract(ctx, ethereum.CallMsg{To: &c.pot, Data: data}, nil)
	if err != nil {
		return nil, err
	}
	vals, err := parsedABI.Unpack("quote", out)
	if err != nil {
		return nil, err
	}
	points, ok := vals[0].(*big.Int)
	if !ok || points == nil {
		return nil, errors.New("quote returned no points")
	}
	return points, nil
}

// AccountAndMint sends splitter.account and then pot.mint. A receipt status of 0
// is an error. A failed mint does not unwind account.
func (c *Client) AccountAndMint(ctx context.Context, paymentID [32]byte, payer common.Address, usdc, fee, rebate *big.Int) error {
	accountData, err := parsedABI.Pack("account", paymentID, payer, usdc, fee, rebate)
	if err != nil {
		return err
	}
	if err := c.send(ctx, c.splitter, accountData); err != nil {
		return fmt.Errorf("account: %w", err)
	}
	mintData, err := parsedABI.Pack("mint", paymentID, payer, rebate)
	if err != nil {
		return err
	}
	if err := c.send(ctx, c.pot, mintData); err != nil {
		return fmt.Errorf("mint: %w", err)
	}
	return nil
}

// VerifyBurn reads a successful receipt for a Burned log from this pot.
func (c *Client) VerifyBurn(ctx context.Context, txHash string) (paymentID [32]byte, points *big.Int, ok bool, err error) {
	hash, decErr := decodeHash(txHash)
	if decErr != nil {
		return paymentID, nil, false, nil
	}
	receipt, err := c.eth.TransactionReceipt(ctx, hash)
	if err != nil {
		if errors.Is(err, ethereum.NotFound) {
			return paymentID, nil, false, nil
		}
		return paymentID, nil, false, err
	}
	if receipt.Status == 0 {
		return paymentID, nil, false, nil
	}
	for _, lg := range receipt.Logs {
		if lg.Address != c.pot || len(lg.Topics) < 3 || lg.Topics[0] != BurnedTopic {
			continue
		}
		if len(lg.Data) < 32 {
			continue
		}
		var id [32]byte
		copy(id[:], lg.Topics[1].Bytes())
		return id, new(big.Int).SetBytes(lg.Data[:32]), true, nil
	}
	return paymentID, nil, false, nil
}

func (c *Client) send(ctx context.Context, to common.Address, data []byte) error {
	hash, err := c.submit(ctx, to, data)
	if err != nil {
		return err
	}
	return c.wait(ctx, hash)
}

func (c *Client) submit(ctx context.Context, to common.Address, data []byte) (common.Hash, error) {
	nonce, done, err := AssignNonce(ctx, c.from, func(ctx context.Context) (uint64, error) {
		return c.eth.PendingNonceAt(ctx, c.from)
	})
	if err != nil {
		return common.Hash{}, err
	}
	sent := false
	defer func() { done(sent) }()
	gas, err := c.eth.EstimateGas(ctx, ethereum.CallMsg{From: c.from, To: &to, Data: data})
	if err != nil {
		return common.Hash{}, err
	}
	gas = gas * 12 / 10
	head, err := c.eth.HeaderByNumber(ctx, nil)
	if err != nil {
		return common.Hash{}, err
	}
	var tx *types.Transaction
	if head.BaseFee != nil {
		tip, err := c.eth.SuggestGasTipCap(ctx)
		if err != nil {
			return common.Hash{}, err
		}
		feeCap := new(big.Int).Add(new(big.Int).Mul(head.BaseFee, big.NewInt(2)), tip)
		tx = types.NewTx(&types.DynamicFeeTx{
			ChainID:   c.chainID,
			Nonce:     nonce,
			GasTipCap: tip,
			GasFeeCap: feeCap,
			Gas:       gas,
			To:        &to,
			Value:     big.NewInt(0),
			Data:      data,
		})
	} else {
		price, err := c.eth.SuggestGasPrice(ctx)
		if err != nil {
			return common.Hash{}, err
		}
		tx = types.NewTx(&types.LegacyTx{
			Nonce:    nonce,
			GasPrice: price,
			Gas:      gas,
			To:       &to,
			Value:    big.NewInt(0),
			Data:     data,
		})
	}
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(c.chainID), c.key)
	if err != nil {
		return common.Hash{}, err
	}
	if err := c.eth.SendTransaction(ctx, signed); err != nil {
		return common.Hash{}, err
	}
	sent = true
	return signed.Hash(), nil
}

func (c *Client) wait(ctx context.Context, hash common.Hash) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		receipt, err := c.eth.TransactionReceipt(ctx, hash)
		if err == nil {
			if receipt.Status == 0 {
				return fmt.Errorf("transaction %s reverted", hash.Hex())
			}
			return nil
		}
		if !errors.Is(err, ethereum.NotFound) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func decodeHash(s string) (common.Hash, error) {
	raw := strings.TrimPrefix(strings.TrimSpace(s), "0x")
	if len(raw) != 64 {
		return common.Hash{}, errors.New("tx hash must be 32 bytes")
	}
	return common.HexToHash("0x" + raw), nil
}
