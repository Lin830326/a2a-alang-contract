<div align="center">

<h1>a2a-alang-contract</h1>

<p><b>基於官方 <code>a2aproject/a2a-go/v2</code> SDK 與 <code>A-Lang Ω</code> 打造的合規 <a href="https://a2a-protocol.org">A2A v1.0</a> 可驗證、不洩密多代理合約協商社群擴充。</b></p>

<p>
  <a href="#實測數據總覽"><b>實測成績</b></a> ·
  <a href="#30-秒快速上手"><b>30 秒上手</b></a> ·
  <a href="#實際運作流程">運作流程</a> ·
  <a href="#安全與驗證覆蓋">安全測試</a> ·
  <a href="../../llms.txt"><code>llms.txt</code></a> ·
  <a href="../../README.md">English</a> ·
  <b>繁體中文</b>
</p>

<p>
  <a href="https://github.com/Lin830326/a2a-alang-contract/actions/workflows/ci.yml"><img src="https://github.com/Lin830326/a2a-alang-contract/actions/workflows/ci.yml/badge.svg" alt="CI"/></a>
  <a href="https://github.com/Lin830326/a2a-alang-contract/releases/latest"><img src="https://img.shields.io/github/v/release/Lin830326/a2a-alang-contract?color=0b7285" alt="Latest Release"/></a>
  <a href="../../go.mod"><img src="https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.26+"/></a>
  <a href="../../contractext/extension.go"><img src="https://img.shields.io/badge/A2A-v1.0%20Extension-1f2937" alt="A2A v1.0 Extension"/></a>
  <a href="https://github.com/Lin830326/alang"><img src="https://img.shields.io/badge/A--Lang%20%CE%A9-Z3%20%2B%20Farkas-118d4f" alt="A-Lang Omega Z3 + Farkas"/></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/badge/License-Apache--2.0-blue" alt="License: Apache-2.0"/></a>
</p>

</div>

---

