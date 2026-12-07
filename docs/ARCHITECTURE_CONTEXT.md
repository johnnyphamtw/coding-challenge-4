# Architecture Context & Engineering Reference

> **Audience**: Deep technical reviewers and coding AI agents onboarding to this repository.  
> For a human-friendly overview, see [`README.md`](../README.md). For the presentation-ready visual system design, see [`docs/SYSTEM_DESIGN.md`](SYSTEM_DESIGN.md).

---

## 1. Repository & Package Map

| Path | Role | Mutates State? |
|---|---|---|
| `run.sh` | Portable CLI entrypoint; resolves caller-relative `dataDir`, incrementally builds `./engine`, and `exec`s it | Build binary only |
| `cmd/engine/main.go` | Streaming stdin → stdout JSONL runner (zero `time.Now()` calls, 1 MB scanner buffer, 256 KB stdout buffer) | Orchestrates `Engine` |
| `cmd/web/` | 4/5-page presentation/demo Web UI, sandbox API, and isolated Gemini messy-address adapter (`addr_llm.go`, see [`docs/LLM_ADDRESS_PARSER.md`](LLM_ADDRESS_PARSER.md)) | UI session state |
| `cmd/loadgen/` | Synthetic 1M-order JSONL load generator for AC-09 benchmarking | Writes `load/*.jsonl` |
| `internal/models/` | Pure domain types (`RawOrder`, `ResolvedAddress`, `Lane`, `Vehicle`, `FeesConfig`, `QuoteOutput`, `RejectionReason`) | No |
| `internal/normalize/` | Single canonical Vietnamese normalizer `normalize.Name(s)` (NFC → trim/collapse spaces → lowercase → strip 1 prefix) | No |
| `internal/data/board.go` | Generic `BoardLookup[T]` (`sort.Search` latest-on-or-before-date lookup shared by fuel & capacity) | No |
| `internal/data/loader.go` | Loads `fees.json`, `provinces.json`, `regions.json` (normalized), `fuel-prices.json`, `capacity.json`, `mapping.csv`, `roads.json` once at startup | Read-only after load |
| `internal/data/routing.go` | Undirected Dijkstra `ShortestPath` with symmetric pair memoization (`min|max`), `DetermineVehicle`, `ExtraDays` | Lazy route cache |
| `internal/pricing/` | Pure validation (`ValidateOrder`), `DetermineLane`, `CalculateChargeableWeight`, `CalculateBaseFee`, integer `CalculateSurcharge`, `CalculateTotal` | No |
| `internal/dispatch/` | `HubState` calendar using 64-day `dayBlock` bitmasks (`touched uint64`, `rems [64]int`, `maxRem int`) + `Dispatch` + optional `DayAllowed` hook | **Yes (hub capacity)** |
| `internal/engine/engine.go` | Pipeline coordinator (`ProcessOrder`), idempotency cache (`map[string][]byte`), `resolveAddresses`, `resolveVehicleAndDistance`, `selectFuelPrice` | **Yes (dedupe cache + hub state)** |
| `internal/engine/trace.go` | Stage-by-stage traced pipeline & dry-run overrides for `cmd/web` (kept in sync with `engine.go`) | Only when `!dryRun` |
| `tests/` | Worked examples (`worked_examples_test.go`), mandatory integration tests (`integration_test.go`), full AC-01..AC-10 + CLI verification (`ac_verification_test.go`), benchmarks (`bench_test.go`) | Test-only |

---

## 2. Core Pipeline & Strict Invariants

Every order passes through a fixed, deterministic pipeline in `internal/engine/engine.go`:

