// Package rate is the in-memory points pot. It does no I/O.
package rate

import (
	"errors"
	"fmt"
	"math/big"
	"sort"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

var (
	million = big.NewInt(1_000_000)
	bpsDen  = big.NewInt(10_000)
)

// MintSize is the points a fresh pot mints for a rebate.
// mintSize = rebateAtomic * pointsPerUsdc / 1_000_000.
func MintSize(rebateAtomic, pointsPerUsdc *big.Int) *big.Int {
	n := new(big.Int).Mul(rebateAtomic, pointsPerUsdc)
	return n.Div(n, million)
}

// CheckMint rejects a claimed mint that is not MintSize for the rebate.
func CheckMint(claimed, rebateAtomic, pointsPerUsdc *big.Int) error {
	want := MintSize(rebateAtomic, pointsPerUsdc)
	if claimed.Cmp(want) != 0 {
		return fmt.Errorf("mint %s for rebate %s, want %s", claimed, rebateAtomic, want)
	}
	return nil
}

// Split divides a price into fee and rebate. rebate = price * bps / 10_000.
// fee = price - rebate.
func Split(priceAtomic *big.Int, rebateBps int64) (fee, rebate *big.Int) {
	rebate = new(big.Int).Mul(new(big.Int).Set(priceAtomic), big.NewInt(rebateBps))
	rebate.Div(rebate, bpsDen)
	fee = new(big.Int).Sub(new(big.Int).Set(priceAtomic), rebate)
	return fee, rebate
}

// PaymentID is keccak256(abi.encode(address payer, bytes32 txHash)).
func PaymentID(payer common.Address, txHash common.Hash) (common.Hash, error) {
	addrT, err := abi.NewType("address", "", nil)
	if err != nil {
		return common.Hash{}, err
	}
	b32T, err := abi.NewType("bytes32", "", nil)
	if err != nil {
		return common.Hash{}, err
	}
	args := abi.Arguments{{Type: addrT}, {Type: b32T}}
	packed, err := args.Pack(payer, txHash)
	if err != nil {
		return common.Hash{}, err
	}
	return crypto.Keccak256Hash(packed), nil
}

// Lot is one mint. Remaining is whole points. ExpiresAt is unix seconds.
type Lot struct {
	Payer     string
	Remaining *big.Int
	ExpiresAt int64
}

// Pot is one payer-agnostic USDC pot and its point lots.
type Pot struct {
	pointsPerUsdc *big.Int
	usdcHeld      *big.Int
	lots          []Lot
	burned        map[string]struct{}
}

// New returns an empty pot.
func New(pointsPerUsdc int64) *Pot {
	return &Pot{
		pointsPerUsdc: big.NewInt(pointsPerUsdc),
		usdcHeld:      big.NewInt(0),
		burned:        map[string]struct{}{},
	}
}

// UsdcHeld is a copy of the pot's USDC liability.
func (p *Pot) UsdcHeld() *big.Int {
	return new(big.Int).Set(p.usdcHeld)
}

// PointsAlive is the sum of remaining points whose expiry is not before now.
func (p *Pot) PointsAlive(now int64) *big.Int {
	sum := big.NewInt(0)
	for _, lot := range p.lots {
		if lot.ExpiresAt < now || lot.Remaining.Sign() == 0 {
			continue
		}
		sum.Add(sum, lot.Remaining)
	}
	return sum
}

// Quote returns whole points for usdcValue.
func (p *Pot) Quote(usdcValue *big.Int, now int64) (*big.Int, error) {
	alive := p.PointsAlive(now)
	if p.usdcHeld.Sign() == 0 && alive.Sign() == 0 {
		n := new(big.Int).Mul(usdcValue, p.pointsPerUsdc)
		return ceilDiv(n, million), nil
	}
	if alive.Sign() == 0 && p.usdcHeld.Sign() != 0 {
		return nil, errors.New("points are expired; sweep before quoting")
	}
	if p.usdcHeld.Sign() == 0 {
		return nil, errors.New("pot holds no USDC")
	}
	n := new(big.Int).Mul(usdcValue, alive)
	return ceilDiv(n, p.usdcHeld), nil
}

// Mint adds a lot. Points come from the rebate. The returned amount is a copy.
func (p *Pot) Mint(payer string, rebateAtomic *big.Int, expiresAt int64) *big.Int {
	points := MintSize(rebateAtomic, p.pointsPerUsdc)
	p.usdcHeld.Add(p.usdcHeld, rebateAtomic)
	p.lots = append(p.lots, Lot{
		Payer:     payer,
		Remaining: new(big.Int).Set(points),
		ExpiresAt: expiresAt,
	})
	return points
}

// Burn spends the payer's soonest-expiring live points. Liability is
// points * usdcHeld / pointsAlive using totals from before the burn.
// A repeated paymentID or an over-burn leaves the pot unchanged.
func (p *Pot) Burn(payer string, points *big.Int, paymentID string, now int64) (*big.Int, error) {
	if points.Sign() < 0 {
		return nil, errors.New("negative burn")
	}
	if _, ok := p.burned[paymentID]; ok {
		return nil, fmt.Errorf("payment %s already burned", paymentID)
	}
	alive := p.PointsAlive(now)
	payerAlive := p.payerAlive(payer, now)
	if points.Cmp(payerAlive) > 0 {
		return nil, fmt.Errorf("burn %s exceeds live points %s", points, payerAlive)
	}
	if alive.Sign() == 0 {
		return nil, errors.New("no live points")
	}
	liability := new(big.Int).Mul(points, p.usdcHeld)
	liability.Div(liability, alive)

	order := p.liveOrder(payer, now)
	need := new(big.Int).Set(points)
	spent := make([]*big.Int, len(order))
	for i, idx := range order {
		if need.Sign() == 0 {
			break
		}
		lot := p.lots[idx]
		take := new(big.Int).Set(lot.Remaining)
		if take.Cmp(need) > 0 {
			take.Set(need)
		}
		spent[i] = take
		need.Sub(need, take)
	}
	if need.Sign() != 0 {
		return nil, errors.New("burn exceeds live points")
	}
	for i, idx := range order {
		if spent[i] == nil {
			continue
		}
		p.lots[idx].Remaining.Sub(p.lots[idx].Remaining, spent[i])
	}
	p.usdcHeld.Sub(p.usdcHeld, liability)
	p.burned[paymentID] = struct{}{}
	return liability, nil
}

// Sweep sends usdcHeld to the provider once no points are alive.
// A second call sends 0. A call while points are alive is an error.
func (p *Pot) Sweep(now int64) (*big.Int, error) {
	if p.PointsAlive(now).Sign() > 0 {
		return nil, errors.New("points are still alive")
	}
	sent := new(big.Int).Set(p.usdcHeld)
	p.usdcHeld = big.NewInt(0)
	return sent, nil
}

func (p *Pot) payerAlive(payer string, now int64) *big.Int {
	sum := big.NewInt(0)
	for _, lot := range p.lots {
		if lot.Payer != payer || lot.ExpiresAt < now || lot.Remaining.Sign() == 0 {
			continue
		}
		sum.Add(sum, lot.Remaining)
	}
	return sum
}

func (p *Pot) liveOrder(payer string, now int64) []int {
	type item struct {
		idx int
		exp int64
	}
	var items []item
	for i, lot := range p.lots {
		if lot.Payer != payer || lot.ExpiresAt < now || lot.Remaining.Sign() == 0 {
			continue
		}
		items = append(items, item{idx: i, exp: lot.ExpiresAt})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].exp < items[j].exp
	})
	out := make([]int, len(items))
	for i, it := range items {
		out[i] = it.idx
	}
	return out
}

func ceilDiv(n, d *big.Int) *big.Int {
	// (n + d - 1) / d for positive integers.
	num := new(big.Int).Add(n, d)
	num.Sub(num, big.NewInt(1))
	return num.Div(num, d)
}