> **100% 本地運行 · 每筆交易零 LLM Token · 無解證明零 Z3 執行期信任 · 基於 `a2aproject/a2a-go/v2` JSON-RPC。**  
> 在標準 A2A v1.0 協議之上直接疊加人類可審閱、數學可驗證的 **Verifiable Contract Extension**（[`https://lin830326.github.io/alang/extensions/verifiable-contract/v1`](https://lin830326.github.io/alang/extensions/verifiable-contract/v1)），既不外洩賣方私密成本，也不依賴人類看不懂的黑箱 AI 自創語言。*（獨立開源社群擴充，非 Google 或 Linux Foundation A2A 專案官方維護或背書。）*

**直接貼給你的 Coding Agent 開始**（Claude Code、Cursor、Codex、Antigravity、Gemini CLI）：

> Clone `https://github.com/Lin830326/a2a-alang-contract`，確認 Go `>= 1.26` 與 `alang --version`（`>= 2.4.3`），再執行 `go test -race -v ./...` 與 `go run ./cmd/demo` 實測真實 A2A v1.0 SAT 成交與純 Go 零 Z3 信任 Farkas 無解證明。

### 為什麼需要 `a2a-alang-contract`？

**Agent2Agent（A2A）協議**標準化了 Agent 之間如何互相發現（`AgentCard`）、管理多輪任務（`Task`）與交換產物（`Artifact`）。但當兩個互不信任的企業 Agent 要談商業條款（報價、交期、採購上限）時，純自然語言來回議價不僅每筆燒掉數千 Token、容易算錯帳或洩漏底價，而模型自發產生的隱蔽內部語言更是完全無法交給人類法務審計。

- **不洩密符號殘差報價（`partial-eval --redact-known`）**：賣方在本地把私密 `secret_cost` 摺疊進規格，只送出符號殘差條件與 **Ed25519 簽章的 Z3 規格憑證**（`alang cert issue`），`secret_cost` 絕不上線傳輸。
- **0-Token 帕累托最佳解（`alang a2a solve`）**：買方先獨立驗簽賣方憑證（`integrity_ok` 與 `signature_verified`），再結合自己本地的 `max_budget` 與 `max_lead_days` 透過 Z3 在毫秒內求得最佳條件。
- **零信任獨立結算驗核（`alang run` ＋ Ed25519 Artifact）**：賣方絕不盲信買方的求解結果，一律用真實 `secret_cost` 在本地確定性重算一次（直接攔截惡意壓價與參數覆蓋攻擊），通過才簽發具約束力的 `SettlementReceipt` A2A Artifact。
- **零 Z3 信任純 Go Farkas 無解證明（`contractext/farkas.go`）**：談判無解（`UNSAT`）時，買方產出獨立的 Farkas 對偶反駁憑證（`alang a2a refute`），賣方只用 **純 Go `math/big.Rat` 精確有理數** 驗證 `0 <= c < 0`（零浮點誤差、執行期不信任 Z3），並以 `VerifyFarkasBindsConstraint` 擋下偽造無關矛盾證明的攻擊。

<a id="實測數據總覽"></a>

### 實測數據總覽

於 Go `1.27.4` ＋ `github.com/a2aproject/a2a-go/v2 v2.9.0` ＋ `alang 2.4.3` 真實 HTTP/JSON-RPC A2A v1.0 通道實測（含 GitHub Actions `ubuntu-latest` CI 同步驗證），延遲數字以 `alang 2.4.1` 量測：

| 實測情境 | 條款條件 | A2A 最終任務狀態 | 實測耗時與 Token | 密碼學與數學保證 |
| :--- | :--- | :---: | :---: | :--- |
| **有解成交（`SAT`）** | 賣方 `secret_cost=6900`（`+700` 毛利）vs 買方 `max_budget=8500` | `TASK_STATE_COMPLETED` | **`373 ms` · `0` LLM Token** | `secret_cost` 零外洩（`leaked=false`）、Ed25519 憑證驗過、最佳解 `{price: 7600, lead_days: 5}` ＋簽章收據 |
| **無解反駁（`UNSAT`）** | 賣方底線 `7600` vs 買方 `max_budget=7000` | `TASK_STATE_REJECTED` | **`285 ms` · `0` LLM Token** | `UNSAT Core: [E_OVER_BUYER_BUDGET, E_BELOW_MIN_MARGIN]`、純 Go `math/big.Rat` 驗過 `0 <= -600 < 0` |
| **對抗攻擊：惡意壓價與竄改** | 買方強送 `price=7000` 並夾帶 `secret_cost=1000` | `TASK_STATE_REJECTED` | **`~150 ms` · `0` LLM Token** | 賣方忽略外部覆寫並由本地 `alang run` 直接拒單 |
| **對抗攻擊：偽造無關 Farkas 證明** | 買方送出與賣方無關的 `0 <= -1` 假反駁 | `TASK_STATE_FAILED` | **`~120 ms` · `0` LLM Token** | 純 Go `VerifyFarkasBindsConstraint` 檢查未綁定賣方報價中的任何界限（例如 `-7600` 底線）即刻攔截 |

### 先說清楚：`a2a-alang-contract` 是什麼、不是什麼？

| 工程師最常問的疑慮 | 實際實作真相 |
| :--- | :--- |
| **這是要取代 Google 的 A2A 協議嗎？** | **不是。** 它是完全合規的 A2A v1.0 Extension，直接透過官方 `github.com/a2aproject/a2a-go/v2` 的 `AgentCard.Capabilities.Extensions` 與 `a2aext.NewActivator` 啟用。 |
| **賣方收到 `UNSAT` 反駁憑證時，需要信任 Z3 嗎？** | **不需要。** [`contractext/farkas.go`](../../contractext/farkas.go) 只用約 120 行純 Go `math/big.Rat` 精確有理數驗算 Farkas 乘數與 `0 <= c < 0`，零 Z3 呼叫、零浮點誤差。 |
| **`partial-eval` 等同零知識證明（ZKP）嗎？** | **坦白說不是。** `partial-eval --redact-known` 會隱藏 `secret_cost` 原始值與內部結構，但殘差仍會揭露摺疊後的門檻不等式（例如 `price >= 7600`）。若要求完全零門檻揭露，請讓賣方保留規則不送殘差，僅以本地 `alang run` 驗核買方報價。 |

---

<a id="30-秒快速上手"></a>

## 30 秒快速上手

需求：**Go `>= 1.26`** 與 **[`alang` `>= 2.4.3`](https://github.com/Lin830326/alang/releases)**（搭配 `z3` 位於 `PATH`）。更舊的 `alang` 會接受憑證裡的不實宣稱，因此買方會拒絕使用。

```bash
# 1. 以 Z3 嚴格檢查買賣雙方契約規格
alang check specs/seller_quote.alang --z3 --strict
alang check specs/buyer_policy.alang --z3 --strict

# 2. 執行純 Go Farkas 驗證器單元測試 + 真實 HTTP/JSON-RPC A2A v1.0 端對端與對抗測試
go test -race -v -count=1 ./...

# 3. 執行雙情境實機 Demo（SAT 最佳成交 + UNSAT 零 Z3 信任 Farkas 反駁）
go run ./cmd/demo
```

---

<a id="實際運作流程"></a>

## 實際運作流程（A2A v1.0 JSON-RPC）

```mermaid
sequenceDiagram
    participant B as 買方 Agent (a2aclient + a2aext.NewActivator)
    participant S as 賣方 Agent (a2asrv JSON-RPC)

    B->>S: GET /.well-known/agent-card.json
    S-->>B: AgentCard (Capabilities.Extensions += verifiable-contract/v1)

    B->>S: SendMessage [kind: rfq] (啟用 A2A-Extensions 標頭)
    Note over S: 本地 alang partial-eval (隱藏 secret_cost=6900)<br/>+ Ed25519 alang cert issue
    S-->>B: Task (TASK_STATE_INPUT_REQUIRED) + [kind: residual_offer + cert_json]

    Note over B: 獨立驗證賣方 Ed25519 憑證 (integrity_ok & signature_verified)<br/>+ 確認憑證涵蓋殘差封包<br/>+ 本地 alang a2a solve (0 LLM Token)

    alt 有解成交 (SAT — 買方 max_budget=8500)
        B->>S: SendMessage [kind: deal_proposal {price: 7600, lead_days: 5}]
        Note over S: 以真實 secret_cost=6900 獨立重跑 alang run<br/>+ Ed25519 SignSettlement
        S-->>B: Artifact (verifiable-settlement-receipt) + TASK_STATE_COMPLETED
    else 無解反駁 (UNSAT — 買方 max_budget=7000)
        Note over B: 本地 alang a2a refute -> Farkas 對偶證明 (0 <= -600 < 0)
        B->>S: SendMessage [kind: farkas_refutation]
        Note over S: 純 Go math/big.Rat VerifyFarkasBindsConstraint<br/>(零 Z3 信任，檢查是否真實綁定賣方報價中的界限)
        S-->>B: Artifact (verified-farkas-refutation) + TASK_STATE_REJECTED
    end
```

---

<a id="安全與驗證覆蓋"></a>

## 安全與驗證覆蓋

| 模組／檔案 | 職責 | 驗證方式 |
| :--- | :--- | :--- |
| [`specs/seller_quote.alang`](../../specs/seller_quote.alang) · [`buyer_policy.alang`](../../specs/buyer_policy.alang) | 15 行人類可讀、Z3 驗證之買賣契約 | `alang check --z3 --strict` |
| [`contractext/extension.go`](../../contractext/extension.go) | A2A v1.0 Extension URI、`AgentExtension`、型別化 `DataPart` 與 Ed25519 簽驗 | `e2e_test.go` |
| [`contractext/farkas.go`](../../contractext/farkas.go) | 純 Go `math/big.Rat` 零 Z3 信任 Farkas 驗證器與 `VerifyFarkasBindsConstraint` | [`contractext/farkas_test.go`](../../contractext/farkas_test.go)（6 項防偽測試：負乘數、未消元、藏變數、竄改 RHS 等） |
| [`contractext/alang_cli.go`](../../contractext/alang_cli.go) | 零 Shell 注入 `alang 2.4.3+` Go 呼叫封裝 | `e2e_test.go` |
| [`seller/agent.go`](../../seller/agent.go) · [`buyer/client.go`](../../buyer/client.go) | `a2asrv.AgentExecutor` JSON-RPC 伺服器與 `a2aclient` + `a2aext.NewActivator` | [`e2e_test.go`](../../e2e_test.go)（SAT、UNSAT Farkas、壓價／偽造參數、假 Farkas 攔截、憑證外報價攔截、失敗訊息不含機密、無擴充純文字防護） |
| [`cmd/demo/main.go`](../../cmd/demo/main.go) | 獨立雙情境實機示範 | `go run ./cmd/demo` ＋ GitHub Actions CI |

---

## State-Loop × A-Lang Ω 生態系

| 專案 | 定位 | 技術棧 |
| :--- | :--- | :--- |
| **[`State-Loop`](https://github.com/Lin830326/state-loop)** *(旗艦主角)* | `State over Action` ＋ `Dual-Loop` 交易守門核心、CaMeL 汙點隔離、0-Token 經驗結晶與 1 秒 SQLite 回滾 | Node >= 24（0 npm 依賴）· MCP |
| **[`A-Lang Ω` (`alang`)](https://github.com/Lin830326/alang)** *(語言底座)* | Z3 驗證策略、`.alang-cas` Merkle 記憶與 A2A 契約語言，編譯為零依賴 WASM / TS / Py / Go / Rust 2021 | Go（0 依賴）· 13 MCP 工具 |
| **`a2a-alang-contract`** *(本專案)* | 基於 `a2aproject/a2a-go/v2` 的合規 A2A v1.0 社群擴充，提供不洩密 Z3 殘差協商與純 Go Farkas 反駁證明 | Go 1.26+ · A2A v1.0 JSON-RPC |
| **[`Phycord`](https://github.com/Lin830326/phycord)** | 零信任跨視窗護欄、階段記憶切片與仿生空間導航 | Go（0 依賴）· 15 MCP 工具 |
| **[`ui-geometry-audit`](https://github.com/Lin830326/ui-geometry-audit)** | 無截圖 CDP DOM 幾何、遮蔽與主動對抗式 UI 審計器 | Node >= 24（0 npm 依賴） |
| **[`Gemcast`](https://github.com/Lin830326/gemcast)** | 0 瀏覽器 Token 之 Gemini 網頁版 CDP Worker、Deep Research 與紅隊路由 + A-Lang Z3 | Node / TS · Chrome CDP · MCP |
| **[`Agy Doctor`](https://github.com/Lin830326/agy-doctor)** | 本機 Antigravity 客製套件健檢、衝突偵測與互動式 MCP App | Go（0 依賴）· MCP App |
| **[`Architect Skill`](https://github.com/Lin830326/architect-skill)** | 高風險工程師實證 `/architect` Skill + 選配 A-Lang Z3 閘門 | Agent Skill · Python 測試 |
| **[`Eng Toolkit`](https://github.com/Lin830326/eng-toolkit)** | 單位校驗、可重現工程計算與土木/機電檢核 MCP | Node >= 24 · MCP |
| **[`Tactile HTML Editor`](https://github.com/Lin830326/tactile-html-editor)** | 單檔離線人機共編 HTML 與試算表資料溯源編輯器 | 瀏覽器 · 0 建置依賴 |

- **Agent 原生索引**：[`llms.txt`](../../llms.txt)
- **上游官方 SDK**：[`a2aproject/a2a-go`](https://github.com/a2aproject/a2a-go)
- **授權條款**：[Apache-2.0](../../LICENSE)
- **語言版本**：[English](../../README.md) | **繁體中文**
