// Package buyer implements an A2A v1.0 Client that discovers the Seller's AgentCard,
// activates the verifiable-contract extension, verifies the Seller's Ed25519 Z3 certificate,
// solves for the Pareto-optimal deal locally, or emits a zero-Z3-trust Farkas refutation proof.
package buyer

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2aclient/agentcard"
	"github.com/a2aproject/a2a-go/v2/a2aext"

	"github.com/Lin830326/a2a-alang-contract/contractext"
)

// Options configures a Buyer Agent negotiation run.
type Options struct {
	BuyerID       string
	ContractID    string
	SKU           string
	Quantity      int
	SpecPath      string
	Unit          string
	MaxBudget     int // Strictly private — NEVER sent to Seller directly
	MaxLeadDays   int // Strictly private — NEVER sent to Seller directly
	CLI           *contractext.AlangCLI
}

// Outcome captures the complete verifiable transcript and artifacts of an A2A negotiation.
type Outcome struct {
	TaskID            a2a.TaskID
	FinalState        a2a.TaskState
	Status            string // "settled" or "refuted_unsat"
	Duration          time.Duration
	Offer             *contractext.ResidualOffer
	CertVerified      bool
	Receipt           *contractext.SettlementReceipt
	FarkasRefutation  *contractext.FarkasRefutationPayload
	RawOfferWireBytes []byte // Captured wire payload for secret-leakage assertions in tests
}

