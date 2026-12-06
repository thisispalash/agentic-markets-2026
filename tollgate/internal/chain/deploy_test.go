package chain

import (
	"encoding/binary"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestPlanChain(t *testing.T) {
	if _, _, _, err := PlanChain(big.NewInt(1), common.Address{}); err == nil {
		t.Fatal("mainnet")
	}
	usdc, deployTest, manager, err := PlanChain(big.NewInt(11155111), common.Address{})
	if err != nil || deployTest || usdc != circleUSDC || manager != sepoliaPoolManager {
		t.Fatalf("sepolia %s %s %v %v", usdc.Hex(), manager.Hex(), deployTest, err)
	}
	override := common.HexToAddress("0x00000000000000000000000000000000000000aa")
	_, deployTest, manager, err = PlanChain(big.NewInt(31337), override)
	if err != nil || !deployTest || manager != override {
		t.Fatalf("anvil %s %v %v", manager.Hex(), deployTest, err)
	}
	if _, _, _, err := PlanChain(big.NewInt(31337), common.Address{}); err == nil {
		t.Fatal("local without a pool manager")
	}
}

func TestMineHookFlags(t *testing.T) {
	var init common.Hash
	init[0] = 1
	addr, _, err := mineHook(common.Address{9}, init, hookFlags)
	if err != nil {
		t.Fatal(err)
	}
	low := uint64(binary.BigEndian.Uint16(addr[18:]))
	if low&hookMask != hookFlags {
		t.Fatalf("flags %x", addr)
	}
}

func TestFloorSqrtAndInitializePack(t *testing.T) {
	points := common.HexToAddress("0x0000000000000000000000000000000000000002")
	usdc := common.HexToAddress("0x0000000000000000000000000000000000000003")
	sqrt := floorSqrt(points, usdc)
	if sqrt.Sign() <= 0 || sqrt.BitLen() > 160 {
		t.Fatalf("sqrt %s", sqrt)
	}
	data, err := packInitialize(points, usdc, common.HexToAddress("0x0000000000000000000000000000000000000004"), sqrt)
	if err != nil || len(data) < 4 {
		t.Fatal(err)
	}
	if poolID(points, usdc, common.Address{4}) == (common.Hash{}) {
		t.Fatal("pool id")
	}
}
