package a2aalang_test

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2aclient/agentcard"
	"github.com/a2aproject/a2a-go/v2/a2aext"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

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

func TestNegotiationUNSAT_LeadTimeOnly(t *testing.T) {
	_, srv := startTestSeller(t)

	// The budget covers the price. Only delivery is impossible: 4 days, and the seller needs 5.
	out, err := buyer.Negotiate(context.Background(), srv.URL, buyer.Options{
		BuyerID:     "buyer-urgent",
		ContractID:  "c-unsat-2",
		SpecPath:    "specs/buyer_policy.alang",
		MaxBudget:   8500,
		MaxLeadDays: 4,
	})
	if err != nil {
		t.Fatalf("seller refused an honest refutation: %v", err)
	}
	if out.FinalState != a2a.TaskStateRejected || out.Status != "refuted_unsat" {
		t.Fatalf("expected refuted_unsat/REJECTED, got status=%s state=%s", out.Status, out.FinalState)
	}
	if got := out.FarkasRefutation.Certificate.ContradictionRHS; got != "-1" {
		t.Fatalf("expected contradiction_rhs=-1, got %q", got)
	}
}

func TestSellerFailureKeepsSecretsFromBuyer(t *testing.T) {
	ctx := context.Background()
	keys, err := contractext.NewAlangCLI("").Keygen(ctx)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	// This floor is above the spec's price ceiling, so no quote is possible and `alang cert issue` fails.
	agent, err := seller.NewAgent(ctx, seller.Config{SpecPath: "specs/seller_quote.alang", SecretCost: 49301, KeyPair: keys})
	if err != nil {
		t.Fatalf("init seller: %v", err)
	}
	srvURL := serve(t, agent, agent)

	card, err := agentcard.DefaultResolver.Resolve(ctx, srvURL)
	if err != nil {
		t.Fatalf("resolve card: %v", err)
	}
	client, err := a2aclient.NewFromCard(ctx, card, a2aclient.WithCallInterceptors(a2aext.NewActivator(contractext.URI)))
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	rfqPart, _ := contractext.NewContractPart(contractext.KindRFQ, contractext.RFQ{SKU: "SERVO-X1", Quantity: 1, BuyerID: "b", ContractID: "c"})
	resp, err := client.SendMessage(ctx, &a2a.SendMessageRequest{Message: a2a.NewMessage(a2a.MessageRoleUser, rfqPart)})
	if err != nil {
		t.Fatalf("RFQ failed: %v", err)
	}
	task := resp.(*a2a.Task)
	if task.Status.State != a2a.TaskStateFailed {
		t.Fatalf("expected FAILED, got %s", task.Status.State)
	}
	received, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	for what, secret := range map[string]string{"private key": keys.PrivKey, "secret_cost": "49301", "command line": "--priv", "local path": "alang-cert-issue"} {
		if strings.Contains(string(received), secret) {
			t.Errorf("the buyer received the seller's %s", what)
		}
	}
}

func TestBuyerRejectsQuoteOutsideCertificate(t *testing.T) {
	ctx := context.Background()
	cli := contractext.NewAlangCLI("")
	keys, err := cli.Keygen(ctx)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	higher, err := cli.PartialEval(ctx, "specs/seller_quote.alang", "seller_quote", map[string]any{"secret_cost": 7500})
	if err != nil {
		t.Fatalf("partial-eval: %v", err)
	}
	// addUncertifiedRule puts a second rule into the text and certifies only the first one.
	addUncertifiedRule := func(o *contractext.ResidualOffer) {
		o.ResidualAlang += "(rule hidden (inputs (price (int 1000 100000))) (require (>= price 8200) \"E_HIDDEN\"))\n"
		raw, err := cli.CertIssue(ctx, o.ResidualAlang, keys.PrivKey)
		if err != nil {
			t.Errorf("cert issue: %v", err)
			return
		}
		var certs, first []map[string]any
		_ = json.Unmarshal(raw, &certs)
		for _, c := range certs {
			if c["unit"] == "seller_quote" {
				first = append(first, c)
			}
		}
		o.CertJSON, _ = json.Marshal(first)
		o.Residual, _ = json.Marshal(map[string]any{"unit": "hidden", "unknown_fields": []string{"price"}, "residual_alang": o.ResidualAlang})
		o.WorldHash = ""
	}

	for name, change := range map[string]func(*contractext.ResidualOffer){
		"packet with another text": func(o *contractext.ResidualOffer) { o.Residual = higher.RawJSON },
		"packet and hash of another text": func(o *contractext.ResidualOffer) {
			o.Residual, o.WorldHash = higher.RawJSON, higher.WorldHash
		},
		"packet with a unit that has no certificate": addUncertifiedRule,
		"offer with a unit that has no certificate": func(o *contractext.ResidualOffer) {
			addUncertifiedRule(o)
			o.Unit = "hidden"
		},
	} {
		t.Run(name, func(t *testing.T) {
			agent, err := seller.NewAgent(ctx, seller.Config{SpecPath: "specs/seller_quote.alang", SecretCost: 6900, KeyPair: keys})
			if err != nil {
				t.Fatalf("init seller: %v", err)
			}
			out, err := buyer.Negotiate(ctx, serve(t, agent, cheatingSeller{agent, change}), buyer.Options{
				SpecPath: "specs/buyer_policy.alang", MaxBudget: 8500, MaxLeadDays: 10,
			})
			if err == nil || !strings.Contains(err.Error(), "certificate does not cover") {
				t.Fatalf("the certified price is 7600, but the buyer went on with 8200: out=%+v err=%v", out, err)
			}
		})
	}
}

// cheatingSeller is the honest Agent, except that it changes the offer before it is sent.
type cheatingSeller struct {
	*seller.Agent
	change func(*contractext.ResidualOffer)
}

func (c cheatingSeller) Execute(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		for ev, err := range c.Agent.Execute(ctx, ec) {
			if su, ok := ev.(*a2a.TaskStatusUpdateEvent); ok && su.Status.State == a2a.TaskStateInputRequired {
				_, raw, _ := contractext.ExtractEnvelope(su.Status.Message.Parts)
				var offer contractext.ResidualOffer
				_ = json.Unmarshal(raw, &offer)
				c.change(&offer)
				part, _ := contractext.NewContractPart(contractext.KindResidualOffer, offer)
				su.Status.Message.Parts = a2a.ContentParts{part}
			}
			if !yield(ev, err) {
				return
			}
		}
	}
}

// serve runs executor behind the AgentCard of agent and returns the server's URL.
func serve(t *testing.T, agent *seller.Agent, executor a2asrv.AgentExecutor) string {
	t.Helper()
	srv := httptest.NewServer(nil)
	t.Cleanup(srv.Close)
	mux := http.NewServeMux()
	mux.Handle("/invoke", a2asrv.NewJSONRPCHandler(a2asrv.NewHandler(executor)))
	mux.Handle(a2asrv.WellKnownAgentCardPath, a2asrv.NewStaticAgentCardHandler(agent.AgentCard(srv.URL+"/invoke")))
	srv.Config.Handler = mux
	return srv.URL
}
