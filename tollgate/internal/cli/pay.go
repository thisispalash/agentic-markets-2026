package cli

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	x402 "github.com/x402-foundation/x402/go/v2"
	x402http "github.com/x402-foundation/x402/go/v2/http"
	evmclient "github.com/x402-foundation/x402/go/v2/mechanisms/evm/exact/client"
	evmsigners "github.com/x402-foundation/x402/go/v2/signers/evm"

	// Registers Circle USDC on Ethereum Sepolia. The SDK has no built-in entry.
	_ "tollgate/internal/pay"
)

func cmdPay(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(stderr, "pay requires a URL")
		return 2
	}
	key := os.Getenv("TOLLGATE_PAYER_KEY")
	if key == "" {
		key = os.Getenv("TOLLGATE_CLERK_KEY")
	}
	if key == "" {
		var err error
		key, err = promptSecret(stderr, "Private key")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	signer, err := evmsigners.NewClientSignerFromPrivateKey(key)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	core := x402.Newx402Client().Register("eip155:*", evmclient.NewExactEvmScheme(signer, nil))
	httpClient := x402http.WrapHTTPClientWithPayment(&http.Client{Timeout: 3 * time.Minute}, x402http.Newx402HTTPClient(core))
	fmt.Fprintf(stderr, "paying %s\nfrom %s\n", args[0], signer.Address())
	resp, err := httpClient.Get(args[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "HTTP %d\n%s\n", resp.StatusCode, body)
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
