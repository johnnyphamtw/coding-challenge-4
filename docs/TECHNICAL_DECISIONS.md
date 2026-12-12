# 🏛️ Architecture Decision Records (ADRs)

**Project**: Mini Delivery/works Delivery Pricing & Dispatch Engine  
**Status**: Accepted & Implemented  
**Authors**: Johnny (Human Architect) & Antigravity (AI System Designer)  

> For the presentation-ready visual architecture overview, see [`docs/SYSTEM_DESIGN.md`](SYSTEM_DESIGN.md).  
> For package-level invariants and AI-agent onboarding context, see [`docs/ARCHITECTURE_CONTEXT.md`](ARCHITECTURE_CONTEXT.md).

---

## Index of Decisions

- [ADR-01: Programming Language Selection (Go)](#adr-01-programming-language-selection-go)
- [ADR-02: Pure Functional Pipeline Architecture](#adr-02-pure-functional-pipeline-architecture)
- [ADR-03: Single-Pass Sequential Streaming I/O](#adr-03-single-pass-sequential-streaming-io)
- [ADR-04: Unified Temporal Board Abstraction (`BoardLookup[T]`)](#adr-04-unified-temporal-board-abstraction-boardlookupt)
- [ADR-05: Temporal Invariance & Entry-Point Date Gating](#adr-05-temporal-invariance--entry-point-date-gating)
- [ADR-06: Pre-Normalized Lookup Tables & Inverted Address Mapping](#adr-06-pre-normalized-lookup-tables--inverted-address-mapping)
- [ADR-07: Lazy Dijkstra with Symmetric Pair Memoization](#adr-07-lazy-dijkstra-with-symmetric-pair-memoization)
- [ADR-08: Pre-Resolved Candidate-Day Hub Switching Across Merger Day](#adr-08-pre-resolved-candidate-day-hub-switching-across-merger-day)
- [ADR-09: In-Memory Serialized Response Caching for Idempotency](#adr-09-in-memory-serialized-response-caching-for-idempotency)
- [ADR-10: Multi-Agent Workflow with Tiered Models (Gemini Flash)](#adr-10-multi-agent-workflow-with-tiered-models-gemini-flash)
- [ADR-11: 64-Day Bitmask `dayBlock` Dispatch Index](#adr-11-64-day-bitmask-dayblock-dispatch-index)
- [ADR-12: Pure Integer Money Arithmetic, Zero-Clock CLI & Portable `run.sh`](#adr-12-pure-integer-money-arithmetic-zero-clock-cli--portable-runsh)
- [ADR-13: Untyped JSON Ingestion (`interface{}`) for Strict AC-04 Precedence](#adr-13-untyped-json-ingestion-interface-for-strict-ac-04-precedence)
- [ADR-14: Dual-Path Execution (`ProcessOrder` vs `ProcessOrderWithTrace` & Isolated Web UI)](#adr-14-dual-path-execution-processorder-vs-processorderwithtrace--isolated-web-ui)
- [ADR-15: 20M-Order Distributed Scale Architecture](#adr-15-20m-order-distributed-scale-architecture)
- [ADR-16: Isolated Edge LLM Adapter (Vertex AI ADC & Google AI Studio)](#adr-16-isolated-edge-llm-adapter-vertex-ai-adc--google-ai-studio)

---

## ADR-01: Programming Language Selection (Go)

### Context
The engine must process 1,000,000 orders in under 60 seconds on a laptop (AC-09), execute reliably via `./run.sh`, handle Vietnamese Unicode NFC normalization, and remain easy to modify under a 10-minute live rule change during Demo Day.

### Decision
Build the engine in **Go (1.22+)** using the standard library + `golang.org/x/text/unicode/norm`.

### Alternatives Considered
- **Python**: Fastest to prototype, but interpreter + JSON overhead struggles to hit 1M orders in <60s cleanly without PyPy/Cython/native extensions.
- **Rust**: Highest theoretical throughput, but borrow-checker friction around mutable hub calendars and slower compile cycles add risk during a 6–8 hour timebox and a 10-minute live demo edit.
- **TypeScript (Bun / Node)**: Good performance on Bun, but depends on an external JS runtime and has higher GC/memory variance on 1M-order streams.

### Trade-Offs Accepted
- **Gained**: Self-contained native binary, sub-second incremental builds (`go build`), 1.9 µs/order latency, trivial deployment via `run.sh`.
- **Accepted**: Slightly more verbose error/type handling than Python (e.g., pointer fields for nullable JSON outputs).

---

## ADR-02: Pure Functional Pipeline Architecture

### Context
The rubric rewards solutions where *"lane, chargeable weight, base fee, surcharge and total are separate steps"* and *"one function normalises every name"*. We also need clear edit seams for the 10-minute live rule change.

### Decision
Structure order processing as a linear, side-effect-free pipeline isolating all mutable state to the final stage:
```text
Validate (AC-04) -> Resolve Addresses (AC-06) -> Determine Lane (AC-01)
  -> Vehicle & Distance (AC-10) -> Price (AC-02, AC-03) -> Dispatch (AC-05)
```

### Alternatives Considered
- **Monolithic order evaluator**: Fewer function calls, but hard to test in isolation and risky to modify live.
- **Event-driven / actor pipeline**: Clean decoupling, but unnecessary message-passing overhead and complexity for an in-process CLI engine.

### Trade-Offs Accepted
- **Gained**: Every pricing/validation/routing stage is a pure, independently unit-testable function; live rule changes touch one focused stage.
- **Accepted**: Explicit intermediate structs (`ResolvedAddress`, `DispatchResult`) passed between stages.

---

## ADR-03: Single-Pass Sequential Streaming I/O

### Context
Orders arrive on `stdin` as JSONL and must be emitted one-for-one on `stdout` (1M lines in AC-09). Hub capacity depends strictly on arrival order.

### Decision
Process orders sequentially in a single pass using `bufio.Scanner` (1 MB line buffer) and `bufio.Writer` (256 KB output buffer) in `cmd/engine/main.go`.

### Alternatives Considered
- **Batch loading entire stdin into memory**: Fails streaming requirement and spikes peak RAM on 1M-line inputs.
- **Goroutine worker pool for parallel parsing/pricing + reorder buffer for dispatch**: Could parallelize JSON parsing/pricing, but requires per-order channel handoffs, sequence-number reordering, and lock synchronization before dispatch.

### Trade-Offs Accepted
- **Gained**: Zero concurrency bugs, $O(1)$ I/O memory, exact arrival ordering, and **5.10s for 1M orders** (nearly 12x faster than the 60s target) without worker-pool complexity.
- **Accepted**: Single-core CPU utilization in CLI mode — completely acceptable since single-threaded latency is already ~1.9 µs/order (synchronization overhead for goroutines per order would likely erode gains). For multi-machine 20M-order scale, see [ADR-15](#adr-15-20m-order-distributed-scale-architecture).

---

## ADR-04: Unified Temporal Board Abstraction (`BoardLookup[T]`)

### Context
Both fuel prices (`fuel-prices.json`) and hub capacities (`capacity.json`) follow identical temporal semantics: *"a board applies from its date until the next board"* (latest board on or before target date).

### Decision
Implement a single generic `BoardLookup[T]` in `internal/data/board.go` storing boards sorted ascending by date and serving lookups via `sort.Search` in $O(\log B)$ time.

### Alternatives Considered
- **Separate lookup functions for fuel and capacity**: Duplicates boundary-date logic and risks subtle `<` vs `<=` divergence.
- **Pre-expanding a daily map for every calendar day**: Requires guessing an upper date bound and fails on far-future judge dates.

### Trade-Offs Accepted
- **Gained**: Zero duplicated temporal logic, works for any arbitrary date range, directly satisfies rubric *"one 'latest board on or before the date' lookup serves fuel and capacity"*.
- **Accepted**: $O(\log B)$ binary search per lookup (negligible since $B$ is typically 2–50 boards).

---

## ADR-05: Temporal Invariance & Entry-Point Date Gating

### Context
Merger Day (`mapping.csv` `effective_from`) and the Distance Rule (`roads.json` `effective_from`) change address semantics and vehicle selection. The rubric mandates that order dates—never the system clock—decide which rules apply, and pre-merger orders never convert addresses.

### Decision
Read `MergerDate` and `RoadsDate` once at boot from the data directory. Gate execution up-front from `orderDate`:
```go
postMerger := !orderDate.Before(e.ds.MergerDate)
distanceActive := !orderDate.Before(e.ds.RoadsDate)
```

### Alternatives Considered
- **Hardcoded policy dates (`2025-07-01`, `2025-09-01`)**: Breaks immediately on judges' private datasets with different `effective_from` dates.
- **Converting all addresses first, then branching**: Violates AC-07 Rule 1 (pre-merger orders must ignore mapping entirely and never fail `UNKNOWN_WARD`).

### Trade-Offs Accepted
- **Gained**: Deterministic replayability across any judge dataset, guaranteed backward compatibility, zero calls to `time.Now()`.
- **Accepted**: Rule boundaries are modeled as discrete effective-date milestones rather than a generic full rules engine (keeps scope lean and avoids over-engineering).

---

## ADR-06: Pre-Normalized Lookup Tables & Inverted Address Mapping

### Context
Vietnamese place names vary by Unicode form (NFC/NFD), spacing, casing, and administrative prefixes (`Quận 1`, `Q.1`, `Q. 1`, `q 1`). Post-merger orders may arrive in legacy format (with district), new format (without district), or mixed, and distance routing always needs the physical old-province depot.

### Decision
1. Route **all** name comparisons through one canonical function `normalize.Name(s)` (NFC → trim/collapse spaces → lowercase → strip at most one leading prefix followed by `.` or space).
2. Pre-normalize all catalogs at startup into $O(1)$ hash maps: `Provinces`, `Regions` (both key & value normalized), `OldToNew` (`prov|dist|ward → newAddr`), `NewAddrSet` (`newProv|newWard → oldProv`), and `OldToNewProv`.

### Alternatives Considered
- **Regex-based prefix stripping at lookup time**: Slower per order and harder to reason about UTF-8 multi-byte Vietnamese boundaries (`xã` vs `x`).
- **Linear scan over CSV rows**: $O(M)$ per order, too slow for 1M orders.

### Trade-Offs Accepted
- **Gained**: 165 ns normalization, $O(1)$ address & depot resolution, resilience against inconsistent casing/spacing in judge data files.
- **Accepted**: Slightly higher startup memory to hold both raw display names (`CanonicalNames` for UI) and normalized lookup keys.

---

## ADR-07: Lazy Dijkstra with Symmetric Pair Memoization

### Context
Once the distance rule is active (AC-10), shortest undirected road distances between old-province depots determine vehicle type and extra transit days. The rubric expects *"the shortest route is its own function"* and *"a distance is searched once per pair of depots"*.

### Decision
Implement heap-backed Dijkstra (`RoadGraph.ShortestPath`) with a lazy symmetric pair cache keyed by sorted `min(a,b) + "|" + max(a,b)`. Same depot returns `0` immediately (even if unlisted in `roads.json`); unreachable pairs cache `-1`.

### Alternatives Considered
- **Floyd-Warshall All-Pairs Shortest Path (APSP) at startup**: Runs in $O(V^3)$ (~250k ops for 63 provinces, <5 ms) and gives lock-free 2D matrix lookups.
- **Uncached Dijkstra per order**: Recomputes identical routes hundreds of thousands of times on 1M orders.

### Trade-Offs Accepted
- **Gained**: Zero wasted startup work on sparse or custom judge graphs (even if a judge supplies hundreds of depots where only a few pairs are queried), $O(1)$ cache hit after first query for both $A \to B$ and $B \to A$, and trivial cache memory (<100 KB for 63 depots).
- **Accepted**: First query per unique pair pays Dijkstra latency; in a concurrent multi-goroutine server (see [ADR-15](#adr-15-20m-order-distributed-scale-architecture)), Floyd-Warshall's immutable read-only matrix is preferable to avoid cache write locking.

---

## ADR-08: Pre-Resolved Candidate-Day Hub Switching Across Merger Day

### Context
Pre-merger motorbike orders use their old provincial hub (e.g., `Bình Dương`). If hub congestion pushes pickup onto or after `MergerDate`, the retired hub is gone from `capacity.json` and the order must take room in the merged province's hub (`Hồ Chí Minh`) while keeping its pre-merger lane and price.

### Decision
Pre-resolve `(normPreHub, normPostHub)` **once per order** via `resolveHubPair(...)` before entering the dispatch loop, then pick `normPreHub` when `d < mergerDay` and `normPostHub` when `d >= mergerDay`. Truck orders resolve both to `normalize.Name(originRegion)`.

### Alternatives Considered
- **Fixing hub on `orderDate` only**: Fails when a pre-merger order slips across Merger Day onto a retired hub (`capacity == 0`).
- **Calling `normalize.Name` inside the day loop**: Works functionally, but wastes allocations on every day iteration during congestion.

### Trade-Offs Accepted
- **Gained**: Zero string normalizations inside the dispatch hot loop; exact compliance with Merger Day hub transitions.
- **Accepted**: Assumes at most one provincial merger date (explicitly guaranteed by Spec 2.9: *"There is no second merger round"*).

---

## ADR-09: In-Memory Serialized Response Caching for Idempotency

### Context
Duplicate `order_id`s (quoted or rejected) must replay the exact first output with `"duplicate": true`, ignoring payload differences and consuming zero hub capacity (AC-08).

### Decision
Store first-seen responses in `Engine.cache map[string][]byte` keyed by `order_id`. On a cache hit, set `duplicate: true` and emit immediately.

### Alternatives Considered
- **Caching `QuoteOutput` structs instead of raw JSON bytes**: Slightly faster on duplicate hits (no unmarshal before re-marshal), but increases pointer count for Go's GC to scan across 1M entries (10 pointer fields per `QuoteOutput` struct = 10M pointers!).
- **Re-running stateless pricing on duplicate**: Violates spec when the duplicate payload differs from the first order.

### Trade-Offs Accepted
- **Gained**: Flat `[]byte` values contain zero interior pointers, keeping GC scan pauses minimal on 1M unique orders; exact fidelity for both quoted and rejected replays.
- **Accepted**: Unbounded in-memory growth (~250–300 MB for 1M unique orders — well within laptop RAM for a single run, though a long-running service requires Redis/TTL per [ADR-15](#adr-15-20m-order-distributed-scale-architecture)), and a small unmarshal/re-marshal overhead on duplicate hits (2,137 ns vs 1,894 ns for unique orders).

---

## ADR-10: Multi-Agent Workflow with Tiered Models (Gemini Flash)

### Context
Building, auditing, and exhaustively testing multiple Go packages within a tight timebox benefits from parallelization while controlling token/quota cost.

### Decision
Use an architect-coordinator model for design, critical bug fixes, and final verification, delegating parallel implementation, independent spec auditing, and test authoring to lightweight **Gemini Flash** subagents.

### Alternatives Considered
- **Single-agent sequential execution**: Simpler coordination, slower turnaround on broad test authoring and independent audits.
- **Running all subagents on flagship models**: Unnecessary cost for well-scoped test suites and read-only audits.

### Trade-Offs Accepted
- **Gained**: Parallel spec auditing + AC test generation with strong verification coverage (caught real defects during verification, e.g., [ADR-11](#adr-11-64-day-bitmask-dayblock-dispatch-index)).
- **Accepted**: Coordinator must write crisp, self-contained task briefs and always re-verify subagent output via `go test`.

---

## ADR-11: 64-Day Bitmask `dayBlock` Dispatch Index

### Context
An earlier single-pointer `firstAvailable[normHub]` optimization eliminated $O(N^2)$ scans on 1M orders, **but our AC audit exposed two correctness bugs**:
1. **Partial-fill spillover**: If Day 1 has 20 kg left and 30 kg orders spill to Day 2 and fill Day 2 to 0 kg, advancing `firstAvailable` to Day 3 caused a later 10 kg order on Day 1 to skip Day 1.
2. **Out-of-order dates**: Filling Day 10 to 0 kg before a Day 8 order arrived caused Day 8 to skip to Day 11.

### Decision
Replace string-keyed maps and `firstAvailable` with a per-hub map of contiguous 64-day blocks (`dayBlock`) keyed by integer UTC day number (`d = unix / 86400`, `blockID = d >> 6`):
```go
type dayBlock struct {
    touched uint64  // bit i == 1 means day (blockID*64 + i) is initialized
    rems    [64]int // remaining grams per day
    maxRem  int     // exact max(rems[0..63]) when touched == ^uint64(0)
}
```
Also expose `HubState.DayAllowed` (`Engine.SetDayAllowed`) as a zero-overhead adaptability hook for holiday/weekend blackout rules.

### Alternatives Considered
- **Naive day-by-day scan**: Correct, but $O(N \cdot K)$ (~7s for 100k orders, >10 min projected for 1M orders).
- **DSU path compression on `rem == 0` days only**: Safe for partial fills, but degrades to $O(N^2)$ when every day retains a small non-zero remainder (e.g., 10 kg left on 60 kg hubs receiving 25 kg orders).
- **Dynamic segment tree**: $O(\log D)$ worst-case, but heavier code complexity and pointer overhead compared to L1-cache-resident `[64]int` arrays.

### Trade-Offs Accepted
- **Gained**: Mathematically sound skipping (only skips a 64-day block when all 64 days are touched **and** `maxRem < chargeableG`, clamped at `mergerDay`), handles partial-remainder saturation in $O(1)$ per 64 days, and improved 1M-order throughput from **5.50s → 5.10s (196,215 orders/sec)**.
- **Accepted**: Slight memory overhead per touched 64-day block (~528 bytes per block — negligible even across 10,000 days).

---

## ADR-12: Pure Integer Money Arithmetic, Zero-Clock CLI & Portable `run.sh`

### Context
Section 3.2 explicitly evaluates: *"Money stays in whole numbers and is rounded only where 2.2 says"*, *"Nothing reads the system clock"*, and `./run.sh [dataDir]` portability.

### Decision
1. Store `SurchargePercentPerStep` and `CapPercent` as `int` and compute surcharge as exact integer `(baseFee * pct) / 100`.
2. Remove all `time.Now()` / `time.Since()` calls from `cmd/engine/main.go`.
3. Normalize `regions.json` values on load and trim whitespace when detecting post-merger `hasDistrict`.
4. Update `run.sh` to resolve caller-relative `$1` before `cd`, rebuild `./engine` only when missing or stale, and `exec` the binary.

### Alternatives Considered
- **`float64` with `math.Floor`**: Risks IEEE-754 off-by-1 rounding errors (e.g., `X.9999999999999999` flooring to `X-1`).
- **`math/big.Rat` / decimal library**: Exact, but adds heap allocations per order when integer `(baseFee * pct) / 100` is exact and zero-alloc.
- **Unconditional `go build` in `run.sh`**: Adds 0.3–1.0s overhead on every judge scenario invocation.

### Trade-Offs Accepted
- **Gained**: Zero floating-point rounding drift, zero system clock references in the CLI binary, instant repeated `run.sh` runs that still auto-rebuild after live demo edits.
- **Accepted**: Assumes `surcharge_percent_per_step` and `cap_percent` in `fees.json` are whole-number percentages (matching spec 2.2 *"Every value in between is a whole number"*).

---

## ADR-13: Untyped JSON Ingestion (`interface{}`) for Strict AC-04 Precedence

### Context
AC-04 requires validating orders in strict order: `NO_PRICE_BOARD` → `UNKNOWN_PROVINCE` → `MISSING_DISTRICT` → `BAD_WEIGHT` → `BAD_DIMENSIONS`. Input JSON is always valid JSON, but `weight_g` and dimensions may be `"1500"`, `true`, `1.5`, `null`, or missing.

### Decision
Deserialize `WeightG`, `LengthCM`, `WidthCM`, `HeightCM`, `District`, and `Ward` as `interface{}` in `models.RawOrder`, then validate types explicitly in `pricing.ValidateOrder` (`pricing.IsPositiveWholeNumber`) at steps 3–5.

### Alternatives Considered
- **Strictly typed struct fields (`*int`)**: `json.Unmarshal` fails immediately on `"1500"` or `1.5` before `NO_PRICE_BOARD`, `UNKNOWN_PROVINCE`, or `MISSING_DISTRICT` can run, returning the wrong rejection reason!
- **Custom `json.Unmarshaler` on every field**: Avoids `interface{}` boxing, but adds boilerplate across 6 fields for minimal gain (~100 ns/order).

### Trade-Offs Accepted
- **Gained**: 100% deterministic AC-04 error precedence regardless of malformed weight/dimension types, cleanly handling `1500.0` vs `1.5` vs `"1500"` vs `true` vs `null`.
- **Accepted**: Minor boxing allocations during `json.Unmarshal` (total order allocation remains only 938 B / 19 allocs).

---

## ADR-14: Dual-Path Execution (`ProcessOrder` vs `ProcessOrderWithTrace` & Isolated Web UI)

### Context
For Demo Day, we built an interactive 4-page presentation Web UI (`cmd/web`) with step-by-step pipeline telemetry, dry-run "What-If" rule overrides, and live hub utilization views—while the judge scores the CLI binary (`cmd/engine`) on purity, zero clock usage, and 1M-order throughput.

### Decision
Keep `cmd/engine` completely isolated from `cmd/web` and `internal/engine/trace.go`:
- `ProcessOrder` / `Dispatch`: Lean, zero-clock, zero-trace production hot path used by `cmd/engine`.
- `ProcessOrderWithTrace` / `DispatchTraced`: Telemetry-rich sandbox path used exclusively by `cmd/web` (supports dry-run `HubState.Clone()` and `RuleOverrides`).

### Alternatives Considered
- **Single path with `if trace != nil` branches throughout `ProcessOrder` and `Dispatch`**: Avoids code duplication, but litters the core engine with UI structs, `time.Now()` latency timers, and override checks that judges inspect under Section 3.2.

### Trade-Offs Accepted
- **Gained**: Clean, minimal judge-audited CLI codebase with zero telemetry overhead on 1M orders, while enabling rich live interactive demos.
- **Accepted**: Must keep `trace.go` / `DispatchTraced` in behavioral parity with `engine.go` / `Dispatch` — enforced automatically by `TestProcessOrderWithTraceMatchesWorkedExamples` in `internal/engine/trace_test.go`.

---

## ADR-15: 20M-Order Distributed Scale Architecture

### Context
The Challenge Scale Question asks: *"Next year the sale brings 20,000,000 orders in one day, on several machines. Which parts can run in parallel, which must keep the order of arrival, and where does the state live?"*

### Decision
Split the system into three horizontal tiers anchored on **per-hub partitioned sequencing**:
1. **Stateless Pricing & Routing Workers (Horizontally Parallel)**: Validation (AC-04), normalization & address mapping (AC-06), lane classification (AC-01), all-pairs Floyd-Warshall distance lookup (AC-10, immutable read-only matrix), chargeable weight, base fee, and fuel surcharge (AC-02, AC-03). ~85% of CPU; scales linearly across N machines.
2. **Partitioned Stateful Dispatch Workers (Sequential Per Hub)**: Route priced orders onto a partitioned log (Kafka) keyed by **`origin_hub`**. Each partition has a single sequential consumer owning that hub's `dayBlock` calendar in memory (backed by WAL/snapshot or sharded Redis/PostgreSQL), preserving strict arrival order with **zero cross-hub lock contention**.
3. **Distributed Idempotency Store**: Redis Cluster / DynamoDB keyed by `order_id` with TTL (optionally fronted by a Bloom filter / local LRU), storing serialized first-seen quotes.

### Merger-Day Cross-Shard Edge Case
Because a pre-merger motorbike order from `Bình Dương` can slip across `MergerDate` into the `Hồ Chí Minh` hub, both hubs must share the same **merged-group partition key** (`post_merger_hub`, e.g., `hồ chí minh`) around the merger transition window. That keeps pre-merger and post-merger hub transitions inside a single sequential worker with zero distributed two-phase commits!

### Alternatives Considered
- **Global distributed lock / single PostgreSQL table**: Bottlenecks on lock contention well below 20M orders/day (~230 avg / 5,000+ peak orders/sec during 11.11 spikes).
- **Optimistic concurrency (CAS/Redis Lua) from stateless workers**: Eliminates Kafka, but suffers high retry storms when a single hot hub (`Hồ Chí Minh`) saturates and thousands of concurrent workers contend on the same `hub:hcm:date` key.

### Trade-Offs Accepted
- **Gained**: Linear scaling across stateless pricing nodes, zero lock contention across hubs, deterministic arrival order within each hub, and clean handling of Merger Day hub handoffs via merged-group partition keys.
- **Accepted**: Slight architectural complexity (two-tier Kafka + Redis topology) and hot-partition sizing required for the busiest hub (`Hồ Chí Minh` / `Hà Nội` — still well within one Go worker's ~200k orders/sec capacity!).

---

## ADR-16: Isolated Edge LLM Adapter (Vertex AI ADC & Google AI Studio)

### Context
Challenge Section 3.3 offers a Creative Bonus for *"an LLM that turns a messy address into the structured input"*, while the core CLI engine must stay 100% offline, deterministic, zero-clock, and sub-60s on 1M orders.

### Decision
Implement `AddressParser` strictly inside `cmd/web/addr_llm.go` using Go's standard library `net/http` (zero external SDK dependencies):
- Ground the system prompt dynamically from `DataStore` (`Provinces`, `MappingRows`, `MergerDate`) and request strict JSON output (`responseMimeType: "application/json"` + `responseSchema`, `temperature: 0`).
- Support **Vertex AI ADC** (`authorized_user` JSON → auto-refreshed OAuth2 Bearer token + `x-goog-user-project`, defaulting to `gemini-3-flash-preview` on `global`) alongside Google AI Studio (`GEMINI_API_KEY`) and Vertex AI Express (`VERTEX_API_KEY`).
- When unconfigured, return `503 Service Unavailable` and grey out / disable the UI button cleanly instead of faking LLM output.

### Alternatives Considered
- **Embedding LLM calls inside `internal/engine`**: Violates offline determinism, breaks 1M-order throughput, and risks non-deterministic judge runs.
- **Pulling in the full `cloud.google.com/go/vertexai` SDK**: Adds dozens of transitive Go module dependencies for a single REST `generateContent` endpoint.

### Trade-Offs Accepted
- **Gained**: Clean boundary (*probabilistic AI at the UI edge, deterministic integer Go engine at the core*), zero extra dependencies, zero static secrets with Vertex AI ADC, and 100% offline mocked tests in `make verify`.
- **Accepted**: ADC support currently targets `authorized_user` developer credentials (from `gcloud auth application-default login`); service-account JWT signing can be added later if deployed to unattended cloud servers. See [`docs/LLM_ADDRESS_PARSER.md`](LLM_ADDRESS_PARSER.md) for setup and customization.
