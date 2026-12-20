// Package seller implements an A2A v1.0 JSON-RPC Seller Agent that negotiates
// verifiable contracts without disclosing its private secret_cost.
package seller

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"sync"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/Lin830326/a2a-alang-contract/contractext"
)

// Config configures a Seller Agent's private contract parameters and identity.
type Config struct {
	SellerID   string
	SpecPath   string
	Unit       string
	SecretCost int // Strictly private — NEVER transmitted over A2A
	MinMargin  int // Minimum margin required in specs/seller_quote.alang (default 700)
	KeyPair    *contractext.KeyPair
	CLI        *contractext.AlangCLI
}

type taskSession struct {
	ContractID              string
	BuyerID                 string
	WorldHash               string
	ExpectedFloorConstraint contractext.LinearConstraint
}

// Agent implements a2asrv.AgentExecutor for verifiable A2A contract negotiation.
type Agent struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[a2a.TaskID]taskSession
}

// NewAgent initializes a Seller Agent. If cfg.KeyPair is nil, a fresh Ed25519 keypair is generated.
func NewAgent(ctx context.Context, cfg Config) (*Agent, error) {
	if cfg.CLI == nil {
		cfg.CLI = contractext.NewAlangCLI("")
	}
	if cfg.Unit == "" {
		cfg.Unit = "seller_quote"
	}
	if cfg.SellerID == "" {
		cfg.SellerID = "seller-agent-1"
	}
	if cfg.MinMargin == 0 {
		cfg.MinMargin = 700
	}
	if cfg.KeyPair == nil {
		kp, err := cfg.CLI.Keygen(ctx)
		if err != nil {
			return nil, fmt.Errorf("generate seller ed25519 keypair: %w", err)
		}
		cfg.KeyPair = kp
	}
	return &Agent{
		cfg:      cfg,
		sessions: make(map[a2a.TaskID]taskSession),
	}, nil
}

// PublicKeyHex returns the Seller's 64-hex Ed25519 public key.
func (a *Agent) PublicKeyHex() string {
	return a.cfg.KeyPair.PubKey
}

// AgentCard builds the A2A v1.0 AgentCard advertising the verifiable-contract extension.
func (a *Agent) AgentCard(invokeURL string) *a2a.AgentCard {
	return &a2a.AgentCard{
		Name:        "A-Lang Verifiable Seller Agent",
		Description: "Negotiates B2B supply contracts over A2A v1.0 using secret-redacted Z3 residuals, Ed25519 proof certificates, and pure-Go Farkas refutation verification.",
		SupportedInterfaces: []*a2a.AgentInterface{
			a2a.NewAgentInterface(invokeURL, a2a.TransportProtocolJSONRPC),
		},
		DefaultInputModes:  []string{"application/json", "text/plain"},
		DefaultOutputModes: []string{"application/json", "text/plain"},
		Capabilities: a2a.AgentCapabilities{
			Streaming:  true,
			Extensions: []a2a.AgentExtension{*contractext.Extension},
		},
		Skills: []a2a.AgentSkill{
			{
				ID:          "verifiable_quote_negotiation",
				Name:        "Verifiable Secret-Redacted Quote Negotiation",
				Description: "Issues Z3-verified symbolic residual quotes without disclosing private seller cost, settles valid deals with Ed25519 receipts, and verifies Farkas infeasibility proofs without trusting Z3.",
				Tags:        []string{"a2a", "alang", "z3", "farkas", "contract"},
			},
		},
	}
}

// NewHTTPHandler mounts both the A2A JSON-RPC endpoint (/invoke) and the Well-Known AgentCard endpoint.
func (a *Agent) NewHTTPHandler(invokeURL string) http.Handler {
	reqHandler := a2asrv.NewHandler(a)
	mux := http.NewServeMux()
	mux.Handle("/invoke", a2asrv.NewJSONRPCHandler(reqHandler))
	mux.Handle(a2asrv.WellKnownAgentCardPath, a2asrv.NewStaticAgentCardHandler(a.AgentCard(invokeURL)))
	return mux
}

// Execute handles multi-turn A2A contract negotiation messages.
func (a *Agent) Execute(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		// Activate the verifiable-contract extension when requested by the A2A client.
		if exts, ok := a2asrv.ExtensionsFrom(ctx); ok && exts.Requested(contractext.Extension) {
			exts.Activate(contractext.Extension)
		}

		if ec.StoredTask == nil {
			if !yield(a2a.NewSubmittedTask(ec, ec.Message), nil) {
				return
			}
		}
		if !yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateWorking, nil), nil) {
			return
		}

		if ec.Message == nil {
			yield(failEvent(ec, "missing incoming A2A message"), nil)
			return
		}

		kind, rawPayload, ok := contractext.ExtractEnvelope(ec.Message.Parts)
		if !ok {
			a.deleteSession(ec.TaskID)
			yield(rejectEvent(ec, fmt.Sprintf("this agent requires the A2A extension %s with a structured DataPart envelope (kind: rfq | deal_proposal | farkas_refutation)", contractext.URI)), nil)
			return
		}

		switch kind {
		case contractext.KindRFQ:
			a.handleRFQ(ctx, ec, rawPayload, yield)
		case contractext.KindDealProposal:
			a.handleDealProposal(ctx, ec, rawPayload, yield)
		case contractext.KindFarkasRefutation:
			a.handleFarkasRefutation(ec, rawPayload, yield)
		default:
			yield(failEvent(ec, fmt.Sprintf("unsupported contract message kind: %q", kind)), nil)
		}
	}
}

