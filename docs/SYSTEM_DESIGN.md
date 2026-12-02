# 📐 System Design — Mini Delivery/works Engine

> **Purpose**: Centralized system design specification and visual walkthrough for **Demo Day** (30% presentation score + Solution Q&A).  
> For full ADR trade-off records, see [`docs/TECHNICAL_DECISIONS.md`](TECHNICAL_DECISIONS.md).  
> For quick onboarding & live rule-change seams, see [`docs/ARCHITECTURE_CONTEXT.md`](ARCHITECTURE_CONTEXT.md).

---

## 1. Problem Scope & Non-Functional Requirements

Mini Delivery/works quotes a price and delivery date for parcels across **three temporal eras** in a single deterministic run:

| Era | Effective From | Key Rule Shift |
|---|---|---|
| **Era 1: Pre-Merger** | First fuel board (`< MergerDate`) | 63 provinces, 3-tier addresses (district required), `LOCAL` = same district, vehicle determined by lane. |
| **Era 2: Post-Merger** | `mapping.csv` `effective_from` | 34 provinces, 2-tier addresses (district abolished), legacy & new formats both accepted, `LOCAL` = same ward, retired hubs shift to merged province hub. |
| **Era 3: Distance Routing** | `roads.json` `effective_from` | Shortest undirected road distance between old-province **depots** determines vehicle (`<= motorbike_max_km` → motorbike, else truck) and adds `floor(km / extra_day_km)` transit days. |

**Hard Engineering Constraints:**
- **Zero hardcoding**: Judges swap in their own `data/` directory (`fees`, `provinces`, `regions`, `fuel-prices`, `capacity`, `mapping.csv`, `roads.json`).
- **Temporal invariance**: `created_at` alone determines active rules — **never** read the system clock.
- **Whole-number money**: Exact integer arithmetic with rounding strictly at 3 steps (volumetric ceiling, surcharge floor, total half-up to 1,000 VND).
- **Idempotency & Scale**: Repeated `order_id` replays exact first output with `duplicate: true`; **1,000,000 orders in < 60s** (achieved **5.10s / 196,215 orders/sec**).

---

## 2. High-Level System Architecture

The repository cleanly separates the **judge-scored CLI engine** (zero-clock, zero-UI overhead) from the **Demo Day presentation sandbox**:

```mermaid
flowchart LR
    subgraph DataLayer["Reference Data (Loaded Once at Startup)"]
        D1["fees.json"]
        D2["provinces.json & regions.json"]
        D3["fuel-prices.json & capacity.json"]
        D4["mapping.csv (MergerDate)"]
        D5["roads.json (RoadsDate)"]
    end

    subgraph CoreEngine["Core Domain Packages (internal/)"]
        DS["DataStore + BoardLookup[T] + RoadGraph"]
        NORM["normalize.Name (Single Normalizer)"]
        PRICE["pricing (Pure Validation, Lane, Integer Fees)"]
        DISP["dispatch (64-Day Bitmask dayBlock HubState)"]
        ENG["engine.Engine (Pipeline + Dedupe Cache)"]
    end

    subgraph Entrypoints["Entrypoints (cmd/)"]
        CLI["cmd/engine via ./run.sh<br/>(Streaming STDIN -> STDOUT)"]
        WEB["cmd/web (Presentation UI)<br/>(ProcessOrderWithTrace + Dry-Run Sandbox)"]
        LOAD["cmd/loadgen<br/>(1M Orders Generator)"]
    end

    DataLayer --> DS
    DS --> ENG
    NORM --> DS
    NORM --> PRICE
    NORM --> DISP
    PRICE --> ENG
    DISP --> ENG

    CLI -->|"Hot Path: ProcessOrder"| ENG
    WEB -->|"Traced Path: ProcessOrderWithTrace"| ENG
    LOAD -->|"load/orders-1m.jsonl"| CLI
```

