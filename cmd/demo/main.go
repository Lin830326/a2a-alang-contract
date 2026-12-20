// Command demo spins up a real A2A v1.0 JSON-RPC Seller Server and runs two live
// verifiable contract negotiations from an A2A v1.0 Buyer Client:
//   1. Feasible deal (SAT): Pareto-optimal settlement with 0 LLM tokens & Ed25519 receipt
//   2. Infeasible deal (UNSAT): Zero-Z3-trust algebraic Farkas refutation verified in pure Go
package main

import (
	"context"
	"fmt"
	"log"
	"net/http/httptest"
	"strings"

	"github.com/Lin830326/a2a-alang-contract/buyer"
	"github.com/Lin830326/a2a-alang-contract/contractext"
	"github.com/Lin830326/a2a-alang-contract/seller"
)

func main() {
	ctx := context.Background()

	sellerAgent, err := seller.NewAgent(ctx, seller.Config{
		SellerID:   "acme-parts-seller",
		SpecPath:   "specs/seller_quote.alang",
		Unit:       "seller_quote",
		SecretCost: 6900, // Strictly private — never leaves Seller!
		MinMargin:  700,
	})
	if err != nil {
		log.Fatalf("init seller agent: %v", err)
	}

	var invokeURL string
	srv := httptest.NewServer(nil)
	defer srv.Close()
	invokeURL = srv.URL + "/invoke"
	srv.Config.Handler = sellerAgent.NewHTTPHandler(invokeURL)

	fmt.Printf("=== A2A v1.0 × A-Lang Ω Verifiable Contract Demo ===\n")
	fmt.Printf("Seller A2A Endpoint : %s\n", invokeURL)
	fmt.Printf("Extension URI       : %s\n", contractext.URI)
	fmt.Printf("Seller Ed25519 Pub  : %s...\n\n", sellerAgent.PublicKeyHex()[:16])

	// Scenario 1: Feasible deal (Buyer max_budget=8500 vs Seller floor=6900+700=7600)
	fmt.Println("--- Scenario 1: Feasible Deal (SAT · Secret-Redacted Optimal Settlement) ---")
	outSAT, err := buyer.Negotiate(ctx, srv.URL, buyer.Options{
		BuyerID:     "globex-procurement",
		ContractID:  "po-2026-sat",
		SKU:         "SERVO-X1",
		Quantity:    100,
		SpecPath:    "specs/buyer_policy.alang",
		MaxBudget:   8500,
		MaxLeadDays: 10,
	})
	if err != nil {
		log.Fatalf("Scenario 1 failed: %v", err)
	}
	secretLeaked := strings.Contains(string(outSAT.RawOfferWireBytes), "6900")
	fmt.Printf("Status              : %s (A2A TaskState: %s)\n", outSAT.Status, outSAT.FinalState)
	fmt.Printf("Elapsed             : %v (0 LLM tokens)\n", outSAT.Duration.Round(1e6))
	fmt.Printf("Seller secret_cost  : leaked=%v (strictly redacted on wire)\n", secretLeaked)
	fmt.Printf("Ed25519 Spec Cert   : verified=%v\n", outSAT.CertVerified)
	fmt.Printf("Agreed Terms        : %v\n", outSAT.Receipt.AgreedTerms)
	fmt.Printf("Settlement Digest   : %s...\n\n", outSAT.Receipt.ReceiptDigest[:16])

	// Scenario 2: Infeasible deal (Buyer max_budget=7000 vs Seller floor=7600)
	fmt.Println("--- Scenario 2: Infeasible Deal (UNSAT · Zero-Z3-Trust Farkas Refutation) ---")
	outUNSAT, err := buyer.Negotiate(ctx, srv.URL, buyer.Options{
		BuyerID:     "tight-budget-buyer",
		ContractID:  "po-2026-unsat",
		SKU:         "SERVO-X1",
		Quantity:    100,
		SpecPath:    "specs/buyer_policy.alang",
		MaxBudget:   7000,
		MaxLeadDays: 10,
	})
	if err != nil {
		log.Fatalf("Scenario 2 failed: %v", err)
	}
	fmt.Printf("Status              : %s (A2A TaskState: %s)\n", outUNSAT.Status, outUNSAT.FinalState)
	fmt.Printf("Elapsed             : %v (0 LLM tokens)\n", outUNSAT.Duration.Round(1e6))
	fmt.Printf("UNSAT Core          : %v\n", outUNSAT.FarkasRefutation.UnsatCore)
	fmt.Printf("Farkas Proof        : 0 <= %s < 0 (multipliers=%v, verified in pure Go math/big.Rat)\n",
		outUNSAT.FarkasRefutation.Certificate.ContradictionRHS,
		outUNSAT.FarkasRefutation.Certificate.Multipliers,
	)
}
