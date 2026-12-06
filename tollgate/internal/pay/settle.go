// Package pay settles an exact USDC payment through the x402 SDK.
package pay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	x402 "github.com/x402-foundation/x402/go/v2"
	evmsigner "github.com/x402-foundation/x402/go/v2/mechanisms/evm"
	evmfac "github.com/x402-foundation/x402/go/v2/mechanisms/evm/exact/facilitator"
	evm "github.com/x402-foundation/x402/go/v2/mechanisms/evm/exact/server"
	"github.com/x402-foundation/x402/go/v2/types"

	"tollgate/internal/config"
)

// PaymentHeader is the header the installed x402 server reads.
const PaymentHeader = "PAYMENT-SIGNATURE"

func init() {
	// The SDK has no built-in asset for Ethereum Sepolia. Circle USDC signs
	// EIP-712 with this name and version. A wrong domain makes every payment fail.
	evmsigner.DefaultAssets[config.DefaultNetwork] = []evmsigner.DefaultAssetInfo{{
		Asset:    config.DefaultAsset,
		Name:     "USDC",
		Version:  "2",
		Decimals: 6,
		Symbol:   "USDC",
	}}
}

// PricedOp is one concrete request the settler should charge.
type PricedOp struct {
	PayTo   string
	Price   string // SDK form, such as "$1"
	Network string
	Asset   string
	URL     string
	Summary string
}

// Settler builds a 402 challenge and settles one payment header.
type Settler interface {
	Challenge(ctx context.Context, op PricedOp) (body []byte, err error)
	Settle(ctx context.Context, r *http.Request, op PricedOp) (payer string, txHash string, ok bool, err error)
}

type resourceServer interface {
	Initialize(ctx context.Context) error
	BuildPaymentRequirements(ctx context.Context, config x402.ResourceConfig, supportedKind types.SupportedKind, extensions []string) (types.PaymentRequirements, error)
	FindMatchingRequirements(available []types.PaymentRequirements, payload types.PaymentPayload) *types.PaymentRequirements
	CreatePaymentRequiredResponse(requirements []types.PaymentRequirements, resourceInfo *types.ResourceInfo, errorMsg string, extensions map[string]interface{}) types.PaymentRequired
	VerifyPayment(ctx context.Context, payload types.PaymentPayload, requirements types.PaymentRequirements) (*x402.VerifyResponse, error)
	SettlePayment(ctx context.Context, payload types.PaymentPayload, requirements types.PaymentRequirements, overrides *x402.SettlementOverrides) (*x402.SettleResponse, error)
}

// SDK is the production settler. Challenge does not touch the chain.
// Settle verifies and submits the USDC transfer in this process on first use.
type SDK struct {
	srv       resourceServer
	mu        sync.Mutex
	ready     bool
	canSettle bool
}

// NewSDK wires an in-process facilitator for network.
// A nil signer still builds 402 challenges. Settle then reports that the key is missing.
func NewSDK(network, asset string, signer evmsigner.FacilitatorEvmSigner) *SDK {
	scheme := evm.NewExactEvmScheme()
	if asset != "" {
		scheme.RegisterMoneyParser(func(amount string, _ x402.Network) (*x402.AssetAmount, error) {
			tokenAmount, err := x402.ConvertToTokenAmount(amount, 6)
			if err != nil {
				return nil, err
			}
			return &x402.AssetAmount{Amount: tokenAmount, Asset: asset}, nil
		})
	}
	opts := []x402.ResourceServerOption{
		x402.WithSchemeServer(x402.Network(network), scheme),
	}
	if signer != nil {
		fac := x402.Newx402Facilitator()
		fac.Register([]x402.Network{x402.Network(network)}, evmfac.NewExactEvmScheme(signer, nil))
		opts = append(opts, x402.WithFacilitatorClient(&localFacilitator{core: fac}))
	}
	return &SDK{srv: x402.Newx402ResourceServer(opts...), canSettle: signer != nil}
}

// localFacilitator is the resource server's client. Calls stay in process.
type localFacilitator struct {
	core *x402.X402Facilitator
}

func (l *localFacilitator) Verify(ctx context.Context, payloadBytes, requirementsBytes []byte) (*x402.VerifyResponse, error) {
	return l.core.Verify(ctx, payloadBytes, requirementsBytes)
}

func (l *localFacilitator) Settle(ctx context.Context, payloadBytes, requirementsBytes []byte) (*x402.SettleResponse, error) {
	return l.core.Settle(ctx, payloadBytes, requirementsBytes)
}

func (l *localFacilitator) GetSupported(context.Context) (x402.SupportedResponse, error) {
	return l.core.GetSupported(), nil
}

// Challenge returns the SDK payment-required JSON for this operation.
func (s *SDK) Challenge(ctx context.Context, op PricedOp) ([]byte, error) {
	reqs, err := s.requirements(ctx, op)
	if err != nil {
		return nil, err
	}
	info := &types.ResourceInfo{URL: op.URL, Description: op.Summary, MimeType: "application/json"}
	body := s.srv.CreatePaymentRequiredResponse(reqs, info, "Payment required", nil)
	return json.Marshal(body)
}

// Settle reads PAYMENT-SIGNATURE, verifies it, and settles it.
// ok is false when the payment is rejected. err is a settler failure.
func (s *SDK) Settle(ctx context.Context, r *http.Request, op PricedOp) (string, string, bool, error) {
	raw := r.Header.Get(PaymentHeader)
	if raw == "" {
		return "", "", false, nil
	}
	buf, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", "", false, nil
	}
	payload, err := types.ToPaymentPayload(buf)
	if err != nil || payload == nil {
		return "", "", false, nil
	}
	if err := s.init(ctx); err != nil {
		return "", "", false, err
	}
	reqs, err := s.requirements(ctx, op)
	if err != nil {
		return "", "", false, err
	}
	matched := s.srv.FindMatchingRequirements(reqs, *payload)
	if matched == nil {
		return "", "", false, nil
	}
	verified, err := s.srv.VerifyPayment(ctx, *payload, *matched)
	if err != nil {
		return "", "", false, err
	}
	if verified == nil || !verified.IsValid {
		return "", "", false, nil
	}
	settled, err := s.srv.SettlePayment(ctx, *payload, *matched, nil)
	if err != nil {
		return "", "", false, err
	}
	if settled == nil || !settled.Success {
		if settled == nil {
			return "", "", false, nil
		}
		return settled.Payer, settled.Transaction, false, nil
	}
	return settled.Payer, settled.Transaction, true, nil
}

func (s *SDK) init(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready {
		return nil
	}
	if !s.canSettle {
		return errors.New("TOLLGATE_RPC and TOLLGATE_FACILITATOR_KEY are required to settle")
	}
	if err := s.srv.Initialize(ctx); err != nil {
		return err
	}
	s.ready = true
	return nil
}

func (s *SDK) requirements(ctx context.Context, op PricedOp) ([]types.PaymentRequirements, error) {
	one, err := s.srv.BuildPaymentRequirements(ctx, x402.ResourceConfig{
		Scheme:  "exact",
		PayTo:   op.PayTo,
		Price:   op.Price,
		Network: x402.Network(op.Network),
	}, types.SupportedKind{
		X402Version: 2,
		Scheme:      "exact",
		Network:     op.Network,
	}, nil)
	if err != nil {
		return nil, err
	}
	if op.Asset != "" {
		one.Asset = op.Asset
	}
	return []types.PaymentRequirements{one}, nil
}
