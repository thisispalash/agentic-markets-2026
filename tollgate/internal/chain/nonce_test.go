package chain

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestAssignNonceGivesEachSendItsOwnNonce(t *testing.T) {
	addr := common.HexToAddress("0x1111111111111111111111111111111111111111")
	var reads atomic.Int32
	const n = 8
	nonces := make([]uint64, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			nonce, done, err := AssignNonce(context.Background(), addr, func(context.Context) (uint64, error) {
				reads.Add(1)
				return 10, nil
			})
			if err != nil {
				nonces[i] = ^uint64(0)
				return
			}
			done(true)
			nonces[i] = nonce
		}(i)
	}
	close(start)
	wg.Wait()
	if reads.Load() != 1 {
		t.Fatalf("pending nonce reads = %d, want 1", reads.Load())
	}
	seen := map[uint64]bool{}
	for _, nonce := range nonces {
		if nonce < 10 || nonce >= 18 || seen[nonce] {
			t.Fatalf("nonces %v", nonces)
		}
		seen[nonce] = true
	}
}

func TestAssignNonceRereadsAfterAFailedSend(t *testing.T) {
	addr := common.HexToAddress("0x2222222222222222222222222222222222222222")
	var offered atomic.Uint64
	offered.Store(4)
	pending := func(context.Context) (uint64, error) { return offered.Load(), nil }

	nonce, done, err := AssignNonce(context.Background(), addr, pending)
	if err != nil || nonce != 4 {
		t.Fatal(err, nonce)
	}
	done(false)

	nonce, done, err = AssignNonce(context.Background(), addr, pending)
	if err != nil || nonce != 4 {
		t.Fatal(err, nonce)
	}
	done(true)

	nonce, done, err = AssignNonce(context.Background(), addr, pending)
	if err != nil || nonce != 5 {
		t.Fatal(err, nonce)
	}
	done(true)
}
