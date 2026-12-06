package pay

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	evm "github.com/x402-foundation/x402/go/v2/mechanisms/evm"
)

func TestDialSignerRejectsKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := DialSigner(ctx, "http://127.0.0.1:1", "not-a-key")
	if err == nil || err.Error() != "invalid TOLLGATE_FACILITATOR_KEY" {
		t.Fatal(err)
	}
}

func TestInProcessFacilitatorListsExact(t *testing.T) {
	s := NewSDK("eip155:11155111", "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238", stubSigner{})
	if err := s.init(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSettleNeedsKey(t *testing.T) {
	s := NewSDK("eip155:11155111", "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238", nil)
	err := s.init(context.Background())
	if err == nil || err.Error() != "TOLLGATE_RPC and TOLLGATE_FACILITATOR_KEY are required to settle" {
		t.Fatal(err)
	}
}

type stubSigner struct{}

func (stubSigner) GetAddresses() []string {
	return []string{"0x0000000000000000000000000000000000000001"}
}

func (stubSigner) ReadContract(context.Context, string, []byte, string, ...interface{}) (interface{}, error) {
	return nil, errors.New("no rpc")
}

func (stubSigner) VerifyTypedData(context.Context, string, evm.TypedDataDomain, map[string][]evm.TypedDataField, string, map[string]interface{}, []byte) (bool, error) {
	return false, errors.New("no rpc")
}

func (stubSigner) WriteContract(context.Context, string, []byte, string, []byte, ...interface{}) (string, error) {
	return "", errors.New("no rpc")
}

func (stubSigner) SendTransaction(context.Context, string, []byte) (string, error) {
	return "", errors.New("no rpc")
}

func (stubSigner) WaitForTransactionReceipt(context.Context, string) (*evm.TransactionReceipt, error) {
	return nil, errors.New("no rpc")
}

func (stubSigner) GetBalance(context.Context, string, string) (*big.Int, error) {
	return nil, errors.New("no rpc")
}

func (stubSigner) GetChainID(context.Context) (*big.Int, error) {
	return big.NewInt(11155111), nil
}

func (stubSigner) GetCode(context.Context, string) ([]byte, error) {
	return nil, errors.New("no rpc")
}