### Why Separate `cmd/engine` from `cmd/web`? ([ADR-14](TECHNICAL_DECISIONS.md#adr-14-dual-path-execution-processorder-vs-processorderwithtrace--isolated-web-ui))
- The CLI binary (`./engine`) compiles **only** the pure pipeline (`ProcessOrder` + `Dispatch`) — zero telemetry structs, zero `time.Now()` calls, and zero override branches during 1M-order runs.
- `TestProcessOrderWithTraceMatchesWorkedExamples` enforces 100% output parity between `ProcessOrder` and `ProcessOrderWithTrace`.

---

## 3. Order Processing Pipeline & Error Precedence

Every order flows through a deterministic 9-step conveyor belt where **all validation, mapping, routing, and pricing are pure functions**, and **state mutation occurs only in Stage 8 (Dispatch) and Stage 9 (Cache)**:

```mermaid
flowchart TD
    IN["JSONL Order Line"] --> S1{"1. Dedupe Cache<br/>Seen order_id? (AC-08)"}
    S1 -- "Hit" --> DUP["Emit First Output<br/>(duplicate: true, 0 capacity)"]
    S1 -- "Miss" --> S2["2. Input Validation (AC-04)<br/>NO_PRICE_BOARD -> UNKNOWN_PROVINCE -> MISSING_DISTRICT<br/>-> BAD_WEIGHT -> BAD_DIMENSIONS (checks both from & to)"]
    S2 -- "Fail" --> REJ["Cache & Emit Rejected JSON"]
    S2 -- "Pass" --> S3["3. Temporal Gates (from DataStore)<br/>postMerger = date >= MergerDate<br/>distanceActive = date >= RoadsDate"]
    S3 --> S4["4. Address Resolution (from, then to)<br/>Pre-merger: untouched | Post-merger: old->UNKNOWN_WARD, new->UNKNOWN_NEW_ADDRESS"]
    S4 -- "Fail" --> REJ
    S4 -- "Pass" --> S5["5. Lane Classification (AC-01)<br/>LOCAL / SAME_PROVINCE / SAME_REGION / CROSS_REGION"]
    S5 --> S6{"6. distanceActive? (AC-10)"}
    S6 -- "Yes" --> DIJ["Memoized Dijkstra on Depots<br/>(NO_ROUTE -> Reject | <= max_km: bike, else truck)"]
    S6 -- "No" --> LVEH["VehicleForLane<br/>(distance_km = null)"]
    DIJ -- "No Route" --> REJ
    DIJ & LVEH --> S7["7. Pure Integer Pricing (AC-02, AC-03)<br/>chargeable = max(w, ceil(L*W*H/5)) -> base<br/>-> floor(base*pct/100) -> round_half_up_1000"]
    S7 --> S8["8. Hub Capacity Dispatch (AC-05)<br/>TOO_HEAVY on order_date -> 64-day dayBlock search<br/>(Candidate-day hub switch across MergerDate)"]
    S8 -- "Too Heavy" --> REJ
    S8 -- "Booked" --> S9["9. Cache Raw JSON & Emit Quoted Line"]
```

---

## 4. Deep-Dive Subsystems (Key Talking Points)

### 4.1 Temporal Model (`BoardLookup[T]` + Entry-Point Gating)
- **One generic lookup** (`internal/data/board.go`): `BoardLookup[T]` sorts boards ascending by `effective_from` and runs `sort.Search` ($O(\log B)$) to return the latest board `<= targetDate`. Shared identically by `FuelPrices` (queried by `orderDate`) and `HubCapacity` (queried by `pickupDate`).
- **Pre-merger preservation (AC-07 Rule 1)**: When `orderDate < MergerDate`, address mapping is bypassed completely — historical lane, vehicle, base fee, surcharge, and transit days remain unchanged.
- **Dual-format equivalence (AC-07 Rule 2)**: When `orderDate >= MergerDate`, both old-format (with district → `OldToNew`) and new-format (without district → `NewAddrSet`) resolve to the exact same `(newProvince, newWard, region, oldProvinceDepot)`, guaranteeing identical quotes from equal hub states.