// Cancel handles A2A task cancellation cleanly.
func (a *Agent) Cancel(_ context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		a.mu.Lock()
		delete(a.sessions, ec.TaskID)
		a.mu.Unlock()
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCanceled, nil), nil)
	}
}

func (a *Agent) handleRFQ(ctx context.Context, ec *a2asrv.ExecutorContext, raw json.RawMessage, yield func(a2a.Event, error) bool) {
	var rfq contractext.RFQ
	if err := json.Unmarshal(raw, &rfq); err != nil {
		yield(failEvent(ec, fmt.Sprintf("invalid RFQ payload: %v", err)), nil)
		return
	}

	// Step 1: Fold private secret_cost locally via `alang a2a partial-eval --redact-known`.
	residual, err := a.cfg.CLI.PartialEval(ctx, a.cfg.SpecPath, a.cfg.Unit, map[string]any{
		"secret_cost": a.cfg.SecretCost,
	})
	if err != nil {
		yield(failEvent(ec, fmt.Sprintf("partial-eval failed: %v", err)), nil)
		return
	}

	// Step 2: Issue an Ed25519-signed Z3 Proof Certificate over the redacted residual spec.
	certJSON, err := a.cfg.CLI.CertIssue(ctx, residual.ResidualAlang, a.cfg.KeyPair.PrivKey)
	if err != nil {
		yield(failEvent(ec, fmt.Sprintf("cert issue failed: %v", err)), nil)
		return
	}

	if rfq.ContractID == "" {
		rfq.ContractID = string(ec.TaskID)
	}
	floorPrice := int64(a.cfg.SecretCost + a.cfg.MinMargin)
	a.mu.Lock()
	a.sessions[ec.TaskID] = taskSession{
		ContractID: rfq.ContractID,
		BuyerID:    rfq.BuyerID,
		WorldHash:  residual.WorldHash,
		ExpectedFloorConstraint: contractext.LinearConstraint{
			Label:  "E_BELOW_MIN_MARGIN",
			Coeffs: map[string]int64{"u:price": -1},
			RHS:    -floorPrice,
		},
	}
	a.mu.Unlock()

	offer := contractext.ResidualOffer{
		ContractID:    rfq.ContractID,
		SellerID:      a.cfg.SellerID,
		Unit:          a.cfg.Unit,
		Residual:      residual.RawJSON,
		ResidualAlang: residual.ResidualAlang,
		WorldHash:     residual.WorldHash,
		CertJSON:      certJSON,
		SellerPubKey:  a.cfg.KeyPair.PubKey,
	}
	offerPart, err := contractext.NewContractPart(contractext.KindResidualOffer, offer)
	if err != nil {
		yield(failEvent(ec, fmt.Sprintf("encode residual offer: %v", err)), nil)
		return
	}

	msg := a2a.NewMessageForTask(
		a2a.MessageRoleAgent,
		ec,
		a2a.NewTextPart("Issued secret-redacted Z3 residual quote and Ed25519 proof certificate. Please reply with a deal_proposal or farkas_refutation."),
		offerPart,
	)
	yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateInputRequired, msg), nil)
}

