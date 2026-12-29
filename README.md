<div align="center">

<h1>a2a-alang-contract</h1>

<p><b>Verifiable, secret-redacted multi-agent contract negotiation as a standards-compliant <a href="https://a2a-protocol.org">A2A v1.0</a> Extension in Go — built on <code>a2aproject/a2a-go/v2</code> and <code>A-Lang Ω</code>.</b></p>

<p>
  <a href="#measured-results"><b>Benchmarks</b></a> ·
  <a href="#get-started-30-seconds"><b>Quickstart</b></a> ·
  <a href="#how-it-works">How It Works</a> ·
  <a href="#security--verification-coverage">Security</a> ·
  <a href="llms.txt"><code>llms.txt</code></a> ·
  <b>English</b> ·
  <a href="docs/translations/README.zh-TW.md">繁體中文</a>
</p>

<p>
  <a href="https://github.com/Lin830326/a2a-alang-contract/actions/workflows/ci.yml"><img src="https://github.com/Lin830326/a2a-alang-contract/actions/workflows/ci.yml/badge.svg" alt="CI"/></a>
  <a href="https://github.com/Lin830326/a2a-alang-contract/releases/latest"><img src="https://img.shields.io/github/v/release/Lin830326/a2a-alang-contract?color=0b7285" alt="Latest Release"/></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.26+"/></a>
  <a href="contractext/extension.go"><img src="https://img.shields.io/badge/A2A-v1.0%20Extension-1f2937" alt="A2A v1.0 Extension"/></a>
  <a href="https://github.com/Lin830326/alang"><img src="https://img.shields.io/badge/A--Lang%20%CE%A9-Z3%20%2B%20Farkas-118d4f" alt="A-Lang Omega Z3 + Farkas"/></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache--2.0-blue" alt="License: Apache-2.0"/></a>
</p>

</div>

---

