package pay

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestChallengeOffline(t *testing.T) {
	s := NewSDK("eip155:11155111", "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	body, err := s.Challenge(ctx, PricedOp{
		PayTo:   "0x0000000000000000000000000000000000000001",
		Price:   "$1",
		Network: "eip155:11155111",
		Asset:   "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238",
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
	if !strings.Contains(text, "eip155:11155111") {
		t.Fatalf("network missing: %s", text)
	}
	if !strings.Contains(text, "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238") {
		t.Fatalf("asset missing: %s", text)
	}
	var parsed struct {
		Accepts []struct {
			Extra map[string]any `json:"extra"`
		} `json:"accepts"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Accepts) != 1 || parsed.Accepts[0].Extra["name"] != "USDC" || parsed.Accepts[0].Extra["version"] != "2" {
		t.Fatalf("eip712 domain: %s", text)
	}
}
