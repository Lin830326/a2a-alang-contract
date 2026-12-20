# a2a-alang-contract

**Verifiable, secret-redacted multi-agent contract negotiation as an official [A2A v1.0](https://a2a-protocol.org) Extension in Go — powered by [`a2aproject/a2a-go/v2`](https://github.com/a2aproject/a2a-go) and [`A-Lang Ω`](https://github.com/Lin830326/alang).**

[![CI](https://github.com/Lin830326/a2a-alang-contract/actions/workflows/ci.yml/badge.svg)](https://github.com/Lin830326/a2a-alang-contract/actions/workflows/ci.yml)
[![Latest Release](https://img.shields.io/github/v/release/Lin830326/a2a-alang-contract?color=0b7285)](https://github.com/Lin830326/a2a-alang-contract/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![A2A Protocol](https://img.shields.io/badge/A2A-v1.0%20Extension-4285F4)](contractext/extension.go)
[![A-Lang Omega](https://img.shields.io/badge/Spec-A--Lang%20%CE%A9%20v2.4%2B%20%2B%20Z3-118d4f)](https://github.com/Lin830326/alang)
[![License](https://img.shields.io/badge/License-Apache--2.0-blue)](LICENSE)

> **Give this to your coding agent** (Claude Code, Cursor, Codex, Antigravity, Gemini CLI):  
> Clone `a2a-alang-contract`, verify `alang --version` (`>= 2.4.1`) and Go `>= 1.26`, then run `go test -v ./...` and `go run ./cmd/demo` to execute live A2A v1.0 SAT settlement and zero-Z3-trust Farkas UNSAT refutation negotiations.

---

## Why This Exists

The **Agent2Agent (A2A) Protocol** standardizes how autonomous agents discover each other (`AgentCard`), exchange tasks (`Task`), and emit structured `Artifact`s. However, when two mutually untrusting agents negotiate commercial terms (pricing, SLAs, procurement caps):

- **Natural-language negotiation** burns thousands of tokens per deal, hallucinates arithmetic, and risks leaking confidential floor prices or budgets.
- **Opaque "AI-invented languages"** cannot be audited by humans or compliance teams.

**`a2a-alang-contract`** layers an auditable, mathematically checked **Verifiable Contract Extension** (`https://lin830326.github.io/alang/extensions/verifiable-contract/v1`) directly onto official **`a2aproject/a2a-go/v2`** (`a2asrv`, `a2aclient`, `a2aext.NewActivator`):

1. **Secret-Redacted Residual Quotes (`alang a2a partial-eval --redact-known`)**: The Seller folds `secret_cost` locally and transmits only the symbolic residual constraint + an **Ed25519-signed Z3 Proof Certificate** (`alang cert issue`). `secret_cost` never touches the A2A wire.
2. **0-Token Pareto-Optimal Local Solve (`alang a2a solve`)**: The Buyer independently verifies the Seller's Ed25519 certificate (`alang cert verify --require-sig`), solves against its own private `max_budget` & `max_lead_days`, and proposes exact optimal terms.
3. **Zero-Trust Settlement Verification (`alang run` + Ed25519 Artifact)**: The Seller never trusts the Buyer's solver — it re-checks proposed terms against its private `secret_cost` deterministically (rejecting lowball or parameter-spoofing proposals) and signs a binding `SettlementReceipt` A2A Artifact.
4. **Zero-Z3-Trust Algebraic Farkas Refutation (`contractext/farkas.go`)**: When a deal is infeasible (`UNSAT`), the Buyer emits a standalone **Farkas dual certificate** (`alang a2a refute`). The Seller verifies the contradiction `0 <= c < 0` in **pure Go `math/big.Rat` exact rational arithmetic** — zero floating-point drift, zero Z3 runtime trust, and strict constraint binding (`VerifyFarkasBindsConstraint`) against forged unrelated proofs.

---

## Protocol Flow (A2A v1.0 JSON-RPC)

```mermaid
sequenceDiagram
    participant B as Buyer Agent (a2aclient + a2aext.NewActivator)
    participant S as Seller Agent (a2asrv JSON-RPC)

    B->>S: GET /.well-known/agent-card.json
    S-->>B: AgentCard (Capabilities.Extensions += verifiable-contract/v1)

    B->>S: SendMessage [kind: rfq] (A2A-Extensions header activated)
    Note over S: Local alang partial-eval (secret_cost=6900 redacted)<br/>+ Ed25519 alang cert issue
    S-->>B: Task (TASK_STATE_INPUT_REQUIRED) + [kind: residual_offer + cert_json]

    Note over B: Verify Seller Ed25519 cert (integrity_ok & signature_verified)<br/>+ Local alang a2a solve (0 LLM tokens)

    alt Feasible (SAT — e.g. Buyer max_budget=8500)
        B->>S: SendMessage [kind: deal_proposal {price: 7600, lead_days: 5}]
        Note over S: Independent alang run against real secret_cost=6900<br/>+ Ed25519 SignSettlement
        S-->>B: Artifact (verifiable-settlement-receipt) + TASK_STATE_COMPLETED
    else Infeasible (UNSAT — e.g. Buyer max_budget=7000)
        Note over B: Local alang a2a refute -> Farkas dual proof (0 <= -600 < 0)
        B->>S: SendMessage [kind: farkas_refutation]
        Note over S: Pure-Go math/big.Rat VerifyFarkasBindsConstraint<br/>(ZERO Z3 trust, checks seller floor binding)
        S-->>B: Artifact (verified-farkas-refutation) + TASK_STATE_REJECTED
    end
```

---

## Quick Start (30 Seconds)

Requires **Go `>= 1.26`** and **[`alang` `>= 2.4.1`](https://github.com/Lin830326/alang/releases)** on `PATH`.

```bash
# Run unit tests (pure-Go Farkas verifier) + full live HTTP/JSON-RPC A2A v1.0 E2E & adversarial tests
go test -v -count=1 ./...

# Run the live two-scenario demo (SAT optimal settlement + UNSAT Farkas refutation)
go run ./cmd/demo
```

### Actual Measured Output (`go run ./cmd/demo`, Go 1.27.4 + `a2a-go/v2 v2.9.0` + `alang 2.4.1`)

```text
=== A2A v1.0 × A-Lang Ω Verifiable Contract Demo ===
Seller A2A Endpoint : http://127.0.0.1:60455/invoke
Extension URI       : https://lin830326.github.io/alang/extensions/verifiable-contract/v1
Seller Ed25519 Pub  : cd61e8815e48461e...

--- Scenario 1: Feasible Deal (SAT · Secret-Redacted Optimal Settlement) ---
Status              : settled (A2A TaskState: TASK_STATE_COMPLETED)
Elapsed             : 373ms (0 LLM tokens)
Seller secret_cost  : leaked=false (strictly redacted on wire)
Ed25519 Spec Cert   : verified=true
Agreed Terms        : map[lead_days:5 price:7600]
Settlement Digest   : d0fe348ca44d72f8...

--- Scenario 2: Infeasible Deal (UNSAT · Zero-Z3-Trust Farkas Refutation) ---
Status              : refuted_unsat (A2A TaskState: TASK_STATE_REJECTED)
Elapsed             : 285ms (0 LLM tokens)
UNSAT Core          : [E_OVER_BUYER_BUDGET E_BELOW_MIN_MARGIN]
Farkas Proof        : 0 <= -600 < 0 (multipliers=[1 1], verified in pure Go math/big.Rat)
```

---

## Security & Verification Coverage (`go test -v ./...`)

| Test | Threat / Invariant Verified |
| :--- | :--- |
| `TestNegotiationSAT_OptimalSettlement` | Proves `secret_cost` (`6900`) never leaks on wire, Ed25519 Z3 cert verifies, Pareto-optimal `{price: 7600, lead_days: 5}` settles with signed Artifact |
| `TestNegotiationUNSAT_FarkasRefutation` | Proves infeasible deal (`7000` vs `7600`) closes cleanly with algebraic Farkas proof `0 <= -600 < 0` verified in pure Go `math/big.Rat` |
| `TestSellerRejectsTamperedLowballProposal` | Adversarial Buyer proposes `price=7000` and attempts to spoof `secret_cost=1000`; Seller's independent `alang run` blocks and rejects |
| `TestSellerRejectsForgedFarkasCertificate` | Adversarial Buyer sends a mathematically valid but unrelated Farkas proof; Seller's `VerifyFarkasBindsConstraint` fails the forged proof |
| `TestVerifyFarkas_RejectsForgeries` | Unit tests rejecting negative multipliers, non-canceling variables, smuggled undeclared variables, tampered RHS, and non-negative RHS |

---

## Project Layout

- [`specs/seller_quote.alang`](specs/seller_quote.alang) & [`specs/buyer_policy.alang`](specs/buyer_policy.alang) — Human-readable 15-line Z3-checked contracts
- [`contractext/extension.go`](contractext/extension.go) — A2A v1.0 Extension URI, `AgentExtension` descriptor, typed `DataPart` envelopes, and Ed25519 settlement signing
- [`contractext/farkas.go`](contractext/farkas.go) — Pure-Go exact rational (`math/big.Rat`) zero-Z3-trust Farkas dual refutation verifier
- [`contractext/alang_cli.go`](contractext/alang_cli.go) — Zero-shell-injection Go wrapper for `alang 2.4+`
- [`seller/agent.go`](seller/agent.go) — Official `a2asrv.AgentExecutor` + JSON-RPC + Well-Known `AgentCard` handler
- [`buyer/client.go`](buyer/client.go) — Official `a2aclient` + `a2aext.NewActivator` negotiation client
- [`cmd/demo/main.go`](cmd/demo/main.go) — Self-contained runnable demo

---

## Ecosystem

- **Language & Z3 Compiler**: [`Lin830326/alang`](https://github.com/Lin830326/alang) (A-Lang Ω — emits zero-dep WASM, TypeScript, Python 3.12, Go, Rust 2021)
- **Runtime Execution & Transactional Guard**: [`Lin830326/state-loop`](https://github.com/Lin830326/state-loop) (0-dep Node >= 24, `0.0%` injection ASR, 1s SQLite undo)
- **Multi-Window Guardrails**: [`Lin830326/phycord`](https://github.com/Lin830326/phycord) (zero-dep Go + Z3 workflows)
- **Upstream A2A Go SDK**: [`a2aproject/a2a-go`](https://github.com/a2aproject/a2a-go)

## License

Apache License 2.0 — see [LICENSE](LICENSE).
