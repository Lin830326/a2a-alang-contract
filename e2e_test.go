package a2aalang_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2aclient/agentcard"
	"github.com/a2aproject/a2a-go/v2/a2aext"

	"github.com/Lin830326/a2a-alang-contract/buyer"
	"github.com/Lin830326/a2a-alang-contract/contractext"
	"github.com/Lin830326/a2a-alang-contract/seller"
)

func startTestSeller(t *testing.T) (*seller.Agent, *httptest.Server) {
	t.Helper()
	agent, err := seller.NewAgent(context.Background(), seller.Config{
		SellerID:   "test-seller",
		SpecPath:   "specs/seller_quote.alang",
		Unit:       "seller_quote",
		SecretCost: 6900,
		MinMargin:  700,
	})
	if err != nil {
		t.Fatalf("init test seller: %v", err)
	}
	srv := httptest.NewServer(nil)
	t.Cleanup(srv.Close)
	srv.Config.Handler = agent.NewHTTPHandler(srv.URL + "/invoke")
	return agent, srv
}

func TestNegotiationSAT_OptimalSettlement(t *testing.T) {
	ctx := context.Background()
	sellerAgent, srv := startTestSeller(t)

	out, err := buyer.Negotiate(ctx, srv.URL, buyer.Options{
		BuyerID:     "buyer-sat",
		ContractID:  "c-sat-1",
		SKU:         "SERVO-X1",
		Quantity:    100,
		SpecPath:    "specs/buyer_policy.alang",
		MaxBudget:   8500,
		MaxLeadDays: 10,
	})
	if err != nil {
		t.Fatalf("SAT negotiation failed: %v", err)
	}
	if out.FinalState != a2a.TaskStateCompleted || out.Status != "settled" {
		t.Fatalf("expected settled/COMPLETED, got status=%s state=%s", out.Status, out.FinalState)
	}
	if !out.CertVerified {
		t.Fatalf("expected seller Z3 proof certificate to be verified")
	}
	// Guarantee seller's private secret_cost (6900) NEVER appeared on the wire!
	if strings.Contains(string(out.RawOfferWireBytes), "6900") || strings.Contains(string(out.RawOfferWireBytes), "secret_cost") {
		t.Fatalf("secret leakage detected on A2A wire payload: %s", string(out.RawOfferWireBytes))
	}
	if out.Receipt == nil {
		t.Fatalf("expected signed SettlementReceipt")
	}
	if gotPrice := out.Receipt.AgreedTerms["price"]; gotPrice != float64(7600) {
		t.Fatalf("expected Pareto-optimal price=7600, got %v (%T)", gotPrice, gotPrice)
	}
	if gotLead := out.Receipt.AgreedTerms["lead_days"]; gotLead != float64(5) {
		t.Fatalf("expected Pareto-optimal lead_days=5, got %v (%T)", gotLead, gotLead)
	}
	if err := contractext.VerifySettlement(out.Receipt, sellerAgent.PublicKeyHex()); err != nil {
		t.Fatalf("independent Ed25519 settlement verification failed: %v", err)
	}
}

func TestNegotiationUNSAT_FarkasRefutation(t *testing.T) {
	ctx := context.Background()
	_, srv := startTestSeller(t)

	out, err := buyer.Negotiate(ctx, srv.URL, buyer.Options{
		BuyerID:     "buyer-unsat",
		ContractID:  "c-unsat-1",
		SKU:         "SERVO-X1",
		Quantity:    100,
		SpecPath:    "specs/buyer_policy.alang",
		MaxBudget:   7000,
		MaxLeadDays: 10,
	})
	if err != nil {
		t.Fatalf("UNSAT negotiation failed: %v", err)
	}
	if out.FinalState != a2a.TaskStateRejected || out.Status != "refuted_unsat" {
		t.Fatalf("expected refuted_unsat/REJECTED, got status=%s state=%s", out.Status, out.FinalState)
	}
	if out.FarkasRefutation == nil {
		t.Fatalf("expected FarkasRefutation payload")
	}
	if out.FarkasRefutation.Certificate.ContradictionRHS != "-600" {
		t.Fatalf("expected exact Farkas contradiction_rhs=-600, got %q", out.FarkasRefutation.Certificate.ContradictionRHS)
	}
	if err := contractext.VerifyFarkas(&out.FarkasRefutation.Certificate); err != nil {
		t.Fatalf("pure-Go Farkas verification failed: %v", err)
	}
}