```text
JSONL line
  └─> 1. Idempotency cache lookup (order_id)        [AC-08: returns first output with duplicate=true, no capacity used]
  └─> 2. Input validation (both from & to per step) [AC-04: NO_PRICE_BOARD -> UNKNOWN_PROVINCE -> MISSING_DISTRICT -> BAD_WEIGHT -> BAD_DIMENSIONS]
  └─> 3. Temporal gates from DataStore              [postMerger = created_at >= MergerDate; distanceActive = created_at >= RoadsDate]
  └─> 4. Address resolution (from, then to)         [AC-06/07: pre-merger untouched; post-merger old->UNKNOWN_WARD, new->UNKNOWN_NEW_ADDRESS]
  └─> 5. Lane classification                        [AC-01: LOCAL, SAME_PROVINCE, SAME_REGION, CROSS_REGION]
  └─> 6. Vehicle & distance                         [AC-10: Dijkstra if distanceActive -> NO_ROUTE else VehicleForLane]
  └─> 7. Pure integer pricing                       [AC-02/03: ceil(L*W*H/5) -> block base -> floor(base*pct/100) -> half-up 1000]
  └─> 8. Hub capacity dispatch                      [AC-05: TOO_HEAVY on order_date, then earliest open day via dayBlock calendar]
  └─> 9. Cache raw JSON bytes & emit line
```

### Non-Negotiable Engineering Invariants (Checked by Judges)
1. **Zero hardcoding**: Every fee, block size, surcharge rate/cap, province, region, merger date, roads date, threshold, capacity, and road distance comes from `dataDir`.
2. **Zero system clock access**: `cmd/engine/` and core `internal/{data,dispatch,models,normalize,pricing,engine/engine.go}` must **never** call `time.Now()`.
3. **Whole-number money arithmetic**: All monetary values and surcharge rates use `int`. Only the 3 specified roundings exist: volumetric weight ceiling `(L*W*H + 4)/5`, surcharge floor `(baseFee * pct) / 100`, and total half-up to nearest 1,000 VND.
4. **Exact dispatch ordering**: `dayBlock` fast-forward only skips a 64-day block when `touched == ^uint64(0)` **and** `maxRem < chargeableG`, clamped at `MergerDate` for motorbike orders so slipping pre-merger orders always switch hubs on Merger Day. Earlier partial-capacity days and out-of-order dates are never skipped.
5. **Single normalization source**: Every name comparison (provinces, districts, wards, regions, hubs, depots) goes through `normalize.Name`.

---

## 3. Acceptance Criteria Traceability Matrix

| AC | Core Implementation | Verification Tests |
|---|---|---|
| **AC-01** (Lane & Normalization) | `internal/normalize/normalize.go`, `internal/pricing/pricing.go` (`DetermineLane`) | `internal/normalize/normalize_test.go`, `tests/ac_verification_test.go` (`TestAC01_LaneAndNormalization`) |
| **AC-02** (Volumetric & Base Fee) | `internal/pricing/pricing.go` (`CalculateChargeableWeight`, `CalculateBaseFee`) | `internal/pricing/fees_test.go`, `tests/ac_verification_test.go` (`TestAC02_ChargeableWeightAndBaseFee`) |
| **AC-03** (Surcharge & 3 Roundings) | `internal/pricing/pricing.go` (`CalculateSurcharge`, `CalculateTotal`) | `internal/pricing/fees_test.go`, `tests/ac_verification_test.go` (`TestAC03_IntegerSurchargeAndThreeRoundings`) |
| **AC-04** (Validation Order & Types) | `internal/pricing/pricing.go` (`ValidateOrder`, `IsPositiveWholeNumber`) | `tests/ac_verification_test.go` (`TestAC04_ValidationPriorityAndInputTypes`) |
| **AC-05** (Dispatch & Hub Capacity) | `internal/dispatch/dispatch.go` (`HubState`, `Dispatch`) | `internal/dispatch/dispatch_test.go`, `tests/integration_test.go` (`TestHubOverflow`) |
| **AC-06** (Merger Day) | `internal/data/loader.go`, `internal/engine/engine.go` (`resolveAddresses`), `internal/dispatch/dispatch.go` (`resolveHubPair`) | `tests/ac_verification_test.go` (`TestAC06_AC07_CustomDatasetZeroHardcodingAndMapping`), `tests/worked_examples_test.go` |
| **AC-07** (Backward Compatibility) | `internal/engine/engine.go` | `tests/integration_test.go` (`TestBackwardCompat_*`), `tests/ac_verification_test.go` |
| **AC-08** (Idempotency / Duplicates) | `internal/engine/engine.go` (`cache`, `setDuplicate`) | `tests/integration_test.go` (`TestDuplicateOrder`), `tests/ac_verification_test.go` (`TestAC08_*`) |
| **AC-09** (1M Orders < 60s) | `cmd/engine/main.go`, `internal/dispatch/dispatch.go` (`dayBlock`), `run.sh` | `./test-scale.sh` (5.10s / 196k orders/s), `tests/bench_test.go` |
| **AC-10** (Distance Rule) | `internal/data/routing.go`, `internal/engine/engine.go` (`resolveVehicleAndDistance`) | `internal/data/routing_test.go`, `tests/integration_test.go` (`TestIndirectRoute`), `tests/ac_verification_test.go` (`TestAC10_*`) |
| **CLI Contract (`run.sh`)** | `run.sh`, `cmd/engine/main.go` | `tests/ac_verification_test.go` (`TestCLI_RunScriptFromExternalWorkingDirWithRelativeDataPath`), `./test-examples.sh` |

