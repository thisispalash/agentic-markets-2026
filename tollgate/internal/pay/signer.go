package pay

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"

	evm "github.com/x402-foundation/x402/go/v2/mechanisms/evm"

	"tollgate/internal/chain"
)

// Signer submits settlement transactions and reads the chain for verify.
// The key pays gas. It does not hold the payer's USDC.
type Signer struct {
	key     *ecdsa.PrivateKey
	address common.Address
	eth     *ethclient.Client
	chainID *big.Int
}

// DialSigner connects to rpc and loads the facilitator key. The key is not logged.
func DialSigner(ctx context.Context, rpc, keyHex string) (*Signer, error) {
	hexKey := strings.TrimPrefix(strings.TrimSpace(keyHex), "0x")
	key, err := crypto.HexToECDSA(hexKey)
	if err != nil {
		return nil, errors.New("invalid TOLLGATE_FACILITATOR_KEY")
	}
	eth, err := ethclient.DialContext(ctx, rpc)
	if err != nil {
		return nil, err
	}
	chainID, err := eth.ChainID(ctx)
	if err != nil {
		eth.Close()
		return nil, err
	}
	return &Signer{
		key:     key,
		address: crypto.PubkeyToAddress(key.PublicKey),
		eth:     eth,
		chainID: chainID,
	}, nil
}

// ChainID is the chain the RPC reported.
func (s *Signer) ChainID() *big.Int {
	return new(big.Int).Set(s.chainID)
}

// GetAddresses returns the gas-paying account.
func (s *Signer) GetAddresses() []string {
	return []string{s.address.Hex()}
}

// GetChainID returns the RPC chain id.
func (s *Signer) GetChainID(context.Context) (*big.Int, error) {
	return new(big.Int).Set(s.chainID), nil
}

// GetCode returns the bytecode at address.
func (s *Signer) GetCode(ctx context.Context, address string) ([]byte, error) {
	return s.eth.CodeAt(ctx, common.HexToAddress(address), nil)
}

// GetBalance returns the ERC-20 balance, or the native balance when token is empty.
func (s *Signer) GetBalance(ctx context.Context, address, token string) (*big.Int, error) {
	if token == "" || common.HexToAddress(token) == (common.Address{}) {
		return s.eth.BalanceAt(ctx, common.HexToAddress(address), nil)
	}
	out, err := s.ReadContract(ctx, token, evm.ERC20BalanceOfABI, "balanceOf", common.HexToAddress(address))
	if err != nil {
		return nil, err
	}
	bal, ok := out.(*big.Int)
	if !ok || bal == nil {
		return nil, errors.New("balanceOf returned no amount")
	}
	return bal, nil
}

