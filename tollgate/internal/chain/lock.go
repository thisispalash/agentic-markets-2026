package chain

import (
	"context"
	"sync"

	"github.com/ethereum/go-ethereum/common"
)

// nonceSlot is the next unused nonce for one sending account.
// The facilitator and the clerk share it when they use the same key.
// The lock covers allocation and broadcast, not the receipt wait.
type nonceSlot struct {
	mu    sync.Mutex
	next  uint64
	known bool
}

var nonceSlots sync.Map

// AssignNonce returns the next nonce for addr.
// Call done(true) after the node accepts the transaction, or done(false) if it did not.
// The slot stays locked until done runs, so a failed send cannot leave a hole.
func AssignNonce(ctx context.Context, addr common.Address, pending func(context.Context) (uint64, error)) (uint64, func(sent bool), error) {
	v, _ := nonceSlots.LoadOrStore(addr, new(nonceSlot))
	slot := v.(*nonceSlot)
	slot.mu.Lock()
	if !slot.known {
		n, err := pending(ctx)
		if err != nil {
			slot.mu.Unlock()
			return 0, nil, err
		}
		slot.next = n
		slot.known = true
	}
	nonce := slot.next
	return nonce, func(sent bool) {
		if sent {
			slot.next++
		} else {
			slot.known = false
		}
		slot.mu.Unlock()
	}, nil
}