func (a *Agent) handleDealProposal(ctx context.Context, ec *a2asrv.ExecutorContext, raw json.RawMessage, yield func(a2a.Event, error) bool) {
	var prop contractext.DealProposal
	if err := json.Unmarshal(raw, &prop); err != nil {
		yield(failEvent(ec, fmt.Sprintf("invalid deal_proposal payload: %v", err)), nil)
		return
	}

	a.mu.Lock()
	sess, exists := a.sessions[ec.TaskID]
	a.mu.Unlock()
	if !exists {
		yield(failEvent(ec, "no active negotiation session for task"), nil)
		return
	}
	if prop.WorldHash != sess.WorldHash {
		a.deleteSession(ec.TaskID)
		yield(rejectEvent(ec, "world_hash mismatch: proposal does not match active residual quote"), nil)
		return
	}

	// Independently verify Buyer's proposed terms against Seller's real secret_cost using
	// deterministic `alang run` (zero LLM tokens, zero trust in Buyer's solver).
	evalInput := map[string]any{
		"secret_cost": a.cfg.SecretCost,
	}
	for k, v := range prop.ProposedTerms {
		if k == "secret_cost" {
			continue // Never allow peer input to override seller's private secret_cost!
		}
		evalInput[k] = v
	}

	runRes, err := a.cfg.CLI.RunRule(ctx, a.cfg.SpecPath, a.cfg.Unit, evalInput)
	if err != nil {
		a.deleteSession(ec.TaskID)
		yield(failEvent(ec, fmt.Sprintf("seller rule execution error: %v", err)), nil)
		return
	}
	if !runRes.OK {
		a.deleteSession(ec.TaskID)
		yield(rejectEvent(ec, fmt.Sprintf("proposal rejected by seller contract %q: terms violate seller invariants", a.cfg.Unit)), nil)
		return
	}

	receipt := &contractext.SettlementReceipt{
		ContractID:   sess.ContractID,
		SellerID:     a.cfg.SellerID,
		BuyerID:      sess.BuyerID,
		WorldHash:    sess.WorldHash,
		AgreedTerms:  prop.ProposedTerms,
		VerifiedByVM: true,
	}
	if err := contractext.SignSettlement(receipt, a.cfg.KeyPair.PrivKey); err != nil {
		yield(failEvent(ec, fmt.Sprintf("sign settlement receipt: %v", err)), nil)
		return
	}

	receiptPart, err := contractext.NewContractPart(contractext.KindSettlementReceipt, receipt)
	if err != nil {
		yield(failEvent(ec, fmt.Sprintf("encode settlement receipt: %v", err)), nil)
		return
	}

	artEv := a2a.NewArtifactEvent(ec, receiptPart)
	artEv.Artifact.Name = "verifiable-settlement-receipt"
	artEv.Artifact.Description = "Ed25519-signed settlement receipt verified against seller's private A-Lang contract."
	if !yield(artEv, nil) {
		return
	}

	a.mu.Lock()
	delete(a.sessions, ec.TaskID)
	a.mu.Unlock()

	doneMsg := a2a.NewMessageForTask(
		a2a.MessageRoleAgent,
		ec,
		a2a.NewTextPart(fmt.Sprintf("Deal settled and signed (digest %s).", receipt.ReceiptDigest[:12])),
	)
	yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, doneMsg), nil)
}

func (a *Agent) handleFarkasRefutation(ec *a2asrv.ExecutorContext, raw json.RawMessage, yield func(a2a.Event, error) bool) {
	var ref contractext.FarkasRefutationPayload
	if err := json.Unmarshal(raw, &ref); err != nil {
		yield(failEvent(ec, fmt.Sprintf("invalid farkas_refutation payload: %v", err)), nil)
		return
	}

	a.mu.Lock()
	sess, exists := a.sessions[ec.TaskID]
	a.mu.Unlock()
	if !exists {
		yield(failEvent(ec, "no active negotiation session for task"), nil)
		return
	}
	if ref.WorldHash != sess.WorldHash {
		a.deleteSession(ec.TaskID)
		yield(failEvent(ec, "world_hash mismatch on Farkas refutation"), nil)
		return
	}

	// Zero-Z3-trust algebraic verification in pure Go math/big.Rat!
	// Also proves the refutation actively binds Seller's real residual floor constraint.
	if err := contractext.VerifyFarkasBindsConstraint(&ref.Certificate, sess.ExpectedFloorConstraint); err != nil {
		a.deleteSession(ec.TaskID)
		yield(failEvent(ec, fmt.Sprintf("invalid Farkas refutation certificate: %v", err)), nil)
		return
	}

	refPart, err := contractext.NewContractPart(contractext.KindFarkasRefutation, ref)
	if err != nil {
		yield(failEvent(ec, fmt.Sprintf("encode verified refutation artifact: %v", err)), nil)
		return
	}
	artEv := a2a.NewArtifactEvent(ec, refPart)
	artEv.Artifact.Name = "verified-farkas-refutation"
	artEv.Artifact.Description = "Algebraically verified Farkas dual infeasibility proof (0-Z3-trust pure Go math/big.Rat)."
	if !yield(artEv, nil) {
		return
	}

	a.mu.Lock()
	delete(a.sessions, ec.TaskID)
	a.mu.Unlock()

	msg := a2a.NewMessageForTask(
		a2a.MessageRoleAgent,
		ec,
		a2a.NewTextPart(fmt.Sprintf("Farkas infeasibility proof verified (0 <= %s < 0); deal mathematically closed as infeasible.", ref.Certificate.ContradictionRHS)),
	)
	yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateRejected, msg), nil)
}

func (a *Agent) deleteSession(id a2a.TaskID) {
	a.mu.Lock()
	delete(a.sessions, id)
	a.mu.Unlock()
}

func failEvent(ec *a2asrv.ExecutorContext, reason string) *a2a.TaskStatusUpdateEvent {
	return a2a.NewStatusUpdateEvent(ec, a2a.TaskStateFailed, a2a.NewMessageForTask(a2a.MessageRoleAgent, ec, a2a.NewTextPart(reason)))
}

func rejectEvent(ec *a2asrv.ExecutorContext, reason string) *a2a.TaskStatusUpdateEvent {
	return a2a.NewStatusUpdateEvent(ec, a2a.TaskStateRejected, a2a.NewMessageForTask(a2a.MessageRoleAgent, ec, a2a.NewTextPart(reason)))
}