### 4.2 Exact Integer Pricing (Zero Floating-Point Money)
Every monetary step uses exact `int` arithmetic in `internal/pricing/pricing.go`:
1. **Volumetric ceiling**: `(L * W * H + 4) / 5`
2. **Started extra blocks**: `((chargeableG - firstBlockG) + extraBlockG - 1) / extraBlockG`
3. **Surcharge floor**: `(baseFee * min(steps * pctPerStep, capPct)) / 100`
4. **Total half-up to 1,000 VND**: `if raw % 1000 >= 500 { raw - rem + 1000 } else { raw - rem }`

### 4.3 64-Day Bitmask `dayBlock` Dispatch Engine ([ADR-11](TECHNICAL_DECISIONS.md#adr-11-64-day-bitmask-dayblock-dispatch-index))
Hub capacity is the hardest algorithmic piece because it combines **three constraints simultaneously**:
1. **Strict chronological arrival order** with exact-fit backfilling of earlier partial-capacity days.
2. **Candidate-day hub migration** when a pre-merger order slips past `MergerDate` (e.g., `Bình Dương` → `Hồ Chí Minh`).
3. **1M-order throughput (<60s)** when hubs saturate for weeks.

```text
Hub Calendar ("hồ chí minh")
 ├── blockID = d >> 6 (64 contiguous UTC days)
 │    ├── touched : uint64    (bit i = 1 if day i initialized)
 │    ├── rems    : [64]int   (remaining grams per day in L1 cache)
 │    └── maxRem  : int       (exact max(rems) when touched == ^uint64(0))
 │
 └── Fast-Forward Rule:
      Skip 64 days in O(1) ONLY IF:
        touched == ^uint64(0)  AND  maxRem < chargeableG
      Clamp jump at MergerDate if vehicle == motorbike && d < mergerDay
```

- **Performance evolution**: Naive scan (7.01s / 100k) → `firstAvailable` (5.50s / 1M, **bug on partial-fill spillover**) → `dayBlock` 64-day index (**5.10s / 1M, 196,215 orders/sec, 100% exact**).

### 4.4 Shortest-Path Routing (`RoadGraph`)
- Undirected adjacency list + min-heap Dijkstra (`internal/data/routing.go`) with symmetric memoization `min(a,b) + "|" + max(a,b)`.
- Same depot returns `0 km` even if unlisted in `roads.json`; distinct depots with no path cache `-1` (`NO_ROUTE`).
- Depot resolution is anchored to the **old province** (physical geography), while motorbike hub resolution uses the **new province** (administrative hub).

---

## 5. Scaling to 20,000,000 Orders/Day Across Multiple Machines ([ADR-15](TECHNICAL_DECISIONS.md#adr-15-20m-order-distributed-scale-architecture))

> **Challenge Scale Question**: *Next year the sale brings 20,000,000 orders in one day, on several machines. Which parts can run in parallel, which must keep the order of arrival, and where does the state live?*

```mermaid
flowchart LR
    SHOPS["Shop Clients<br/>(20M orders/day)"] --> GW["API Gateway / Ingest"]
    GW --> DEDUPE[("Redis Cluster<br/>Idempotency: order_id -> quote")]
    GW --> STATELESS["Stateless Pricing & Routing Tier<br/>(N Horizontal Workers)<br/>• AC-04 Validation<br/>• Normalization & Mapping<br/>• Lane + Floyd-Warshall APSP<br/>• Integer Base + Surcharge"]
    STATELESS -->|"Publish keyed by<br/>merged-group hub"| KAFKA[["Kafka Topic<br/>(Partitioned by origin_hub)"]]
    KAFKA --> W1["Hub Worker: HCM<br/>(Sequential dayBlock)"]
    KAFKA --> W2["Hub Worker: Hà Nội<br/>(Sequential dayBlock)"]
    KAFKA --> W3["Hub Worker: Đông Nam Bộ<br/>(Sequential dayBlock)"]
    W1 & W2 & W3 --> STATE[("Sharded State Store<br/>hub:{name}:{day} + WAL")]
    W1 & W2 & W3 --> DEDUPE
```