func TestSellerRejectsTamperedLowballProposal(t *testing.T) {
	ctx := context.Background()
	_, srv := startTestSeller(t)

	card, err := agentcard.DefaultResolver.Resolve(ctx, srv.URL)
	if err != nil {
		t.Fatalf("resolve card: %v", err)
	}
	client, err := a2aclient.NewFromCard(ctx, card, a2aclient.WithCallInterceptors(a2aext.NewActivator(contractext.URI)))
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	rfqPart, _ := contractext.NewContractPart(contractext.KindRFQ, contractext.RFQ{
		SKU: "SERVO-X1", Quantity: 10, BuyerID: "cheater", ContractID: "c-cheat-1",
	})
	resp1, err := client.SendMessage(ctx, &a2a.SendMessageRequest{Message: a2a.NewMessage(a2a.MessageRoleUser, rfqPart)})
	if err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}
	task1 := resp1.(*a2a.Task)
	_, rawOffer, _ := contractext.ExtractEnvelope(task1.Status.Message.Parts)
	var offer contractext.ResidualOffer
	_ = json.Unmarshal(rawOffer, &offer)

	// Adversarial buyer tries to sneak in price=7000 AND tries to override secret_cost=1000!
	badPropPart, _ := contractext.NewContractPart(contractext.KindDealProposal, contractext.DealProposal{
		ContractID: "c-cheat-1",
		BuyerID:    "cheater",
		WorldHash:  offer.WorldHash,
		ProposedTerms: map[string]any{
			"price":       7000,
			"lead_days":   5,
			"secret_cost": 1000,
		},
	})
	resp2, err := client.SendMessage(ctx, &a2a.SendMessageRequest{
		Message: a2a.NewMessageForTask(a2a.MessageRoleUser, task1, badPropPart),
	})
	if err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}
	task2 := resp2.(*a2a.Task)
	if task2.Status.State != a2a.TaskStateRejected {
		t.Fatalf("expected seller to REJECT lowball/tampered proposal, got state=%s", task2.Status.State)
	}
}

func TestSellerRejectsForgedFarkasCertificate(t *testing.T) {
	ctx := context.Background()
	_, srv := startTestSeller(t)

	card, err := agentcard.DefaultResolver.Resolve(ctx, srv.URL)
	if err != nil {
		t.Fatalf("resolve card: %v", err)
	}
	client, err := a2aclient.NewFromCard(ctx, card, a2aclient.WithCallInterceptors(a2aext.NewActivator(contractext.URI)))
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	rfqPart, _ := contractext.NewContractPart(contractext.KindRFQ, contractext.RFQ{
		SKU: "SERVO-X1", Quantity: 10, BuyerID: "forger", ContractID: "c-forge-1",
	})
	resp1, err := client.SendMessage(ctx, &a2a.SendMessageRequest{Message: a2a.NewMessage(a2a.MessageRoleUser, rfqPart)})
	if err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}
	task1 := resp1.(*a2a.Task)
	_, rawOffer, _ := contractext.ExtractEnvelope(task1.Status.Message.Parts)
	var offer contractext.ResidualOffer
	_ = json.Unmarshal(rawOffer, &offer)

	// Adversarial buyer sends a mathematically valid Farkas proof that does NOT bind Seller's real -7600 floor!
	forgedPart, _ := contractext.NewContractPart(contractext.KindFarkasRefutation, contractext.FarkasRefutationPayload{
		ContractID: "c-forge-1",
		BuyerID:    "forger",
		WorldHash:  offer.WorldHash,
		UnsatCore:  []string{"FAKE_CORE"},
		Certificate: contractext.FarkasCertificate{
			Theorem:   "forged_unrelated_proof",
			Variables: []string{"u:price"},
			Constraints: []contractext.LinearConstraint{
				{Label: "FAKE_A", Coeffs: map[string]int64{"u:price": 1}, RHS: 1},
				{Label: "FAKE_B", Coeffs: map[string]int64{"u:price": -1}, RHS: -2},
			},
			Multipliers:      []string{"1", "1"},
			ContradictionRHS: "-1",
		},
	})
	resp2, err := client.SendMessage(ctx, &a2a.SendMessageRequest{
		Message: a2a.NewMessageForTask(a2a.MessageRoleUser, task1, forgedPart),
	})
	if err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}
	task2 := resp2.(*a2a.Task)
	if task2.Status.State != a2a.TaskStateFailed {
		t.Fatalf("expected seller to FAIL forged unrelated Farkas proof, got state=%s", task2.Status.State)
	}
}

func TestSellerHandlesPlainTextWithoutExtensionCleanly(t *testing.T) {
	ctx := context.Background()
	_, srv := startTestSeller(t)

	card, err := agentcard.DefaultResolver.Resolve(ctx, srv.URL)
	if err != nil {
		t.Fatalf("resolve card: %v", err)
	}
	// Plain A2A client that does NOT activate contractext.URI and sends plain text.
	client, err := a2aclient.NewFromCard(ctx, card)
	if err != nil {
		t.Fatalf("new plain client: %v", err)
	}
	resp, err := client.SendMessage(ctx, &a2a.SendMessageRequest{
		Message: a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("hello without extension")),
	})
	if err != nil {
		t.Fatalf("plain message send failed: %v", err)
	}
	task := resp.(*a2a.Task)
	if task.Status.State != a2a.TaskStateRejected {
		t.Fatalf("expected REJECTED with extension guidance for non-extension plain text, got %s", task.Status.State)
	}
}
