package rate

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func bi(n int64) *big.Int { return big.NewInt(n) }

func eq(t *testing.T, got, want *big.Int, what string) {
	t.Helper()
	if got == nil || got.Cmp(want) != 0 {
		t.Fatalf("%s: got %v want %s", what, got, want)
	}
}

func TestQuoteEmpty(t *testing.T) {
	got, err := New(100).Quote(bi(1_000_000), 0)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, got, bi(100), "quote")
}

func TestMintFeeAndRebate(t *testing.T) {
	fee, rebate := Split(bi(1_000_000), 1000)
	eq(t, fee, bi(900_000), "fee")
	eq(t, rebate, bi(100_000), "rebate")
	eq(t, MintSize(rebate, bi(100)), bi(10), "mint")

	p := New(100)
	now := int64(1_000)
	got := p.Mint("payer", rebate, now+10)
	eq(t, got, bi(10), "minted")
	eq(t, p.UsdcHeld(), bi(100_000), "usdc")
	eq(t, p.PointsAlive(now), bi(10), "alive")
}

func TestTenMintsQuote(t *testing.T) {
	p := New(100)
	now := int64(1_000)
	for i := 0; i < 10; i++ {
		p.Mint("payer", bi(1_000_000), now+10)
	}
	eq(t, p.UsdcHeld(), bi(10_000_000), "usdc")
	eq(t, p.PointsAlive(now), bi(1000), "alive")
	got, err := p.Quote(bi(1_000_000), now)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, got, bi(100), "quote")
}

func TestExpireBurnAndReplay(t *testing.T) {
	p := New(100)
	now := int64(1_000_000)
	future := now + 100
	payer := "payer"
	for i := 0; i < 9; i++ {
		p.Mint(payer, bi(1_000_000), future)
	}
	p.Mint(payer, bi(500_000), future)
	p.Mint(payer, bi(500_000), now-1)

	eq(t, p.UsdcHeld(), bi(10_000_000), "usdc after expire setup")
	eq(t, p.PointsAlive(now), bi(950), "alive after expire")
	q, err := p.Quote(bi(1_000_000), now)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, q, bi(95), "quote after expire")

	liab, err := p.Burn(payer, bi(95), "pay-1", now)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, liab, bi(1_000_000), "liability")
	eq(t, p.UsdcHeld(), bi(9_000_000), "usdc after burn")
	eq(t, p.PointsAlive(now), bi(855), "alive after burn")
	q, err = p.Quote(bi(1_000_000), now)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, q, bi(95), "quote after burn")

	p.Mint(payer, bi(1_000_000), future)
	eq(t, p.UsdcHeld(), bi(10_000_000), "usdc after second mint")
	eq(t, p.PointsAlive(now), bi(955), "alive after second mint")
	q, err = p.Quote(bi(1_000_000), now)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, q, bi(96), "quote after second mint")

	if _, err := p.Burn(payer, bi(95), "pay-1", now); err == nil {
		t.Fatal("second burn succeeded")
	}
	eq(t, p.UsdcHeld(), bi(10_000_000), "usdc after replay")
	eq(t, p.PointsAlive(now), bi(955), "alive after replay")
}

func TestMintSizeRejectsClaim(t *testing.T) {
	eq(t, MintSize(bi(100_000), bi(100)), bi(10), "mintSize")
	if err := CheckMint(bi(100), bi(100_000), bi(100)); err == nil {
		t.Fatal("claimed 100 was accepted")
	}
	if err := CheckMint(bi(10), bi(100_000), bi(100)); err != nil {
		t.Fatal(err)
	}
}

func TestSweep(t *testing.T) {
	p := New(100)
	now := int64(1_000)
	p.Mint("payer", bi(1_000_000), now+10)
	if _, err := p.Sweep(now); err == nil {
		t.Fatal("sweep while points are alive")
	}
	eq(t, p.UsdcHeld(), bi(1_000_000), "usdc still held")
	if _, err := p.Quote(bi(1_000_000), now+11); err == nil {
		t.Fatal("quote after expiry should fail until sweep")
	}
	sent, err := p.Sweep(now + 11)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, sent, bi(1_000_000), "sent")
	eq(t, p.UsdcHeld(), bi(0), "usdc after sweep")
	sent, err = p.Sweep(now + 11)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, sent, bi(0), "second sweep")
}

func TestOverBurnLeavesLots(t *testing.T) {
	p := New(100)
	now := int64(50)
	p.Mint("payer", bi(100_000), now+10)
	beforeU := p.UsdcHeld()
	beforeP := p.PointsAlive(now)
	if _, err := p.Burn("payer", bi(11), "too-big", now); err == nil {
		t.Fatal("over-burn succeeded")
	}
	eq(t, p.UsdcHeld(), beforeU, "usdc")
	eq(t, p.PointsAlive(now), beforeP, "alive")
	if _, err := p.Burn("payer", bi(10), "too-big", now); err != nil {
		t.Fatal(err)
	}
}

func TestPaymentID(t *testing.T) {
	payer := common.HexToAddress("0x1111111111111111111111111111111111111111")
	tx := common.HexToHash("0x2222222222222222222222222222222222222222222222222222222222222222")
	got, err := PaymentID(payer, tx)
	if err != nil {
		t.Fatal(err)
	}
	want := common.HexToHash("0xf4f69ba108f6504dc58f181a5b843d353a4b9b2ec8149a50e0822656df2c3a8c")
	if got != want {
		t.Fatalf("paymentId %s", got.Hex())
	}
}

func TestBurnSpendsSoonestFirst(t *testing.T) {
	p := New(100)
	now := int64(10)
	p.Mint("payer", bi(100_000), now+20) // 10 points, later
	p.Mint("payer", bi(50_000), now+5)   // 5 points, sooner
	if _, err := p.Burn("payer", bi(5), "soon", now); err != nil {
		t.Fatal(err)
	}
	eq(t, p.PointsAlive(now), bi(10), "later lot remains")
}