| Dimension | Design Decision | Why |
|---|---|---|
| **Runs in Parallel (~85% CPU)** | Validation, normalization, address mapping, lane classification, Floyd-Warshall APSP lookup, chargeable weight, base fee, fuel surcharge | 100% stateless & read-only against `DataStore` (hot-reloaded via `atomic.Pointer[DataStore]`). Scales linearly across N machines. |
| **Must Keep Arrival Order** | Hub capacity allocation (AC-05) and idempotency first-write wins (AC-08) | Daily hub capacity is a shared mutable counter filled chronologically. |
| **Where State Lives** | **Idempotency**: Redis Cluster (`order_id → quote_json`, TTL). **Hub Calendars**: Owned sequentially per Kafka partition keyed by `origin_hub` (persisted via WAL / sharded Redis/PostgreSQL). | Zero cross-hub lock contention; each hub worker sustains ~200k orders/sec easily. |
| **Merger Day Cross-Shard Safety** | Partition pre-merger provinces that merge together (e.g., `Bình Dương` + `Hồ Chí Minh`) onto the **same merged-group partition key** (`hồ chí minh`) | Slipping pre-merger orders transition hubs inside **one** sequential worker — zero distributed 2PC locks! |

---

## 6. Key Design Trade-Offs Summary (Presentation Slide Reference)

| Decision | Chosen Approach | Alternative Rejected | Trade-Off Accepted |
|---|---|---|---|
| **Language** | Go 1.22+ | Python / Rust | Slightly more verbose than Python; massive throughput & build-speed win over both. |
| **CLI Concurrency** | Single-pass sequential stream | Goroutine worker pool + reorder buffer | Uses 1 core, but avoids sync overhead exceeding 1.9 µs/order; already **11.7x faster** than 60s target. |
| **Dispatch Index** | 64-day `dayBlock` bitmask + `maxRem` | Single `firstAvailable` pointer / Segment Tree | ~528 B/block memory; eliminates partial-fill & out-of-order bugs while staying faster than `firstAvailable`. |
| **Shortest Path** | Lazy Dijkstra + symmetric pair cache | Upfront Floyd-Warshall (CLI) | First pair pays Dijkstra; zero wasted work on custom/sparse judge graphs (switch to Floyd-Warshall in multi-goroutine server). |
| **JSON Ingestion** | `interface{}` for weight/dims (`RawOrder`) | Typed `*int` fields | Minor unmarshal boxing in exchange for exact AC-04 error precedence on malformed types. |
| **Dedupe Cache** | `map[string][]byte` (raw JSON) | `map[string]QuoteOutput` | Re-marshal overhead on duplicates (~240 ns), but zero interior pointers for Go GC on 1M unique orders. |
| **Web UI Tracing** | Separate `ProcessOrderWithTrace` | `trace bool` inside hot path | Parity maintained via `trace_test.go`, keeping CLI binary zero-clock and zero-overhead. |

---

## 7. Demo Day Q&A & Live Rule Change Readiness

- **10-Minute Live Rule Change**: See exact single-file edit seams in [`docs/ARCHITECTURE_CONTEXT.md`](ARCHITECTURE_CONTEXT.md#4-10-minute-live-rule-change-playbook) (e.g., `Engine.SetDayAllowed` for holiday/Sunday blackouts, `pricing.go` for fee/discount tweaks, `routing.go` for vehicle/extra-day thresholds). `run.sh` automatically detects source edits and rebuilds cleanly.
- **Verification Proof Points**:
  - `go test -race -count=1 ./...` — 100% pass across all 11 test files (unit, integration, AC-01..AC-10, CLI black-box, Web UI).
  - `./test-examples.sh` — 100% pass across all 19 blocks / 22 worked examples (both in-process and end-to-end via `./run.sh`).
  - `./test-scale.sh` — **1,000,000 orders in 5.10s (196,215 orders/sec)**.
  - Red → Green → Refactor TDD commit history (`a02762b` → `70325a9` → `b7eac22`).
