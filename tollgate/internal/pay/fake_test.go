package pay

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestChallengeOffline(t *testing.T) {
	s := NewSDK("http://127.0.0.1:1", "eip155:84532", "0x036CbD53842c5426634e7929541eC2318f3dCF7e")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	body, err := s.Challenge(ctx, PricedOp{
		PayTo:   "0x0000000000000000000000000000000000000001",
		Price:   "$1",
		Network: "eip155:84532",
		Asset:   "0x036CbD53842c5426634e7929541eC2318f3dCF7e",
		URL:     "http://127.0.0.1/weather",
		Summary: "Weather",
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "0x0000000000000000000000000000000000000001") {
		t.Fatalf("payTo missing: %s", text)
	}
	if !strings.Contains(text, "eip155:84532") {
		t.Fatalf("network missing: %s", text)
	}
	if !strings.Contains(text, "0x036CbD53842c5426634e7929541eC2318f3dCF7e") {
		t.Fatalf("asset missing: %s", text)
	}
}