---

## 4. 10-Minute Live Rule Change Playbook

When given a live rule change during Demo Day, edit only the single stage responsible, then run `go test -count=1 ./... && ./test-examples.sh` (`run.sh` auto-rebuilds when sources change):

| Rule Change Type | Primary Edit Seam | Notes |
|---|---|---|
| **Holiday / Sunday / Hub Blackout** | `Engine.SetDayAllowed(...)` in `internal/engine/engine.go` / `cmd/engine/main.go` | Predicate `func(normHub string, day time.Time) bool`; already wired into both `Dispatch` and `DispatchTraced`. |
| **New Vehicle Tier / Distance Threshold** | `internal/models/models.go` (`Vehicle`), `internal/data/routing.go` (`DetermineVehicle`), `internal/engine/engine.go` (`selectFuelPrice`) | Keep `resolveVehicleAndDistance` as single routing decision point. |
| **Fee / Discount / Surcharge Formula Change** | `internal/pricing/pricing.go` (`CalculateBaseFee`, `CalculateSurcharge`, `CalculateTotal`) | Keep all money math in integers; update `internal/pricing/fees_test.go`. |
| **New Administrative Prefix** | `internal/normalize/normalize.go` (`prefixes`) | Place longer multi-word/multi-char prefixes before shorter single-letter prefixes. |
| **Transit Days / Extra Days Rule** | `internal/data/routing.go` (`ExtraDays`) or `internal/dispatch/dispatch.go` (`promisedDate`) | Promised date is computed in one line in `Dispatch`. |
| **New Validation Rule / Priority** | `internal/pricing/pricing.go` (`ValidateOrder`) | Remember: each validation step checks both `from` and `to` before advancing. |

---

## 5. Verification Commands

```bash
make verify                         # Full gate: race tests + worked examples + zero-clock audit + JS syntax
make test-ac                        # AC-01..AC-10, dayBlock dispatch, BoardLookup, and CLI tests
make web                            # Launch Presentation Web UI (http://localhost:8080)
go test -count=1 ./...              # Full unit + integration + AC + CLI test suite
go test -race ./...                 # Race detector verification
./test-examples.sh                  # All 19 blocks / 22 official worked examples
./test-scale.sh                     # 1,000,000 orders throughput benchmark (AC-09)
```

---

## 6. Open TODOs

- [ ] **Demo Day Drill**: Practice at least 2–3 mock **10-minute live rule changes** (e.g., Sunday hub blackout via `SetDayAllowed`, a 3rd vehicle tier `van` between motorbike and truck, and a promotional discount/surcharge cap tweak) using custom scenario JSONL files to verify turnaround speed under time pressure.
- [ ] **Final Pre-Submission Check**: Run `go test -race -count=1 ./...`, `./test-examples.sh`, and `./test-scale.sh` after any final `cmd/web` commits, and ensure no untracked binaries or temp files are committed.
