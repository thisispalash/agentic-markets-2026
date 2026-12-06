package chain

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestBurnedTopic(t *testing.T) {
	want := crypto.Keccak256Hash([]byte("Burned(bytes32,address,uint256,uint256)"))
	if BurnedTopic != want {
		t.Fatalf("topic %s", BurnedTopic.Hex())
	}
	if BurnedTopic != common.HexToHash("0x3187123ab5e689048d13e73f57109981a73f794e6be438986401ebfd9e940f9a") {
		t.Fatal(BurnedTopic.Hex())
	}
	ev, ok := parsedABI.Events["Burned"]
	if !ok {
		t.Fatal("missing Burned event")
	}
	if ev.ID != BurnedTopic {
		t.Fatalf("event id %s", ev.ID.Hex())
	}
}

func TestABIPacks(t *testing.T) {
	if _, err := parsedABI.Pack("quote", big.NewInt(1)); err != nil {
		t.Fatal(err)
	}
	id := [32]byte{1}
	if _, err := parsedABI.Pack("account", id, common.Address{2}, big.NewInt(3), big.NewInt(4), big.NewInt(5)); err != nil {
		t.Fatal(err)
	}
	if _, err := parsedABI.Pack("mint", id, common.Address{2}, big.NewInt(5)); err != nil {
		t.Fatal(err)
	}
	if _, err := parsedABI.Pack("harvest", common.Address{2}); err != nil {
		t.Fatal(err)
	}
	if _, err := parsedABI.Pack("setCustomer", common.Address{2}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := parsedABI.Pack("seed", big.NewInt(5)); err != nil {
		t.Fatal(err)
	}
}