// ReadContract runs eth_call from the facilitator account.
func (s *Signer) ReadContract(ctx context.Context, contractAddress string, abiBytes []byte, functionName string, args ...interface{}) (interface{}, error) {
	contractABI, err := abi.JSON(strings.NewReader(string(abiBytes)))
	if err != nil {
		return nil, fmt.Errorf("failed to parse ABI: %w", err)
	}
	callData, err := contractABI.Pack(functionName, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to pack %s: %w", functionName, err)
	}
	addr := common.HexToAddress(contractAddress)
	result, err := s.eth.CallContract(ctx, ethereum.CallMsg{
		From: s.address,
		To:   &addr,
		Data: callData,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("eth_call failed: %w", err)
	}
	outputs, err := contractABI.Unpack(functionName, result)
	if err != nil {
		return nil, fmt.Errorf("failed to unpack %s result: %w", functionName, err)
	}
	if len(outputs) == 0 {
		return nil, nil
	}
	if len(outputs) == 1 {
		return outputs[0], nil
	}
	return outputs, nil
}

// VerifyTypedData checks an EIP-712 signature recovers to address.
func (s *Signer) VerifyTypedData(_ context.Context, address string, domain evm.TypedDataDomain, types map[string][]evm.TypedDataField, primaryType string, message map[string]interface{}, signature []byte) (bool, error) {
	typedData := apitypes.TypedData{
		Types:       make(apitypes.Types),
		PrimaryType: primaryType,
		Domain: apitypes.TypedDataDomain{
			Name:              domain.Name,
			Version:           domain.Version,
			ChainId:           (*math.HexOrDecimal256)(domain.ChainID),
			VerifyingContract: domain.VerifyingContract,
		},
		Message: message,
	}
	for typeName, fields := range types {
		typedFields := make([]apitypes.Type, len(fields))
		for i, field := range fields {
			typedFields[i] = apitypes.Type{Name: field.Name, Type: field.Type}
		}
		typedData.Types[typeName] = typedFields
	}
	if _, exists := typedData.Types["EIP712Domain"]; !exists {
		typedData.Types["EIP712Domain"] = []apitypes.Type{
			{Name: "name", Type: "string"},
			{Name: "version", Type: "string"},
			{Name: "chainId", Type: "uint256"},
			{Name: "verifyingContract", Type: "address"},
		}
	}
	dataHash, err := typedData.HashStruct(typedData.PrimaryType, typedData.Message)
	if err != nil {
		return false, err
	}
	domainSeparator, err := typedData.HashStruct("EIP712Domain", typedData.Domain.Map())
	if err != nil {
		return false, err
	}
	rawData := []byte{0x19, 0x01}
	rawData = append(rawData, domainSeparator...)
	rawData = append(rawData, dataHash...)
	digest := crypto.Keccak256(rawData)
	if len(signature) != 65 {
		return false, fmt.Errorf("invalid signature length: %d", len(signature))
	}
	sig := make([]byte, 65)
	copy(sig, signature)
	if sig[64] >= 27 {
		sig[64] -= 27
	}
	pubKey, err := crypto.SigToPub(digest, sig)
	if err != nil {
		return false, err
	}
	return crypto.PubkeyToAddress(*pubKey) == common.HexToAddress(address), nil
}

// WriteContract sends one contract call and returns its hash before the receipt.
func (s *Signer) WriteContract(ctx context.Context, contractAddress string, abiBytes []byte, functionName string, dataSuffix []byte, args ...interface{}) (string, error) {
	contractABI, err := abi.JSON(strings.NewReader(string(abiBytes)))
	if err != nil {
		return "", fmt.Errorf("failed to parse ABI: %w", err)
	}
	data, err := contractABI.Pack(functionName, args...)
	if err != nil {
		return "", fmt.Errorf("failed to pack method call: %w", err)
	}
	return s.SendTransaction(ctx, contractAddress, evm.AppendDataSuffix(data, dataSuffix))
}

// SendTransaction broadcasts calldata from the facilitator key.
func (s *Signer) SendTransaction(ctx context.Context, to string, data []byte) (string, error) {
	toAddr := common.HexToAddress(to)
	nonce, done, err := chain.AssignNonce(ctx, s.address, func(ctx context.Context) (uint64, error) {
		return s.eth.PendingNonceAt(ctx, s.address)
	})
	if err != nil {
		return "", err
	}
	sent := false
	defer func() { done(sent) }()
	gas, err := s.eth.EstimateGas(ctx, ethereum.CallMsg{From: s.address, To: &toAddr, Data: data})
	if err != nil {
		return "", err
	}
	gas = gas * 12 / 10
	head, err := s.eth.HeaderByNumber(ctx, nil)
	if err != nil {
		return "", err
	}
	var tx *types.Transaction
	if head.BaseFee != nil {
		tip, err := s.eth.SuggestGasTipCap(ctx)
		if err != nil {
			return "", err
		}
		feeCap := new(big.Int).Add(new(big.Int).Mul(head.BaseFee, big.NewInt(2)), tip)
		tx = types.NewTx(&types.DynamicFeeTx{
			ChainID:   s.chainID,
			Nonce:     nonce,
			GasTipCap: tip,
			GasFeeCap: feeCap,
			Gas:       gas,
			To:        &toAddr,
			Value:     big.NewInt(0),
			Data:      data,
		})
	} else {
		price, err := s.eth.SuggestGasPrice(ctx)
		if err != nil {
			return "", err
		}
		tx = types.NewTx(&types.LegacyTx{
			Nonce:    nonce,
			GasPrice: price,
			Gas:      gas,
			To:       &toAddr,
			Value:    big.NewInt(0),
			Data:     data,
		})
	}
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(s.chainID), s.key)
	if err != nil {
		return "", err
	}
	if err := s.eth.SendTransaction(ctx, signed); err != nil {
		return "", err
	}
	sent = true
	return signed.Hash().Hex(), nil
}

// WaitForTransactionReceipt polls until the transaction is mined or ctx ends.
func (s *Signer) WaitForTransactionReceipt(ctx context.Context, txHash string) (*evm.TransactionReceipt, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
	}
	hash := common.HexToHash(txHash)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		receipt, err := s.eth.TransactionReceipt(ctx, hash)
		if err == nil && receipt != nil {
			status := uint64(evm.TxStatusSuccess)
			if receipt.Status == 0 {
				status = uint64(evm.TxStatusFailed)
			}
			return &evm.TransactionReceipt{
				Status:      status,
				BlockNumber: receipt.BlockNumber.Uint64(),
				TxHash:      receipt.TxHash.Hex(),
				Logs:        receipt.Logs,
			}, nil
		}
		if err != nil && !errors.Is(err, ethereum.NotFound) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}