// Negotiate executes a complete end-to-end A2A v1.0 contract negotiation against cardURL.
func Negotiate(ctx context.Context, cardURL string, opts Options) (*Outcome, error) {
	start := time.Now()
	if opts.CLI == nil {
		opts.CLI = contractext.NewAlangCLI("")
	}
	if opts.Unit == "" {
		opts.Unit = "buyer_policy"
	}
	if opts.BuyerID == "" {
		opts.BuyerID = "buyer-agent-1"
	}
	if opts.ContractID == "" {
		opts.ContractID = "rfq-2026-001"
	}

	// 1. Resolve Seller's AgentCard and verify verifiable-contract extension support.
	card, err := agentcard.DefaultResolver.Resolve(ctx, cardURL)
	if err != nil {
		return nil, fmt.Errorf("resolve seller AgentCard: %w", err)
	}
	if !contractext.CardSupports(card) {
		return nil, fmt.Errorf("seller AgentCard does not advertise extension %s", contractext.URI)
	}

	// 2. Create A2A Client (a2aproject/a2a-go/v2) with a2aext.NewActivator requesting our extension URI.
	activator := a2aext.NewActivator(contractext.URI)
	client, err := a2aclient.NewFromCard(ctx, card, a2aclient.WithCallInterceptors(activator))
	if err != nil {
		return nil, fmt.Errorf("create A2A client: %w", err)
	}

	// 3. Turn 1: Send structured RFQ to Seller.
	rfqPart, err := contractext.NewContractPart(contractext.KindRFQ, contractext.RFQ{
		SKU:        opts.SKU,
		Quantity:   opts.Quantity,
		BuyerID:    opts.BuyerID,
		ContractID: opts.ContractID,
	})
	if err != nil {
		return nil, err
	}
	task, err := sendExpectTask(ctx, client, a2a.NewMessage(a2a.MessageRoleUser, rfqPart))
	if err != nil {
		return nil, fmt.Errorf("turn 1 RFQ failed: %w", err)
	}
	if task.Status.State != a2a.TaskStateInputRequired || task.Status.Message == nil {
		return nil, fmt.Errorf("expected TaskStateInputRequired with residual offer, got state=%s", task.Status.State)
	}

	kind, rawOffer, ok := contractext.ExtractEnvelope(task.Status.Message.Parts)
	if !ok || kind != contractext.KindResidualOffer {
		return nil, fmt.Errorf("expected %s envelope, got kind=%q", contractext.KindResidualOffer, kind)
	}
	var offer contractext.ResidualOffer
	if err := json.Unmarshal(rawOffer, &offer); err != nil {
		return nil, fmt.Errorf("decode residual_offer: %w", err)
	}

	// 4. Independently verify Seller's Ed25519-signed Z3 Proof Certificate!
	certRes, err := opts.CLI.CertVerify(ctx, offer.ResidualAlang, offer.CertJSON, offer.SellerPubKey)
	if err != nil {
		return nil, fmt.Errorf("verify seller proof certificate: %w", err)
	}
	if !certRes.OK || !certRes.IntegrityOK || !certRes.SignatureVerified {
		return nil, fmt.Errorf("seller proof certificate rejected: ok=%v integrity=%v sig=%v", certRes.OK, certRes.IntegrityOK, certRes.SignatureVerified)
	}

	residual, err := offer.CertifiedResidual(certRes)
	if err != nil {
		return nil, fmt.Errorf("seller offer rejected: %w", err)
	}

	// 5. Solve Buyer's private policy + Seller's redacted residual locally via Z3 (0 LLM tokens).
	buyerKnown := map[string]any{
		"max_budget":    opts.MaxBudget,
		"max_lead_days": opts.MaxLeadDays,
	}
	solveRes, err := opts.CLI.Solve(
		ctx,
		opts.SpecPath,
		opts.Unit,
		buyerKnown,
		residual,
		map[string]string{"price": "minimize", "lead_days": "minimize"},
		[]string{"price", "lead_days"},
	)
	if err != nil {
		return nil, fmt.Errorf("local alang solve failed: %w", err)
	}

	outcome := &Outcome{
		TaskID:            task.ID,
		Offer:             &offer,
		CertVerified:      true,
		RawOfferWireBytes: rawOffer,
	}

	// 6a. SAT branch: propose Pareto-optimal terms and verify Seller's signed SettlementReceipt Artifact.
	if solveRes.OK {
		propPart, err := contractext.NewContractPart(contractext.KindDealProposal, contractext.DealProposal{
			ContractID:    opts.ContractID,
			BuyerID:       opts.BuyerID,
			WorldHash:     offer.WorldHash,
			ProposedTerms: solveRes.PublicProposal,
		})
		if err != nil {
			return nil, err
		}
		finalTask, err := sendExpectTask(ctx, client, a2a.NewMessageForTask(a2a.MessageRoleUser, task, propPart))
		if err != nil {
			return nil, fmt.Errorf("turn 2 deal_proposal failed: %w", err)
		}
		outcome.FinalState = finalTask.Status.State
		outcome.Duration = time.Since(start)
		if finalTask.Status.State != a2a.TaskStateCompleted {
			return outcome, fmt.Errorf("seller did not complete deal: state=%s", finalTask.Status.State)
		}

		receipt, err := extractReceiptArtifact(finalTask)
		if err != nil {
			return outcome, err
		}
		if err := contractext.VerifySettlement(receipt, offer.SellerPubKey); err != nil {
			return outcome, fmt.Errorf("invalid seller settlement signature: %w", err)
		}
		outcome.Status = "settled"
		outcome.Receipt = receipt
		return outcome, nil
	}

	// 6b. UNSAT branch: fold Buyer's constraints locally and generate a standalone Farkas dual proof!
	buyerResidual, err := opts.CLI.PartialEval(ctx, opts.SpecPath, opts.Unit, buyerKnown)
	if err != nil {
		return nil, fmt.Errorf("buyer partial-eval for refutation failed: %w", err)
	}
	farkasCert, err := opts.CLI.Refute(ctx, buyerResidual.ResidualAlang, opts.Unit, residual)
	if err != nil {
		return nil, fmt.Errorf("alang a2a refute failed: %w", err)
	}
	if err := contractext.VerifyFarkas(farkasCert); err != nil {
		return nil, fmt.Errorf("local pure-Go Farkas self-check failed: %w", err)
	}

	refPayload := contractext.FarkasRefutationPayload{
		ContractID:  opts.ContractID,
		BuyerID:     opts.BuyerID,
		WorldHash:   offer.WorldHash,
		UnsatCore:   solveRes.UnsatCore,
		Certificate: *farkasCert,
	}
	refPart, err := contractext.NewContractPart(contractext.KindFarkasRefutation, refPayload)
	if err != nil {
		return nil, err
	}
	finalTask, err := sendExpectTask(ctx, client, a2a.NewMessageForTask(a2a.MessageRoleUser, task, refPart))
	if err != nil {
		return nil, fmt.Errorf("turn 2 farkas_refutation failed: %w", err)
	}
	outcome.FinalState = finalTask.Status.State
	outcome.Duration = time.Since(start)
	if finalTask.Status.State != a2a.TaskStateRejected {
		return outcome, fmt.Errorf("seller did not accept Farkas refutation cleanly: state=%s", finalTask.Status.State)
	}
	if !hasRefutationArtifact(finalTask) {
		return outcome, fmt.Errorf("rejected task missing verified %s artifact", contractext.KindFarkasRefutation)
	}
	outcome.Status = "refuted_unsat"
	outcome.FarkasRefutation = &refPayload
	return outcome, nil
}

func hasRefutationArtifact(task *a2a.Task) bool {
	for _, art := range task.Artifacts {
		kind, _, ok := contractext.ExtractEnvelope(art.Parts)
		if ok && kind == contractext.KindFarkasRefutation {
			return true
		}
	}
	return false
}

func sendExpectTask(ctx context.Context, client *a2aclient.Client, msg *a2a.Message) (*a2a.Task, error) {
	resp, err := client.SendMessage(ctx, &a2a.SendMessageRequest{Message: msg})
	if err != nil {
		return nil, err
	}
	task, ok := resp.(*a2a.Task)
	if !ok {
		return nil, fmt.Errorf("expected *a2a.Task response, got %T", resp)
	}
	return task, nil
}

func extractReceiptArtifact(task *a2a.Task) (*contractext.SettlementReceipt, error) {
	for _, art := range task.Artifacts {
		kind, raw, ok := contractext.ExtractEnvelope(art.Parts)
		if ok && kind == contractext.KindSettlementReceipt {
			var r contractext.SettlementReceipt
			if err := json.Unmarshal(raw, &r); err != nil {
				return nil, fmt.Errorf("decode settlement_receipt artifact: %w", err)
			}
			return &r, nil
		}
	}
	return nil, fmt.Errorf("completed task missing %s artifact", contractext.KindSettlementReceipt)
}
