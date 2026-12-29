// Package contractext implements an A2A v1.0 protocol extension for
// secret-redacted Z3 symbolic residual negotiation, Ed25519 proof certificates,
// and zero-Z3-trust Farkas dual refutation powered by A-Lang Omega.
package contractext

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

// URI is the unique A2A v1.0 extension URI advertised in AgentCard.Capabilities.Extensions
// and activated via a2aext.NewActivator(contractext.URI).
const URI = "https://lin830326.github.io/alang/extensions/verifiable-contract/v1"

// Extension is the AgentExtension capability descriptor advertised by compliant A2A servers.
var Extension = &a2a.AgentExtension{
	URI:         URI,
	Description: "Secret-redacted Z3 symbolic residual negotiation, Ed25519 proof certificates, and zero-Z3-trust Farkas dual refutation.",
	Required:    false,
	Params: map[string]any{
		"spec_language": "alang-omega",
		"proof_system":  "z3-compile-time+farkas-exact-rational",
		"signature":     "ed25519",
	},
}

// Message kinds carried inside A2A DataParts tagged with URI metadata.
const (
	KindRFQ               = "rfq"
	KindResidualOffer     = "residual_offer"
	KindDealProposal      = "deal_proposal"
	KindSettlementReceipt = "settlement_receipt"
	KindFarkasRefutation  = "farkas_refutation"
)

// Envelope wraps every typed contract payload transmitted inside an A2A DataPart.
type Envelope struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

// RFQ is Turn 1 sent by the Buyer Agent to request a secret-redacted symbolic residual offer.
type RFQ struct {
	SKU        string `json:"sku"`
	Quantity   int    `json:"quantity"`
	BuyerID    string `json:"buyer_id"`
	ContractID string `json:"contract_id"`
}

// ResidualOffer is Turn 1's response from the Seller Agent (TaskStateInputRequired).
// Notice that the seller's private secret_cost is NEVER included anywhere in this payload.
type ResidualOffer struct {
	ContractID    string          `json:"contract_id"`
	SellerID      string          `json:"seller_id"`
	Unit          string          `json:"unit"`
	Residual      json.RawMessage `json:"residual"`       // Raw JSON from `alang a2a partial-eval --redact-known`
	ResidualAlang string          `json:"residual_alang"` // Redacted human-readable .alang residual
	WorldHash     string          `json:"world_hash"`
	CertJSON      json.RawMessage `json:"cert_json"`      // Ed25519-signed Z3 Proof Certificate from `alang cert issue`
	SellerPubKey  string          `json:"seller_pub_key"` // 64-hex Ed25519 public key
}

// CertifiedResidual returns the residual packet to solve with. The certificate covers only the text and
// the units it was issued for, so a packet with another text or unit is refused.
func (o *ResidualOffer) CertifiedResidual(cert *CertVerifyResult) (json.RawMessage, error) {
	var packet ResidualResult
	if err := json.Unmarshal(o.Residual, &packet); err != nil {
		return nil, fmt.Errorf("decode residual packet: %w", err)
	}
	hasCert := slices.ContainsFunc(cert.Results, func(r CertUnitResult) bool { return r.OK && r.Unit == o.Unit })
	if !hasCert || packet.Unit != o.Unit || packet.ResidualAlang != o.ResidualAlang || packet.WorldHash != o.WorldHash {
		return nil, errors.New("the certificate does not cover the residual packet")
	}
	// Encode the checked fields again, so that alang reads nothing else from the peer's packet.
	return json.Marshal(packet)
}

// DealProposal is Turn 2a sent by the Buyer Agent when Z3 finds a Pareto-optimal feasible deal.
type DealProposal struct {
	ContractID    string         `json:"contract_id"`
	BuyerID       string         `json:"buyer_id"`
	WorldHash     string         `json:"world_hash"`
	ProposedTerms map[string]any `json:"proposed_terms"` // e.g. {"price": 7600, "lead_days": 5}
}

// SettlementReceipt is the final binding A2A Artifact emitted by Seller on TaskStateCompleted.
type SettlementReceipt struct {
	ContractID    string         `json:"contract_id"`
	SellerID      string         `json:"seller_id"`
	BuyerID       string         `json:"buyer_id"`
	WorldHash     string         `json:"world_hash"`
	AgreedTerms   map[string]any `json:"agreed_terms"`
	VerifiedByVM  bool           `json:"verified_by_vm"`
	ReceiptDigest string         `json:"receipt_digest"` // SHA-256 over canonical receipt body
	SellerPubKey  string         `json:"seller_pub_key"`
	SignatureHex  string         `json:"signature_hex"` // Ed25519 signature over ReceiptDigest
}

// FarkasRefutationPayload is Turn 2b sent by the Buyer Agent when local solve is UNSAT.
// Seller verifies Certificate in pure Go arithmetic (math/big.Rat) with ZERO Z3 trust.
type FarkasRefutationPayload struct {
	ContractID  string            `json:"contract_id"`
	BuyerID     string            `json:"buyer_id"`
	WorldHash   string            `json:"world_hash"`
	UnsatCore   []string          `json:"unsat_core"`
	Certificate FarkasCertificate `json:"certificate"`
}

