# 📋 Deliverables & Expected Outcomes Guide

**Project**: Mini Delivery/works (Coding Challenge #4)  
**Evaluation Model**: Submission (70%) + Team Presentation (30%)  

---

## 1. Master Requirements & Deliverables Matrix

This matrix maps every explicit requirement from the challenge description to our project implementation:

| Requirement / AC | Deliverable / Artifact | Implemented File & Test | Status |
|---|---|---|---|
| **AC-01**: Lane Classification | LOCAL, SAME_PROVINCE, SAME_REGION, CROSS_REGION | [`internal/pricing/pricing.go`](../internal/pricing/pricing.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go) | ✅ Complete |
| **AC-02**: Base Fees & Volumetric Weight | Max(actual, volume/5), tiered block fees | [`internal/pricing/pricing.go`](../internal/pricing/pricing.go), [`internal/pricing/fees_test.go`](../internal/pricing/fees_test.go) | ✅ Complete |
| **AC-03**: Fuel Surcharges & 3 Roundings | Pure integer petrol/diesel surcharge, 3 discrete roundings | [`internal/pricing/pricing.go`](../internal/pricing/pricing.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go) | ✅ Complete |
| **AC-04**: Strict Validation Priority | NO_PRICE_BOARD $\rightarrow$ UNKNOWN_PROVINCE $\rightarrow$ MISSING_DISTRICT $\rightarrow$ BAD_WEIGHT $\rightarrow$ BAD_DIMENSIONS | [`internal/pricing/pricing.go`](../internal/pricing/pricing.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go) | ✅ Complete |
| **AC-05**: Dispatch & Hub Capacity | 64-day `dayBlock` bitmask calendar, earliest open day, TOO_HEAVY check on order date | [`internal/dispatch/dispatch.go`](../internal/dispatch/dispatch.go), [`internal/dispatch/dispatch_test.go`](../internal/dispatch/dispatch_test.go) | ✅ Complete |
| **AC-06**: Merger Day | Abolish districts, address translation, slipping hub switch (date read from `mapping.csv`) | [`internal/engine/engine.go`](../internal/engine/engine.go), [`data/mapping.csv`](../data/mapping.csv) | ✅ Complete |
| **AC-07 Rule 1**: Backward Compat (Old Price) | Pre-merger order keeps its historical pricing and lane | [`tests/integration_test.go`](../tests/integration_test.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go) | ✅ Complete |
| **AC-07 Rule 2**: Backward Compat (Old Address) | Post-merger legacy & new addresses give identical quote | [`tests/integration_test.go`](../tests/integration_test.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go) | ✅ Complete |
| **AC-08**: Deduplication & Idempotency | Seen `order_id` (quoted or rejected) returns cached quote with `duplicate: true` | [`internal/engine/engine.go`](../internal/engine/engine.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go) | ✅ Complete |
| **AC-09**: 1M Orders Scale ($<60\text{s}$) | Process 1,000,000 orders in under 60 seconds | [`test-scale.sh`](../test-scale.sh) (**5.10s, 196,215 orders/sec**) | ✅ Complete |
| **AC-10**: Distance Rule | Shortest road path via Dijkstra, vehicle selection, extra days (date read from `roads.json`) | [`internal/data/routing.go`](../internal/data/routing.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go) | ✅ Complete |
| **Executable Entrypoint** | Portable `./run.sh [dataDir]` with stdin $\rightarrow$ stdout streaming & zero system clock calls | [`run.sh`](../run.sh) & [`cmd/engine/main.go`](../cmd/engine/main.go) | ✅ Complete |
| **Mandatory Tests** | 5 required tests + full AC-01..10 verification + worked examples runner | [`tests/integration_test.go`](../tests/integration_test.go), [`tests/ac_verification_test.go`](../tests/ac_verification_test.go), [`test-examples.sh`](../test-examples.sh) | ✅ Complete |
| **System Docs & ADRs** | Concise README + AI/Architecture Reference + 12 ADRs + Collaboration Log | [`README.md`](../README.md), [`docs/ARCHITECTURE_CONTEXT.md`](ARCHITECTURE_CONTEXT.md), [`docs/TECHNICAL_DECISIONS.md`](TECHNICAL_DECISIONS.md) | ✅ Complete |

---

## 2. Evaluation Scorecard Breakdown (70% Submission)

The submission accounts for 70 points allocated across 7 categories:

### 1. Correct Results on Judges' Scenarios (18 points)
- **Goal**: Engine must produce exact, byte-for-byte expected JSON quotes on judges' private scenario files.
- **Verification**: All 19 blocks (22 worked examples) in [`examples/worked-examples.json`](../examples/worked-examples.json) pass with 100% field equality via `./test-examples.sh`, plus full AC-01..AC-10 and CLI edge cases in [`tests/ac_verification_test.go`](../tests/ac_verification_test.go).

### 2. Pricing Model Design (8 points)
- **Goal**: Fees, block sizes, fuel settings, and capacity read entirely from configuration files; pure separation of concerns; Vietnamese normalization function; shortest path function; integer arithmetic for money with discrete roundings.
- **Evidence**:
  - `internal/pricing/pricing.go`: Distinct functions for `CalculateChargeableWeight`, `CalculateBaseFee`, `CalculateSurcharge`, `CalculateTotal`.
  - `internal/normalize/normalize.go`: Single `Name()` normalizer covering Unicode NFC, spacing, case, and prefixes.
  - `internal/data/routing.go`: Dedicated Dijkstra implementation.

### 3. Temporal Design (8 points)
- **Goal**: One unified "latest board on or before date" lookup for fuel and capacity; dates read from data files; zero calls to system wall-clock time; pre-merger orders do not convert addresses.
- **Evidence**:
  - `internal/data/board.go`: Generic `BoardLookup[T]` with $O(\log N)$ binary search.
  - Entry-point date gating: `postMerger := !orderDate.Before(e.ds.MergerDate)` in `internal/engine/engine.go`.

### 4. Service Design (8 points)
- **Goal**: Idempotent response cache keyed by `order_id`; input read and written one line at a time; data loaded once into memory; depot distance searched once per pair.
- **Evidence**:
  - `Engine.cache map[string][]byte` in `internal/engine/engine.go`.
  - `RoadGraph.Cache map[string]int` in `internal/data/routing.go` with sorted symmetric keys (`min|max`).
  - Single-pass `bufio.Scanner` and `bufio.Writer` in `cmd/engine/main.go`.

### 5. Working with AI (7 points)
- **Goal**: Documented instructions, description of human vs AI responsibilities, and how AI-generated work was checked, highlighting **at least one mistake it made and how it was discovered**.
- **Evidence**:
  - [`docs/COLLABORATION_LOG.md`](COLLABORATION_LOG.md) documents the dialogue, human steering, tiered model selection, and bug detection across both sessions.
  - **Documented Mistake Examples**: (1) Prefix normalization regression in `TestName/Xã_An_Xuân` caught by unit tests, and (2) `firstAvailable` frontier skipping earlier partial-capacity days caught during AC audit and replaced with a 64-day `dayBlock` bitmask index (`ADR-11`).

### 6. Tests & Reliability (10 points)
- **Goal**: Mandatory tests for backward compatibility rules, hub overflow, duplicate detection, and indirect route.
- **Evidence**:
  - `tests/integration_test.go` covers all 5 mandatory challenge scenarios.
  - `internal/dispatch/dispatch_test.go` and `tests/ac_verification_test.go` verify AC-01..AC-10 edge cases, partial-fill spillover, out-of-order dates, zero-hardcoding custom datasets, and external-CWD `run.sh` execution.
  - `tests/bench_test.go` benchmarks memory allocations and latency.

### 7. Documentation & Communication (11 points)
- **Goal**: Clear architecture diagram, merger date design reasoning, answer to the 20M orders scale question, and crisp instructions.
- **Evidence**:
  - [`README.md`](../README.md) with Mermaid flowchart, merger rationale, scale answer, and concise AI summary.
  - [`docs/SYSTEM_DESIGN.md`](SYSTEM_DESIGN.md) centralized presentation system design with diagrams, trade-offs table, and 20M-order architecture.
  - [`docs/ARCHITECTURE_CONTEXT.md`](ARCHITECTURE_CONTEXT.md) for deep technical & AI-agent onboarding context and 10-minute rule-change playbook.
  - [`docs/TECHNICAL_DECISIONS.md`](TECHNICAL_DECISIONS.md) with 15 formal ADRs (ADR-01..ADR-15) including alternatives considered & trade-offs accepted.
  - [`docs/SCALE_BENCHMARK.md`](SCALE_BENCHMARK.md) with the 1M performance benchmark (**5.10s / 196,215 orders/sec**).

---

## 3. The Presentation Guide (30% Score)

The presentation is 30% of your total score. The judges look for:
1. Understanding of the problem and trade-offs.
2. Demonstration of the engine in action.
3. How the team used and checked AI.
4. Readiness for questions and the **Live 10-Minute Rule Change**.

### Recommended Presentation Agenda (15–20 minutes)

```
[Slide 1-2] Problem & Domain: Vietnam's Administrative Merger & Temporal Invariance
[Slide 3-4] System Architecture: The Pure Pipeline & Streaming Conveyor Belt
[Slide 5-6] Tricky Technical Challenges & Architectural Decisions (ADRs)
            • Candidate-day Hub Resolution for Slipping Orders
            • 64-Day Bitmask `dayBlock` Index for Saturated Hubs
[Slide 7-8] Working with AI: Co-Design, Tiered Workers & Verification
            • Human role (Architect) vs AI role (Implementer/Auditor/Verifier)
            • Caught defects (prefix normalizer & `firstAvailable` partial-fill bug)
[Slide 9-10] Live Demonstration:
            • Running official 22 worked examples (./test-examples.sh)
            • Running 1,000,000 orders scale test (./test-scale.sh: 5.10s)
[Slide 11]  The Scale Question (20,000,000 orders architecture)
[Live Demo] The 10-Minute Rule Change Challenge
```

---

## 4. Live Demo & The 10-Minute Rule Change Strategy

### What Happens at the Demo
At the demonstration, the judge will hand your team **one small rule change**. You have **10 minutes** to adjust the code, and then the judge will execute a scenario file against your updated engine.

### Common Rule Change Scenarios & Where to Modify:

| Likely Rule Change | Location to Modify | What to Change |
|---|---|---|
| **New Vehicle Type** (e.g. Van / Drone) | `internal/models/models.go` & `pricing.go` | Add enum value to `Vehicle`; add vehicle selection threshold in `data/routing.go` or `pricing/pricing.go`. |
| **New Pricing Tier / Formula** | `internal/pricing/pricing.go` | Update `CalculateBaseFee` or `CalculateSurcharge` formula. |
| **Discount / Promotional Surcharge** | `internal/pricing/pricing.go` | Add promo discount step in `CalculateTotal`. |
| **New Administrative Prefix** | `internal/normalize/normalize.go` | Add string to `prefixes` slice (e.g. `"đặc khu"`, `"khu phố"`). |
| **Different Transit Days Formula** | `internal/data/routing.go` | Modify `ExtraDays()` formula. |
| **Hub Capacity Holiday / Blackout** | `internal/dispatch/dispatch.go` | In `Dispatch()`, add condition to skip Sunday/Holiday dates. |

### 10-Minute Workflow:
1. Open the relevant file identified above.
2. Make the small logic tweak.
3. Run unit tests immediately: `go test -v ./...`.
4. Run worked examples: `./test-examples.sh`.
5. Recompile: `go build -o engine ./cmd/engine`.
6. Hand back to judge.

---

## 5. The Scale Question Answer (Key Presentation Talking Point)

**Question**: *"Next year the sale brings 20,000,000 orders in one day, on several machines. Which parts can run in parallel, which must keep the order of arrival, and where does the state live?"*

### Clear Talking Points for the Team:

1. **What Runs in Parallel (Stateless Stages)**:
   - Input JSON parsing & validation (AC-04).
   - Address normalization & merger translation (AC-06).
   - Lane classification (AC-01).
   - Dijkstra shortest path routing (AC-10) — memoized in local read-only cache.
   - Base fee and fuel surcharge calculation (AC-02, AC-03).
   - *These represent 85% of total CPU cycles and scale linearly across any number of worker machines.*

2. **What Must Keep Order of Arrival (Stateful Stages)**:
   - Hub capacity allocation and pickup date assignment (AC-05).
   - Daily hub space is a shared mutable resource allocated chronologically.
   - Idempotency deduplication cache (AC-08).

3. **Where the State Lives**:
   - **Sharded Architecture**: Motorbike hub capacity is independent per province; truck hub capacity is independent per region. Orders are routed to **Kafka partitions keyed by `origin_hub`**.
   - Each hub partition has an independent, sequential single-threaded worker owning its calendar. There is **zero distributed lock contention** across different hubs.
   - Shared distributed state (e.g. Redis Cluster) stores:
     - Deduplication key: `order_id` $\rightarrow$ cached quote.
     - Hub calendar: `hub:{name}:{date}` $\rightarrow$ remaining capacity.