> **100% local · Zero LLM tokens per deal · Zero Z3 runtime trust on refutation · Built on `a2aproject/a2a-go/v2` JSON-RPC.**  
> Drops an auditable, mathematically checked **Verifiable Contract Layer** ([`https://lin830326.github.io/alang/extensions/verifiable-contract/v1`](https://lin830326.github.io/alang/extensions/verifiable-contract/v1)) onto standards-compliant A2A v1.0 agents — without exposing private seller costs or trusting opaque AI-invented languages. *(Independent community extension — not affiliated with or endorsed by Google or the Linux Foundation A2A project.)*

**Give this to your coding agent** (Claude Code, Cursor, Codex, Antigravity, Gemini CLI):

> Clone `https://github.com/Lin830326/a2a-alang-contract`, verify Go `>= 1.26` and `alang --version` (`>= 2.4.3`), then run `go test -race -v ./...` and `go run ./cmd/demo` to execute live A2A v1.0 SAT settlement and pure-Go zero-Z3-trust Farkas refutation negotiations.

### Why `a2a-alang-contract`?

The **Agent2Agent (A2A) Protocol** standardizes how autonomous agents discover capabilities (`AgentCard`), manage multi-turn tasks (`Task`), and exchange `Artifact`s. Yet when mutually untrusting agents negotiate commercial terms (pricing, SLAs, procurement caps), natural-language chat burns thousands of tokens and leaks private margins—while opaque AI-invented languages cannot be audited by humans.

- **Secret-Redacted Residual Quotes (`partial-eval --redact-known`).** The Seller folds `secret_cost` locally and transmits only the symbolic residual constraint plus an **Ed25519-signed Z3 Proof Certificate** (`alang cert issue`). `secret_cost` never touches the A2A wire.
- **0-Token Pareto-Optimal Local Solve (`alang a2a solve`).** The Buyer independently verifies the Seller's Ed25519 certificate (`integrity_ok` & `signature_verified`), solves against its own private `max_budget` and `max_lead_days`, and proposes exact optimal terms.
- **Zero-Trust Settlement Verification (`alang run` + Ed25519 Artifact).** The Seller never trusts the Buyer's solver—it re-evaluates proposed terms against its private `secret_cost` deterministically (blocking lowball offers and parameter spoofing) before signing a binding `SettlementReceipt` A2A Artifact.
- **Zero-Z3-Trust Algebraic Farkas Refutation (`contractext/farkas.go`).** When a deal is infeasible (`UNSAT`), the Buyer emits a standalone Farkas dual certificate (`alang a2a refute`). The Seller verifies the contradiction `0 <= c < 0` in **pure Go `math/big.Rat` exact rational arithmetic**—zero floating-point drift, zero Z3 runtime trust, and strict constraint binding (`VerifyFarkasBindsConstraint`) against forged unrelated proofs.

<a id="measured-results"></a>

### Measured Results

Verified live on Go `1.27.4` + `github.com/a2aproject/a2a-go/v2 v2.9.0` + `alang 2.4.3` over real HTTP/JSON-RPC A2A v1.0 transport (`go run ./cmd/demo` & GitHub Actions `ubuntu-latest` CI). The latencies were measured with `alang 2.4.1`:

| Scenario | Deal Parameters | A2A Final State | Measured Latency & Tokens | Cryptographic & Math Guarantees |
| :--- | :--- | :---: | :---: | :--- |
| **Feasible Deal (`SAT`)** | Seller `secret_cost=6900` (`+700` margin) vs Buyer `max_budget=8500` | `TASK_STATE_COMPLETED` | **`373 ms` · `0` LLM tokens** | `secret_cost` redacted (`leaked=false`), Ed25519 cert verified, Pareto `{price: 7600, lead_days: 5}` + signed Artifact |
| **Infeasible Deal (`UNSAT`)** | Seller floor `7600` vs Buyer `max_budget=7000` | `TASK_STATE_REJECTED` | **`285 ms` · `0` LLM tokens** | `UNSAT Core: [E_OVER_BUYER_BUDGET, E_BELOW_MIN_MARGIN]`, Farkas `0 <= -600 < 0` verified in pure Go `math/big.Rat` |
| **Adversarial Lowball & Spoofing** | Malicious Buyer sends `price=7000` + `secret_cost=1000` | `TASK_STATE_REJECTED` | **`~150 ms` · `0` LLM tokens** | Seller strips peer `secret_cost` override and blocks via independent `alang run` |
| **Forged Farkas Refutation** | Malicious Buyer submits unrelated `0 <= -1` proof | `TASK_STATE_FAILED` | **`~120 ms` · `0` LLM tokens** | Blocked by pure-Go `VerifyFarkasBindsConstraint` (requires active binding to a bound in Seller's quote, such as the `-7600` floor) |

### Quick Clarification: What `a2a-alang-contract` IS vs. IS NOT

| Common Question | Actual Implementation |
| :--- | :--- |
| **Does this replace the A2A Protocol?** | **No.** It is a standard A2A v1.0 Extension advertised in `AgentCard.Capabilities.Extensions` and activated via `a2aext.NewActivator`, built directly on official `github.com/a2aproject/a2a-go/v2`. |
| **Does the Seller trust Z3 when accepting an `UNSAT` refutation?** | **No.** `contractext/farkas.go` verifies the Farkas dual multipliers and `0 <= c < 0` contradiction in ~120 lines of pure Go `math/big.Rat`—zero Z3 calls, zero floats. |
| **Does `partial-eval` achieve zero-knowledge cryptography?** | **Be honest:** `partial-eval --redact-known` hides `secret_cost` and formula structure, while exposing derived threshold inequalities (e.g., `price >= 7600`). For strict zero-threshold disclosure, keep seller rules private and verify proposals only via `alang run`. |

---

<a id="get-started-30-seconds"></a>

## Get started (30 seconds)

Requires **Go `>= 1.26`** and **[`alang` `>= 2.4.3`](https://github.com/Lin830326/alang/releases)** (`+ z3` on `PATH`). Older `alang` releases accept false claims in a certificate, so the Buyer refuses to use them.

```bash
# 1. Verify contract specifications strictly with Z3
alang check specs/seller_quote.alang --z3 --strict
alang check specs/buyer_policy.alang --z3 --strict

# 2. Run pure-Go Farkas verifier tests + live HTTP/JSON-RPC A2A v1.0 E2E & adversarial tests
go test -race -v -count=1 ./...

# 3. Run the live two-scenario demo (SAT optimal settlement + UNSAT Farkas refutation)
go run ./cmd/demo
```

---

<a id="how-it-works"></a>

## How It Works (A2A v1.0 Protocol Flow)

```mermaid
sequenceDiagram
    participant B as Buyer Agent (a2aclient + a2aext.NewActivator)
    participant S as Seller Agent (a2asrv JSON-RPC)

    B->>S: GET /.well-known/agent-card.json
    S-->>B: AgentCard (Capabilities.Extensions += verifiable-contract/v1)

    B->>S: SendMessage [kind: rfq] (A2A-Extensions header activated)
    Note over S: Local alang partial-eval (secret_cost=6900 redacted)<br/>+ Ed25519 alang cert issue
    S-->>B: Task (TASK_STATE_INPUT_REQUIRED) + [kind: residual_offer + cert_json]

    Note over B: Verify Seller Ed25519 cert (integrity_ok & signature_verified)<br/>+ check that it covers the residual packet<br/>+ Local alang a2a solve (0 LLM tokens)

    alt Feasible (SAT — Buyer max_budget=8500)
        B->>S: SendMessage [kind: deal_proposal {price: 7600, lead_days: 5}]
        Note over S: Independent alang run against real secret_cost=6900<br/>+ Ed25519 SignSettlement
        S-->>B: Artifact (verifiable-settlement-receipt) + TASK_STATE_COMPLETED
    else Infeasible (UNSAT — Buyer max_budget=7000)
        Note over B: Local alang a2a refute -> Farkas dual proof (0 <= -600 < 0)
        B->>S: SendMessage [kind: farkas_refutation]
        Note over S: Pure-Go math/big.Rat VerifyFarkasBindsConstraint<br/>(ZERO Z3 trust, checks binding to a bound in the quote)
        S-->>B: Artifact (verified-farkas-refutation) + TASK_STATE_REJECTED
    end
```

---

<a id="security--verification-coverage"></a>

## Security & Verification Coverage

| Package / File | Responsibility | Verification |
| :--- | :--- | :--- |
| [`specs/seller_quote.alang`](specs/seller_quote.alang) · [`buyer_policy.alang`](specs/buyer_policy.alang) | 15-line human-readable Z3-checked negotiation contracts | `alang check --z3 --strict` |
| [`contractext/extension.go`](contractext/extension.go) | A2A v1.0 Extension URI, `AgentExtension`, typed `DataPart` envelopes, Ed25519 receipt signing | `e2e_test.go` |
| [`contractext/farkas.go`](contractext/farkas.go) | Pure-Go `math/big.Rat` zero-Z3-trust Farkas verifier + `VerifyFarkasBindsConstraint` | [`contractext/farkas_test.go`](contractext/farkas_test.go) (6 tests incl. negative multiplier, uncanceled/smuggled var, tampered RHS) |
| [`contractext/alang_cli.go`](contractext/alang_cli.go) | Zero-shell-injection Go wrapper for `alang 2.4.3+` | `e2e_test.go` |
| [`seller/agent.go`](seller/agent.go) · [`buyer/client.go`](buyer/client.go) | `a2asrv.AgentExecutor` JSON-RPC Server & `a2aclient` + `a2aext.NewActivator` | [`e2e_test.go`](e2e_test.go) (SAT, UNSAT Farkas, lowball/spoof block, forged Farkas block, uncertified quote block, no secrets in failure messages, plain-text guard) |
| [`cmd/demo/main.go`](cmd/demo/main.go) | Self-contained two-scenario live demo | `go run ./cmd/demo` + GitHub Actions CI |

---

## State-Loop × A-Lang Ω Ecosystem

| Project | Role | Stack |
| :--- | :--- | :--- |
| **[`State-Loop`](https://github.com/Lin830326/state-loop)** *(Flagship)* | `State over Action` + `Dual-Loop` transactional guard, CaMeL taint isolation, 0-token crystallization & 1s SQLite undo | Node >= 24 (0 npm deps) · MCP |
| **[`A-Lang Ω` (`alang`)](https://github.com/Lin830326/alang)** *(Language Core)* | Z3-verified policy, `.alang-cas` Merkle memory & A2A contract language emitting zero-dep WASM / TS / Py / Go / Rust 2021 | Go (0 deps) · 13 MCP tools |
| **`a2a-alang-contract`** *(This repo)* | Community A2A v1.0 Extension built on `a2aproject/a2a-go/v2` for secret-redacted Z3 negotiation & pure-Go Farkas refutation | Go 1.26+ · A2A v1.0 JSON-RPC |
| **[`Phycord`](https://github.com/Lin830326/phycord)** | Zero-trust multi-window guardrails, stage-sliced memory & biomimetic spatial navigation | Go (0 deps) · 15 MCP tools |
| **[`ui-geometry-audit`](https://github.com/Lin830326/ui-geometry-audit)** | Screenshot-free CDP DOM geometry, occlusion & active adversarial UI auditor | Node >= 24 (0 npm deps) |
| **[`Gemcast`](https://github.com/Lin830326/gemcast)** | 0-browser-token Gemini Web CDP worker, Deep Research & red-team router + A-Lang Z3 | Node / TS · Chrome CDP · MCP |
| **[`Agy Doctor`](https://github.com/Lin830326/agy-doctor)** | Local Antigravity customization audit, collision detector & interactive MCP App | Go (0 deps) · MCP App |
| **[`Architect Skill`](https://github.com/Lin830326/architect-skill)** | Empirical `/architect` skill for high-stakes engineering + optional A-Lang Z3 gate | Agent Skill · Python tests |
| **[`Eng Toolkit`](https://github.com/Lin830326/eng-toolkit)** | Unit-checked reproducible engineering calculation & structural/MEP check MCP | Node >= 24 · MCP |
| **[`Tactile HTML Editor`](https://github.com/Lin830326/tactile-html-editor)** | Single-file offline human-AI HTML & spreadsheet lineage editor | Browser · 0 build deps |

- **Agent-Native Index**: [`llms.txt`](llms.txt)
- **Upstream A2A SDK**: [`a2aproject/a2a-go`](https://github.com/a2aproject/a2a-go)
- **License**: [Apache-2.0](LICENSE)
- **Languages**: **English** | [繁體中文](docs/translations/README.zh-TW.md)