// CardSupports reports whether card advertises this verifiable-contract extension URI.
func CardSupports(card *a2a.AgentCard) bool {
	if card == nil {
		return false
	}
	for _, ext := range card.Capabilities.Extensions {
		if ext.URI == URI {
			return true
		}
	}
	return false
}

// NewContractPart encodes a typed payload into an A2A DataPart tagged with the extension URI.
func NewContractPart(kind string, payload any) (*a2a.Part, error) {
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal %s payload: %w", kind, err)
	}
	// Convert to map[string]any so a2a-go JSON-RPC marshaling preserves clean JSON objects.
	var payloadMap any
	if err := json.Unmarshal(rawPayload, &payloadMap); err != nil {
		return nil, fmt.Errorf("normalize %s payload: %w", kind, err)
	}
	part := a2a.NewDataPart(map[string]any{
		"kind":    kind,
		"payload": payloadMap,
	})
	part.MediaType = "application/json"
	part.SetMeta(URI, map[string]any{"kind": kind})
	return part, nil
}

// ExtractEnvelope locates and decodes the first contract extension DataPart from parts.
func ExtractEnvelope(parts a2a.ContentParts) (string, json.RawMessage, bool) {
	for _, p := range parts {
		if p == nil {
			continue
		}
		data := p.Data()
		if data == nil {
			continue
		}
		// Prefer parts explicitly tagged with our extension URI, or containing our envelope shape.
		raw, err := json.Marshal(data)
		if err != nil {
			continue
		}
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil || env.Kind == "" || len(env.Payload) == 0 {
			continue
		}
		if _, tagged := p.Metadata[URI]; tagged || isKnownKind(env.Kind) {
			return env.Kind, env.Payload, true
		}
	}
	return "", nil, false
}

func isKnownKind(k string) bool {
	switch k {
	case KindRFQ, KindResidualOffer, KindDealProposal, KindSettlementReceipt, KindFarkasRefutation:
		return true
	default:
		return false
	}
}

// canonicalReceiptHash computes a deterministic SHA-256 digest over the settlement terms.
func canonicalReceiptHash(r *SettlementReceipt) (string, error) {
	body := struct {
		ContractID   string         `json:"contract_id"`
		SellerID     string         `json:"seller_id"`
		BuyerID      string         `json:"buyer_id"`
		WorldHash    string         `json:"world_hash"`
		AgreedTerms  map[string]any `json:"agreed_terms"`
		VerifiedByVM bool           `json:"verified_by_vm"`
	}{
		ContractID:   r.ContractID,
		SellerID:     r.SellerID,
		BuyerID:      r.BuyerID,
		WorldHash:    r.WorldHash,
		AgreedTerms:  r.AgreedTerms,
		VerifiedByVM: r.VerifiedByVM,
	}
	canonical, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// SignSettlement populates ReceiptDigest, SellerPubKey, and SignatureHex using a 128-hex Ed25519 private key.
func SignSettlement(r *SettlementReceipt, privKeyHex string) error {
	privBytes, err := hex.DecodeString(privKeyHex)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return fmt.Errorf("invalid ed25519 private key hex")
	}
	digest, err := canonicalReceiptHash(r)
	if err != nil {
		return err
	}
	priv := ed25519.PrivateKey(privBytes)
	pub := priv.Public().(ed25519.PublicKey)
	sig := ed25519.Sign(priv, []byte(digest))
	r.ReceiptDigest = digest
	r.SellerPubKey = hex.EncodeToString(pub)
	r.SignatureHex = hex.EncodeToString(sig)
	return nil
}

// VerifySettlement verifies the Ed25519 signature and canonical SHA-256 digest of a SettlementReceipt
// against expectedPubKeyHex using Go's standard library only.
func VerifySettlement(r *SettlementReceipt, expectedPubKeyHex string) error {
	if r == nil {
		return fmt.Errorf("nil settlement receipt")
	}
	if expectedPubKeyHex != "" && r.SellerPubKey != expectedPubKeyHex {
		return fmt.Errorf("settlement pubkey mismatch: got %s, want %s", r.SellerPubKey, expectedPubKeyHex)
	}
	digest, err := canonicalReceiptHash(r)
	if err != nil {
		return err
	}
	if r.ReceiptDigest != digest {
		return fmt.Errorf("settlement digest mismatch: got %s, computed %s", r.ReceiptDigest, digest)
	}
	pubBytes, err := hex.DecodeString(r.SellerPubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid ed25519 public key")
	}
	sigBytes, err := hex.DecodeString(r.SignatureHex)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("invalid ed25519 signature")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), []byte(digest), sigBytes) {
		return fmt.Errorf("ed25519 settlement signature verification failed")
	}
	return nil
}
