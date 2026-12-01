package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/dispatch"
	"mini-delivery/internal/models"
	"mini-delivery/internal/normalize"
	"mini-delivery/internal/pricing"
)

// RuleOverrides configures live "What-If" sandbox parameters without recompiling the engine.
type RuleOverrides struct {
	DateOverride          string   `json:"date_override,omitempty"`
	PetrolPriceOverride   *int     `json:"petrol_price_override,omitempty"`
	DieselPriceOverride   *int     `json:"diesel_price_override,omitempty"`
	MotorbikeMaxKM        *int     `json:"motorbike_max_km,omitempty"`
	ExtraDayKM            *int     `json:"extra_day_km,omitempty"`
	StepSize              *int     `json:"step_size,omitempty"`
	SurchargePctPerStep   *float64 `json:"surcharge_pct_per_step,omitempty"`
	CapPercent            *float64 `json:"cap_percent,omitempty"`
	HubCapacityOverrideKG *int     `json:"hub_capacity_override_kg,omitempty"`
	BlockedHub            string   `json:"blocked_hub,omitempty"`
	DryRun                bool     `json:"dry_run,omitempty"`
}

func (o *RuleOverrides) HasRuleChanges() bool {
	if o == nil {
		return false
	}
	return o.DateOverride != "" ||
		o.PetrolPriceOverride != nil ||
		o.DieselPriceOverride != nil ||
		o.MotorbikeMaxKM != nil ||
		o.ExtraDayKM != nil ||
		o.StepSize != nil ||
		o.SurchargePctPerStep != nil ||
		o.CapPercent != nil ||
		o.HubCapacityOverrideKG != nil ||
		o.BlockedHub != ""
}

func (o *RuleOverrides) Summary() []string {
	if o == nil {
		return nil
	}
	var list []string
	if o.DateOverride != "" {
		list = append(list, fmt.Sprintf("Date → %s", o.DateOverride))
	}
	if o.PetrolPriceOverride != nil {
		list = append(list, fmt.Sprintf("Petrol → %d VND", *o.PetrolPriceOverride))
	}
	if o.DieselPriceOverride != nil {
		list = append(list, fmt.Sprintf("Diesel → %d VND", *o.DieselPriceOverride))
	}
	if o.MotorbikeMaxKM != nil {
		list = append(list, fmt.Sprintf("Motorbike Max → %d km", *o.MotorbikeMaxKM))
	}
	if o.ExtraDayKM != nil {
		list = append(list, fmt.Sprintf("Extra Day → every %d km", *o.ExtraDayKM))
	}
	if o.StepSize != nil {
		list = append(list, fmt.Sprintf("Fuel Step → %d VND", *o.StepSize))
	}
	if o.SurchargePctPerStep != nil {
		list = append(list, fmt.Sprintf("Step %% → %.1f%%", *o.SurchargePctPerStep))
	}
	if o.CapPercent != nil {
		list = append(list, fmt.Sprintf("Surcharge Cap → %.1f%%", *o.CapPercent))
	}
	if o.HubCapacityOverrideKG != nil {
		list = append(list, fmt.Sprintf("Hub Cap → %d kg", *o.HubCapacityOverrideKG))
	}
	if o.BlockedHub != "" {
		list = append(list, fmt.Sprintf("Blocked Hub → %s", o.BlockedHub))
	}
	return list
}

type ValidationCheck struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Status string `json:"status"` // "passed" | "failed" | "skipped"
	Detail string `json:"detail"`
}

type IngestStageTrace struct {
	Status          string            `json:"status"` // "passed" | "cached_duplicate" | "failed"
	OrderID         string            `json:"order_id"`
	OriginalDate    string            `json:"original_date"`
	EffectiveDate   string            `json:"effective_date"`
	PayloadHash     string            `json:"payload_hash"`
	CacheHit        bool              `json:"cache_hit"`
	CacheSizeBefore int               `json:"cache_size_before"`
	CacheSizeAfter  int               `json:"cache_size_after"`
	Validations     []ValidationCheck `json:"validations"`
	RejectionReason string            `json:"rejection_reason,omitempty"`
}

type AddressResolutionDetail struct {
	RawProvince      string `json:"raw_province"`
	RawDistrict      string `json:"raw_district"`
	RawWard          string `json:"raw_ward"`
	NormProvince     string `json:"norm_province"`
	NormDistrict     string `json:"norm_district"`
	NormWard         string `json:"norm_ward"`
	PrefixStripped   bool   `json:"prefix_stripped"`
	InputFormat      string `json:"input_format"` // "pre_merger" | "old_format_with_district" | "new_format_no_district"
	MappingApplied   bool   `json:"mapping_applied"`
	MappingKey       string `json:"mapping_key,omitempty"`
	ResolvedProvince string `json:"resolved_province"`
	ResolvedDistrict string `json:"resolved_district"`
	ResolvedWard     string `json:"resolved_ward"`
	Region           string `json:"region"`
	Depot            string `json:"depot"`
	Error            string `json:"error,omitempty"`
}

type AddressStageTrace struct {
	Status          string                  `json:"status"` // "passed" | "failed" | "skipped"
	PostMerger      bool                    `json:"post_merger"`
	MergerDate      string                  `json:"merger_date"`
	EraLabel        string                  `json:"era_label"`
	From            AddressResolutionDetail `json:"from"`
	To              AddressResolutionDetail `json:"to"`
	RejectionReason string                  `json:"rejection_reason,omitempty"`
}

type LaneStageTrace struct {
	Status             string `json:"status"` // "passed" | "skipped"
	Lane               string `json:"lane"`
	ComparisonRule     string `json:"comparison_rule"`
	DistanceRuleActive bool   `json:"distance_rule_active"`
	RoadsEffectiveDate string `json:"roads_effective_date"`
	PolicyMode         string `json:"policy_mode"`
}

type RoutingStageTrace struct {
	Status           string          `json:"status"` // "passed" | "failed" | "skipped"
	Mode             string          `json:"mode"`   // "dijkstra" | "lane_based"
	Vehicle          string          `json:"vehicle"`
	VehicleReason    string          `json:"vehicle_reason"`
	FromDepot        string          `json:"from_depot"`
	ToDepot          string          `json:"to_depot"`
	DistanceKM       *int            `json:"distance_km"`
	DirectDistanceKM *int            `json:"direct_distance_km,omitempty"`
	IndirectBeat     bool            `json:"indirect_beat"`
	ExtraDays        int             `json:"extra_days"`
	MotorbikeMaxKM   int             `json:"motorbike_max_km"`
	ExtraDayKM       int             `json:"extra_day_km"`
	PathNodes        []string        `json:"path_nodes,omitempty"`
	PathHops         []data.RouteHop `json:"path_hops,omitempty"`
	RejectionReason  string          `json:"rejection_reason,omitempty"`
}

type RoundingDetail struct {
	Step        int    `json:"step"`
	Name        string `json:"name"`
	Rule        string `json:"rule"`
	RawExpr     string `json:"raw_expr"`
	ResultValue string `json:"result_value"`
	Applied     bool   `json:"applied"`
}

type PricingStageTrace struct {
	Status             string            `json:"status"` // "passed" | "skipped"
	ActualWeightG      int               `json:"actual_weight_g"`
	HasDimensions      bool              `json:"has_dimensions"`
	LengthCM           *int              `json:"length_cm,omitempty"`
	WidthCM            *int              `json:"width_cm,omitempty"`
	HeightCM           *int              `json:"height_cm,omitempty"`
	VolumeCM3          int               `json:"volume_cm3"`
	VolumetricWeightG  int               `json:"volumetric_weight_g"`
	ChargeableWeightG  int               `json:"chargeable_weight_g"`
	VolumetricOverride bool              `json:"volumetric_override"`
	LaneConfig         models.LaneConfig `json:"lane_config"`
	ExtraBlocks        int               `json:"extra_blocks"`
	BaseFee            int               `json:"base_fee"`
	BaseFeeFormula     string            `json:"base_fee_formula"`
	FuelType           string            `json:"fuel_type"` // "petrol" | "diesel"
	FuelBoardDate      string            `json:"fuel_board_date"`
	FuelPrice          int               `json:"fuel_price"`
	FuelOverridden     bool              `json:"fuel_overridden"`
	RefPrice           int               `json:"ref_price"`
	StepSize           int               `json:"step_size"`
	Steps              int               `json:"steps"`
	PctPerStep         float64           `json:"pct_per_step"`
	RawPct             float64           `json:"raw_pct"`
	AppliedPct         float64           `json:"applied_pct"`
	CapPercent         float64           `json:"cap_percent"`
	Capped             bool              `json:"capped"`
	Surcharge          int               `json:"surcharge"`
	SurchargeFormula   string            `json:"surcharge_formula"`
	RawTotal           int               `json:"raw_total"`
	RoundingDelta      int               `json:"rounding_delta"`
	Total              int               `json:"total"`
	TotalFormula       string            `json:"total_formula"`
	Roundings          []RoundingDetail  `json:"roundings"`
}

type DispatchStageTrace struct {
	Status                 string              `json:"status"` // "passed" | "failed" | "skipped"
	OrderHub               string              `json:"order_hub"`
	FinalHub               string              `json:"final_hub"`
	HubType                string              `json:"hub_type"`
	HubShiftedAcrossMerger bool                `json:"hub_shifted_across_merger"`
	OrderDateDailyCapG     int                 `json:"order_date_daily_cap_g"`
	FinalHubDailyCapG      int                 `json:"final_hub_daily_cap_g"`
	RemainingBeforeG       int                 `json:"remaining_before_g"`
	RemainingAfterG        int                 `json:"remaining_after_g"`
	RolloverDays           int                 `json:"rollover_days"`
	FastForwardUsed        bool                `json:"fast_forward_used"`
	FastForwardTo          string              `json:"fast_forward_to,omitempty"`
	CheckedDays            []dispatch.DayCheck `json:"checked_days"`
	TransitDays            int                 `json:"transit_days"`
	ExtraDays              int                 `json:"extra_days"`
	TotalTransitDays       int                 `json:"total_transit_days"`
	PickupDate             string              `json:"pickup_date,omitempty"`
	PromisedDate           string              `json:"promised_date,omitempty"`
	RejectionReason        string              `json:"rejection_reason,omitempty"`
}

type PipelineTrace struct {
	DurationUS      float64            `json:"duration_us"`
	FailedStage     int                `json:"failed_stage"` // 0 = quoted/duplicate, 1..6 = rejected stage
	DryRun          bool               `json:"dry_run"`
	ActiveOverrides []string           `json:"active_overrides,omitempty"`
	Stage1          IngestStageTrace   `json:"stage1"`
	Stage2          AddressStageTrace  `json:"stage2"`
	Stage3          LaneStageTrace     `json:"stage3"`
	Stage4          RoutingStageTrace  `json:"stage4"`
	Stage5          PricingStageTrace  `json:"stage5"`
	Stage6          DispatchStageTrace `json:"stage6"`
}

// Reset clears the engine's deduplication cache and hub dispatch state.
func (e *Engine) Reset() {
	e.cache = make(map[string][]byte)
	e.hubState.Reset()
}

// CacheSize returns the number of unique order_ids currently memoized.
func (e *Engine) CacheSize() int {
	return len(e.cache)
}

// HubSnapshots returns current hub-day capacity utilization.
func (e *Engine) HubSnapshots() []dispatch.HubDaySnapshot {
	return e.hubState.Snapshots(e.ds)
}

// DataStore returns the underlying reference data store.
func (e *Engine) DataStore() *data.DataStore {
	return e.ds
}

// ProcessOrderWithTrace runs the exact engine pipeline while collecting full stage-by-stage telemetry.
// When overrides is nil and DryRun is false, its QuoteOutput is guaranteed identical to ProcessOrder.
func (e *Engine) ProcessOrderWithTrace(raw *models.RawOrder, overrides *RuleOverrides) (models.QuoteOutput, PipelineTrace) {
	start := time.Now()

	dryRun := overrides != nil && (overrides.DryRun || overrides.HasRuleChanges())

	// Copy raw order so overrides never mutate caller's struct
	orderCopy := *raw
	effectiveDateStr := orderCopy.CreatedAt
	if overrides != nil && overrides.DateOverride != "" {
		effectiveDateStr = overrides.DateOverride
		orderCopy.CreatedAt = effectiveDateStr
	}

	rawBytes, _ := json.Marshal(&orderCopy)
	sum := sha256.Sum256(rawBytes)
	shortHash := hex.EncodeToString(sum[:6])

	trace := PipelineTrace{
		DryRun:          dryRun,
		ActiveOverrides: overrides.Summary(),
		Stage1: IngestStageTrace{
			OrderID:         orderCopy.OrderID,
			OriginalDate:    raw.CreatedAt,
			EffectiveDate:   effectiveDateStr,
			PayloadHash:     shortHash,
			CacheSizeBefore: len(e.cache),
			CacheSizeAfter:  len(e.cache),
		},
		Stage2: AddressStageTrace{
			Status:     "skipped",
			MergerDate: e.ds.MergerDate.Format("2006-01-02"),
		},
		Stage3: LaneStageTrace{
			Status:             "skipped",
			RoadsEffectiveDate: e.ds.RoadsDate.Format("2006-01-02"),
		},
		Stage4: RoutingStageTrace{Status: "skipped"},
		Stage5: PricingStageTrace{Status: "skipped"},
		Stage6: DispatchStageTrace{Status: "skipped"},
	}

	// Stage 1a: Deduplication cache check (only short-circuits when NOT in dry-run/sandbox mode)
	if !dryRun {
		if cached, ok := e.cache[orderCopy.OrderID]; ok {
			var q models.QuoteOutput
			_ = json.Unmarshal(cached, &q)
			q.Duplicate = true
			trace.Stage1.Status = "cached_duplicate"
			trace.Stage1.CacheHit = true
			trace.Stage1.Validations = []ValidationCheck{
				{
					Code:   "IDEMPOTENCY_CACHE",
					Label:  "Deduplication Cache Lookup",
					Status: "passed",
					Detail: fmt.Sprintf("Cache HIT for order_id %q — returned memoized quote with duplicate=true (hub capacity untouched)", orderCopy.OrderID),
				},
			}
			trace.DurationUS = float64(time.Since(start).Microseconds())
			if trace.DurationUS == 0 {
				trace.DurationUS = float64(time.Since(start).Nanoseconds()) / 1000.0
			}
			return q, trace
		}
	}

	orderDate := orderCopy.ParsedDate()
	postMerger := !orderDate.Before(e.ds.MergerDate)
	distanceActive := !orderDate.Before(e.ds.RoadsDate)

	// Stage 1b: 5-step input validation (AC-04)
	valChecks, valReason := e.validateWithTrace(&orderCopy, overrides)
	trace.Stage1.Validations = valChecks
	if valReason != nil {
		trace.Stage1.Status = "failed"
		trace.Stage1.RejectionReason = string(*valReason)
		trace.FailedStage = 1
		q := models.NewRejectedQuote(orderCopy.OrderID, *valReason)
		if !dryRun {
			e.cache[orderCopy.OrderID] = e.marshal(q)
			trace.Stage1.CacheSizeAfter = len(e.cache)
		}
		trace.DurationUS = float64(time.Since(start).Nanoseconds()) / 1000.0
		return q, trace
	}
	trace.Stage1.Status = "passed"

	// Stage 2: Temporal Address Resolution
	trace.Stage2.PostMerger = postMerger
	if postMerger {
		trace.Stage2.EraLabel = "Post-Merger Era (34 provinces, 2-tier)"
	} else {
		trace.Stage2.EraLabel = "Pre-Merger Era (63 provinces, 3-tier)"
	}

	fromResolved, fromDetail, fromReason := e.resolveOneAddressTraced(&orderCopy.From, postMerger)
	trace.Stage2.From = fromDetail
	if fromReason != nil {
		trace.Stage2.Status = "failed"
		trace.Stage2.RejectionReason = string(*fromReason)
		trace.FailedStage = 2
		q := models.NewRejectedQuote(orderCopy.OrderID, *fromReason)
		if !dryRun {
			e.cache[orderCopy.OrderID] = e.marshal(q)
			trace.Stage1.CacheSizeAfter = len(e.cache)
		}
		trace.DurationUS = float64(time.Since(start).Nanoseconds()) / 1000.0
		return q, trace
	}

	toResolved, toDetail, toReason := e.resolveOneAddressTraced(&orderCopy.To, postMerger)
	trace.Stage2.To = toDetail
	if toReason != nil {
		trace.Stage2.Status = "failed"
		trace.Stage2.RejectionReason = string(*toReason)
		trace.FailedStage = 2
		q := models.NewRejectedQuote(orderCopy.OrderID, *toReason)
		if !dryRun {
			e.cache[orderCopy.OrderID] = e.marshal(q)
			trace.Stage1.CacheSizeAfter = len(e.cache)
		}
		trace.DurationUS = float64(time.Since(start).Nanoseconds()) / 1000.0
		return q, trace
	}
	trace.Stage2.Status = "passed"

	// Stage 3: Lane Classification & Policy Date-Gating
	lane := pricing.DetermineLane(fromResolved, toResolved, postMerger)
	trace.Stage3.Status = "passed"
	trace.Stage3.Lane = string(lane)
	trace.Stage3.DistanceRuleActive = distanceActive
	if distanceActive {
		trace.Stage3.PolicyMode = "Distance-Based Routing Active (>= 2025-09-01)"
	} else {
		trace.Stage3.PolicyMode = "Lane-Based Vehicle Policy (< 2025-09-01)"
	}
	trace.Stage3.ComparisonRule = describeLaneRule(fromResolved, toResolved, lane, postMerger)

	// Stage 4: Routing & Vehicle Selection
	motorbikeMaxKM := e.ds.DistanceConfig.MotorbikeMaxKM
	if overrides != nil && overrides.MotorbikeMaxKM != nil {
		motorbikeMaxKM = *overrides.MotorbikeMaxKM
	}
	extraDayKM := e.ds.DistanceConfig.ExtraDayKM
	if overrides != nil && overrides.ExtraDayKM != nil {
		extraDayKM = *overrides.ExtraDayKM
	}

	var vehicle models.Vehicle
	var distanceKM *int
	var extraDays int

	fromDepotNorm := normalize.Name(fromResolved.Depot)
	toDepotNorm := normalize.Name(toResolved.Depot)
	trace.Stage4.FromDepot = e.ds.DisplayName(fromDepotNorm)
	trace.Stage4.ToDepot = e.ds.DisplayName(toDepotNorm)
	trace.Stage4.MotorbikeMaxKM = motorbikeMaxKM
	trace.Stage4.ExtraDayKM = extraDayKM

	if distanceActive {
		trace.Stage4.Mode = "dijkstra"
		dist, pathNodes, hops := e.ds.Roads.ShortestPathWithRoute(fromDepotNorm, toDepotNorm)
		if dist == -1 {
			trace.Stage4.Status = "failed"
			trace.Stage4.RejectionReason = string(models.ReasonNoRoute)
			trace.Stage4.VehicleReason = fmt.Sprintf("No road path between %s and %s in road graph", trace.Stage4.FromDepot, trace.Stage4.ToDepot)
			trace.FailedStage = 4
			q := models.NewRejectedQuote(orderCopy.OrderID, models.ReasonNoRoute)
			if !dryRun {
				e.cache[orderCopy.OrderID] = e.marshal(q)
				trace.Stage1.CacheSizeAfter = len(e.cache)
			}
			trace.DurationUS = float64(time.Since(start).Nanoseconds()) / 1000.0
			return q, trace
		}

		distanceKM = &dist
		vehicle = data.DetermineVehicle(dist, motorbikeMaxKM)
		extraDays = data.ExtraDays(dist, extraDayKM)

		displayNodes := make([]string, len(pathNodes))
		for i, n := range pathNodes {
			displayNodes[i] = e.ds.DisplayName(n)
		}
		displayHops := make([]data.RouteHop, len(hops))
		for i, h := range hops {
			displayHops[i] = data.RouteHop{
				From: e.ds.DisplayName(h.From),
				To:   e.ds.DisplayName(h.To),
				KM:   h.KM,
			}
		}

		directDist := e.ds.Roads.DirectDistance(fromDepotNorm, toDepotNorm)
		if directDist >= 0 {
			dd := directDist
			trace.Stage4.DirectDistanceKM = &dd
			if len(displayHops) > 1 && dist < directDist {
				trace.Stage4.IndirectBeat = true
			}
		}

		trace.Stage4.Status = "passed"
		trace.Stage4.DistanceKM = distanceKM
		trace.Stage4.PathNodes = displayNodes
		trace.Stage4.PathHops = displayHops
		trace.Stage4.Vehicle = string(vehicle)
		trace.Stage4.ExtraDays = extraDays
		if vehicle == models.VehicleMotorbike {
			trace.Stage4.VehicleReason = fmt.Sprintf("Distance %d km <= %d km threshold → motorbike (petrol)", dist, motorbikeMaxKM)
		} else {
			trace.Stage4.VehicleReason = fmt.Sprintf("Distance %d km > %d km threshold → truck (diesel)", dist, motorbikeMaxKM)
		}
	} else {
		trace.Stage4.Mode = "lane_based"
		vehicle = models.VehicleForLane(lane)
		trace.Stage4.Status = "passed"
		trace.Stage4.Vehicle = string(vehicle)
		if vehicle == models.VehicleMotorbike {
			trace.Stage4.VehicleReason = fmt.Sprintf("Lane %s → motorbike (petrol)", lane)
		} else {
			trace.Stage4.VehicleReason = fmt.Sprintf("Lane %s → truck (diesel)", lane)
		}
	}

	// Stage 5: Tiered Pricing & Stepped Fuel Surcharge (3 Roundings)
	weightG := pricing.ExtractWeight(orderCopy.WeightG)
	lengthCM := pricing.ExtractDimension(orderCopy.LengthCM)
	widthCM := pricing.ExtractDimension(orderCopy.WidthCM)
	heightCM := pricing.ExtractDimension(orderCopy.HeightCM)
	chargeableG := pricing.CalculateChargeableWeight(weightG, lengthCM, widthCM, heightCM)

	hasDims := lengthCM != nil && widthCM != nil && heightCM != nil
	volCM3 := 0
	volG := 0
	if hasDims {
		volCM3 = *lengthCM * *widthCM * *heightCM
		volG = (volCM3 + 4) / 5
	}

	laneConfig := e.ds.Fees.Lanes[lane]
	extraBlocks := 0
	if chargeableG > laneConfig.FirstBlockG && laneConfig.ExtraBlockG > 0 {
		remaining := chargeableG - laneConfig.FirstBlockG
		extraBlocks = (remaining + laneConfig.ExtraBlockG - 1) / laneConfig.ExtraBlockG
	}
	baseFee := pricing.CalculateBaseFee(laneConfig, chargeableG)

	fuelBoard, fuelBoardDate := e.ds.FuelPrices.LookupWithDate(orderDate)
	fuelBoardDateStr := ""
	if !fuelBoardDate.IsZero() {
		fuelBoardDateStr = fuelBoardDate.Format("2006-01-02")
	}

	var fuelType string
	var fuelPrice, refPrice int
	fuelOverridden := false
	if vehicle == models.VehicleMotorbike {
		fuelType = "petrol"
		if fuelBoard != nil {
			fuelPrice = fuelBoard.Petrol
		}
		refPrice = e.ds.Fees.FuelSurcharge.PetrolReference
		if overrides != nil && overrides.PetrolPriceOverride != nil {
			fuelPrice = *overrides.PetrolPriceOverride
			fuelOverridden = true
		}
	} else {
		fuelType = "diesel"
		if fuelBoard != nil {
			fuelPrice = fuelBoard.Diesel
		}
		refPrice = e.ds.Fees.FuelSurcharge.DieselReference
		if overrides != nil && overrides.DieselPriceOverride != nil {
			fuelPrice = *overrides.DieselPriceOverride
			fuelOverridden = true
		}
	}

	stepSize := e.ds.Fees.FuelSurcharge.StepSize
	if overrides != nil && overrides.StepSize != nil && *overrides.StepSize > 0 {
		stepSize = *overrides.StepSize
	}
	pctPerStep := e.ds.Fees.FuelSurcharge.SurchargePercentPerStep
	if overrides != nil && overrides.SurchargePctPerStep != nil {
		pctPerStep = *overrides.SurchargePctPerStep
	}
	capPct := e.ds.Fees.FuelSurcharge.CapPercent
	if overrides != nil && overrides.CapPercent != nil {
		capPct = *overrides.CapPercent
	}

	steps := 0
	if fuelPrice > refPrice && stepSize > 0 {
		steps = (fuelPrice - refPrice) / stepSize
	}
	rawPct := float64(steps) * pctPerStep
	appliedPct := rawPct
	capped := false
	if appliedPct > capPct {
		appliedPct = capPct
		capped = true
	}
	surcharge := pricing.CalculateSurcharge(baseFee, fuelPrice, refPrice, pctPerStep, capPct, stepSize)
	rawTotal := baseFee + surcharge
	total := pricing.CalculateTotal(baseFee, surcharge)

	baseFormula := fmt.Sprintf("%d (first %dg)", laneConfig.FirstBlock, laneConfig.FirstBlockG)
	if extraBlocks > 0 {
		baseFormula = fmt.Sprintf("%d + %d × %d = %d VND", laneConfig.FirstBlock, extraBlocks, laneConfig.PerExtraBlock, baseFee)
	}
	surchargeFormula := fmt.Sprintf("floor(%d × %.1f%%) = %d VND", baseFee, appliedPct, surcharge)
	totalFormula := fmt.Sprintf("round_half_up_1000(%d + %d = %d) = %d VND", baseFee, surcharge, rawTotal, total)

	volExpr := "No dimensions provided"
	volRes := fmt.Sprintf("%d g (actual)", weightG)
	if hasDims {
		volExpr = fmt.Sprintf("ceil(%d × %d × %d / 5) = ceil(%.2f)", *lengthCM, *widthCM, *heightCM, float64(volCM3)/5.0)
		volRes = fmt.Sprintf("%d g → max(%d, %d) = %d g", volG, weightG, volG, chargeableG)
	}
	blockExpr := fmt.Sprintf("%d g <= %d g first block → 0 extra blocks", chargeableG, laneConfig.FirstBlockG)
	if extraBlocks > 0 {
		blockExpr = fmt.Sprintf("ceil((%d - %d) / %d) = ceil(%.2f)", chargeableG, laneConfig.FirstBlockG, laneConfig.ExtraBlockG, float64(chargeableG-laneConfig.FirstBlockG)/float64(laneConfig.ExtraBlockG))
	}

	trace.Stage5 = PricingStageTrace{
		Status:             "passed",
		ActualWeightG:      weightG,
		HasDimensions:      hasDims,
		LengthCM:           lengthCM,
		WidthCM:            widthCM,
		HeightCM:           heightCM,
		VolumeCM3:          volCM3,
		VolumetricWeightG:  volG,
		ChargeableWeightG:  chargeableG,
		VolumetricOverride: hasDims && volG > weightG,
		LaneConfig:         laneConfig,
		ExtraBlocks:        extraBlocks,
		BaseFee:            baseFee,
		BaseFeeFormula:     baseFormula,
		FuelType:           fuelType,
		FuelBoardDate:      fuelBoardDateStr,
		FuelPrice:          fuelPrice,
		FuelOverridden:     fuelOverridden,
		RefPrice:           refPrice,
		StepSize:           stepSize,
		Steps:              steps,
		PctPerStep:         pctPerStep,
		RawPct:             rawPct,
		AppliedPct:         appliedPct,
		CapPercent:         capPct,
		Capped:             capped,
		Surcharge:          surcharge,
		SurchargeFormula:   surchargeFormula,
		RawTotal:           rawTotal,
		RoundingDelta:      total - rawTotal,
		Total:              total,
		TotalFormula:       totalFormula,
		Roundings: []RoundingDetail{
			{
				Step:        1,
				Name:        "Volumetric Weight (Ceiling)",
				Rule:        "ceil(L × W × H / 5)",
				RawExpr:     volExpr,
				ResultValue: volRes,
				Applied:     hasDims,
			},
			{
				Step:        2,
				Name:        "Extra Weight Blocks (Ceiling)",
				Rule:        fmt.Sprintf("ceil((chargeable - %dg) / %dg)", laneConfig.FirstBlockG, laneConfig.ExtraBlockG),
				RawExpr:     blockExpr,
				ResultValue: fmt.Sprintf("%d extra block(s) → %d VND", extraBlocks, baseFee),
				Applied:     extraBlocks > 0,
			},
			{
				Step:        3,
				Name:        "Fuel Surcharge (Floor) & Final Total (Half-Up 1,000)",
				Rule:        "surcharge = floor(base × pct%), total = round_half_up_1000(base + surcharge)",
				RawExpr:     fmt.Sprintf("floor(%.2f) = %d; %d + %d = %d (rem %d)", float64(baseFee)*appliedPct/100.0, surcharge, baseFee, surcharge, rawTotal, rawTotal%1000),
				ResultValue: fmt.Sprintf("%d VND (Δ %+d)", total, total-rawTotal),
				Applied:     true,
			},
		},
	}

	// Stage 6: Hub Capacity & Dispatch Calendar
	targetHubState := e.hubState
	if dryRun {
		targetHubState = e.hubState.Clone()
	}

	var hubOv *dispatch.HubOverride
	if overrides != nil && (overrides.HubCapacityOverrideKG != nil || overrides.BlockedHub != "") {
		hubOv = &dispatch.HubOverride{
			BlockedHub: overrides.BlockedHub,
		}
		if overrides.HubCapacityOverrideKG != nil {
			g := *overrides.HubCapacityOverrideKG * 1000
			hubOv.CapacityOverrideG = &g
		}
	}

	hubType := "Provincial Hub (Motorbike)"
	if vehicle == models.VehicleTruck {
		hubType = "Regional Hub (Truck)"
	}

	dispRes, dispReason := dispatch.DispatchTraced(
		chargeableG, orderDate, laneConfig.TransitDays, extraDays,
		vehicle, fromResolved.Province, fromResolved.Region,
		orderCopy.From.Province, e.ds, targetHubState, hubOv,
	)

	trace.Stage6 = DispatchStageTrace{
		OrderHub:               dispRes.OrderHub,
		FinalHub:               dispRes.FinalHub,
		HubType:                hubType,
		HubShiftedAcrossMerger: dispRes.HubShiftedAcrossMerger,
		OrderDateDailyCapG:     dispRes.OrderDateDailyCapG,
		FinalHubDailyCapG:      dispRes.FinalHubDailyCapG,
		RemainingBeforeG:       dispRes.RemainingBeforeG,
		RemainingAfterG:        dispRes.RemainingAfterG,
		RolloverDays:           dispRes.RolloverDays,
		FastForwardUsed:        dispRes.FastForwardUsed,
		FastForwardTo:          dispRes.FastForwardTo,
		CheckedDays:            dispRes.CheckedDays,
		TransitDays:            laneConfig.TransitDays,
		ExtraDays:              extraDays,
		TotalTransitDays:       laneConfig.TransitDays + extraDays,
	}

	if dispReason != nil {
		trace.Stage6.Status = "failed"
		trace.Stage6.RejectionReason = string(*dispReason)
		trace.FailedStage = 6
		q := models.NewRejectedQuote(orderCopy.OrderID, *dispReason)
		if !dryRun {
			e.cache[orderCopy.OrderID] = e.marshal(q)
			trace.Stage1.CacheSizeAfter = len(e.cache)
		}
		trace.DurationUS = float64(time.Since(start).Nanoseconds()) / 1000.0
		return q, trace
	}

	trace.Stage6.Status = "passed"
	trace.Stage6.PickupDate = dispRes.PickupDate.Format("2006-01-02")
	trace.Stage6.PromisedDate = dispRes.PromisedDate.Format("2006-01-02")

	q := models.NewQuotedOutput(
		orderCopy.OrderID, lane, chargeableG, baseFee, surcharge, total,
		distanceKM, dispRes.PickupDate, dispRes.PromisedDate,
	)
	if !dryRun {
		e.cache[orderCopy.OrderID] = e.marshal(q)
		trace.Stage1.CacheSizeAfter = len(e.cache)
	}
	trace.DurationUS = float64(time.Since(start).Nanoseconds()) / 1000.0
	return q, trace
}

func (e *Engine) validateWithTrace(raw *models.RawOrder, overrides *RuleOverrides) ([]ValidationCheck, *models.RejectionReason) {
	orderDate := raw.ParsedDate()
	checks := make([]ValidationCheck, 0, 5)

	// 1. NO_PRICE_BOARD
	board, boardDate := e.ds.FuelPrices.LookupWithDate(orderDate)
	hasFuelOverride := overrides != nil && (overrides.PetrolPriceOverride != nil || overrides.DieselPriceOverride != nil)
	if board == nil && !hasFuelOverride {
		r := models.ReasonNoPriceBoard
		checks = append(checks, ValidationCheck{
			Code:   string(r),
			Label:  "Fuel Price Board Exists",
			Status: "failed",
			Detail: fmt.Sprintf("No fuel price board effective on or before %s (earliest: %s)", raw.CreatedAt, e.ds.FuelPrices.FirstDate().Format("2006-01-02")),
		})
		return checks, &r
	}
	boardDetail := fmt.Sprintf("Matched board effective %s (petrol %d / diesel %d VND)", boardDate.Format("2006-01-02"), 0, 0)
	if board != nil {
		boardDetail = fmt.Sprintf("Matched board effective %s (petrol %d / diesel %d VND)", boardDate.Format("2006-01-02"), board.Petrol, board.Diesel)
	} else {
		boardDetail = "Bypassed via Sandbox fuel price override"
	}
	checks = append(checks, ValidationCheck{
		Code:   string(models.ReasonNoPriceBoard),
		Label:  "Fuel Price Board Exists",
		Status: "passed",
		Detail: boardDetail,
	})

	// 2. UNKNOWN_PROVINCE
	for _, pair := range []struct {
		side string
		addr *models.RawAddress
	}{{"from", &raw.From}, {"to", &raw.To}} {
		normProv := normalize.Name(pair.addr.Province)
		if !e.ds.Provinces[normProv] {
			r := models.ReasonUnknownProvince
			checks = append(checks, ValidationCheck{
				Code:   string(r),
				Label:  "Provinces in Catalog",
				Status: "failed",
				Detail: fmt.Sprintf("%s.province %q (normalized: %q) not in catalog", pair.side, pair.addr.Province, normProv),
			})
			return checks, &r
		}
	}
	checks = append(checks, ValidationCheck{
		Code:   string(models.ReasonUnknownProvince),
		Label:  "Provinces in Catalog",
		Status: "passed",
		Detail: fmt.Sprintf("Both %q and %q found in catalog", raw.From.Province, raw.To.Province),
	})

	// 3. MISSING_DISTRICT (pre-merger only)
	if orderDate.Before(e.ds.MergerDate) {
		for _, pair := range []struct {
			side string
			addr *models.RawAddress
		}{{"from", &raw.From}, {"to", &raw.To}} {
			dist := pair.addr.GetDistrict()
			if dist == nil || strings.TrimSpace(*dist) == "" {
				r := models.ReasonMissingDistrict
				checks = append(checks, ValidationCheck{
					Code:   string(r),
					Label:  "District Required (Pre-Merger)",
					Status: "failed",
					Detail: fmt.Sprintf("%s.district is missing for pre-merger date %s", pair.side, raw.CreatedAt),
				})
				return checks, &r
			}
		}
		checks = append(checks, ValidationCheck{
			Code:   string(models.ReasonMissingDistrict),
			Label:  "District Required (Pre-Merger)",
			Status: "passed",
			Detail: "Both addresses supply district (required before 2025-07-01)",
		})
	} else {
		checks = append(checks, ValidationCheck{
			Code:   string(models.ReasonMissingDistrict),
			Label:  "District Required (Pre-Merger)",
			Status: "skipped",
			Detail: "Post-merger (>= 2025-07-01): district is optional (2-tier model)",
		})
	}

	// 4. BAD_WEIGHT
	if !isPositiveWhole(raw.WeightG) {
		r := models.ReasonBadWeight
		checks = append(checks, ValidationCheck{
			Code:   string(r),
			Label:  "Positive Integer Weight",
			Status: "failed",
			Detail: fmt.Sprintf("weight_g (%v) must be a positive whole number", raw.WeightG),
		})
		return checks, &r
	}
	checks = append(checks, ValidationCheck{
		Code:   string(models.ReasonBadWeight),
		Label:  "Positive Integer Weight",
		Status: "passed",
		Detail: fmt.Sprintf("weight_g = %d g", pricing.ExtractWeight(raw.WeightG)),
	})

	// 5. BAD_DIMENSIONS
	hasAny := raw.LengthCM != nil || raw.WidthCM != nil || raw.HeightCM != nil
	allValid := isPositiveWhole(raw.LengthCM) && isPositiveWhole(raw.WidthCM) && isPositiveWhole(raw.HeightCM)
	if hasAny && !allValid {
		r := models.ReasonBadDimensions
		checks = append(checks, ValidationCheck{
			Code:   string(r),
			Label:  "Valid Dimensions (L/W/H)",
			Status: "failed",
			Detail: fmt.Sprintf("Incomplete or non-positive dimensions (L=%v, W=%v, H=%v)", raw.LengthCM, raw.WidthCM, raw.HeightCM),
		})
		return checks, &r
	}
	dimDetail := "No dimensions provided (actual weight only)"
	if hasAny {
		dimDetail = fmt.Sprintf("%v × %v × %v cm", raw.LengthCM, raw.WidthCM, raw.HeightCM)
	}
	checks = append(checks, ValidationCheck{
		Code:   string(models.ReasonBadDimensions),
		Label:  "Valid Dimensions (L/W/H)",
		Status: "passed",
		Detail: dimDetail,
	})

	return checks, nil
}

func isPositiveWhole(v interface{}) bool {
	if v == nil {
		return false
	}
	switch val := v.(type) {
	case float64:
		return val > 0 && val == math.Floor(val)
	case int:
		return val > 0
	case int64:
		return val > 0
	case json.Number:
		f, err := val.Float64()
		return err == nil && f > 0 && f == math.Floor(f)
	default:
		return false
	}
}

func (e *Engine) resolveOneAddressTraced(addr *models.RawAddress, postMerger bool) (
	*models.ResolvedAddress, AddressResolutionDetail, *models.RejectionReason) {

	province := addr.Province
	district := addr.GetDistrict()
	ward := addr.GetWard()

	distStr := ""
	if district != nil {
		distStr = *district
	}
	wardStr := ""
	if ward != nil {
		wardStr = *ward
	}

	normProv := normalize.Name(province)
	normDist := normalize.Name(distStr)
	normWard := normalize.Name(wardStr)

	prefixStripped := (strings.ToLower(strings.TrimSpace(province)) != normProv) ||
		(distStr != "" && strings.ToLower(strings.TrimSpace(distStr)) != normDist) ||
		(wardStr != "" && strings.ToLower(strings.TrimSpace(wardStr)) != normWard)

	detail := AddressResolutionDetail{
		RawProvince:    province,
		RawDistrict:    distStr,
		RawWard:        wardStr,
		NormProvince:   normProv,
		NormDistrict:   normDist,
		NormWard:       normWard,
		PrefixStripped: prefixStripped,
	}

	if !postMerger {
		region := e.ds.Regions[normProv]
		detail.InputFormat = "pre_merger"
		detail.ResolvedProvince = e.ds.DisplayName(normProv)
		detail.ResolvedDistrict = distStr
		detail.ResolvedWard = wardStr
		detail.Region = region
		detail.Depot = e.ds.DisplayName(normProv)
		return &models.ResolvedAddress{
			Province: province,
			District: distStr,
			Ward:     wardStr,
			Region:   region,
			Depot:    province,
		}, detail, nil
	}

	hasDistrict := district != nil && *district != ""
	if hasDistrict {
		key := normProv + "|" + normDist + "|" + normWard
		detail.InputFormat = "old_format_with_district"
		detail.MappingKey = key
		newAddr, ok := e.ds.Mapping.OldToNew[key]
		if !ok {
			r := models.ReasonUnknownWard
			detail.Error = fmt.Sprintf("Old address key %q not found in mapping.csv", key)
			return nil, detail, &r
		}
		normNewProv := normalize.Name(newAddr.Province)
		region := e.ds.Regions[normNewProv]
		detail.MappingApplied = true
		detail.ResolvedProvince = newAddr.Province
		detail.ResolvedDistrict = "" // dropped in 2-tier model
		detail.ResolvedWard = newAddr.Ward
		detail.Region = region
		detail.Depot = e.ds.DisplayName(normProv)
		return &models.ResolvedAddress{
			Province: newAddr.Province,
			District: *district,
			Ward:     newAddr.Ward,
			Region:   region,
			Depot:    province,
		}, detail, nil
	}

	newKey := normProv + "|" + normWard
	detail.InputFormat = "new_format_no_district"
	detail.MappingKey = newKey
	oldProv, ok := e.ds.Mapping.NewAddrSet[newKey]
	if !ok {
		r := models.ReasonUnknownNewAddr
		detail.Error = fmt.Sprintf("New address key %q not found in post-merger catalog", newKey)
		return nil, detail, &r
	}
	region := e.ds.Regions[normProv]
	detail.MappingApplied = true
	detail.ResolvedProvince = e.ds.DisplayName(normProv)
	detail.ResolvedDistrict = ""
	detail.ResolvedWard = wardStr
	detail.Region = region
	detail.Depot = oldProv
	return &models.ResolvedAddress{
		Province: province,
		District: "",
		Ward:     wardStr,
		Region:   region,
		Depot:    oldProv,
	}, detail, nil
}

func describeLaneRule(from, to *models.ResolvedAddress, lane models.Lane, postMerger bool) string {
	switch lane {
	case models.LaneLocal:
		if postMerger {
			return fmt.Sprintf("Same Province (%s) & Same Post-Merger Ward (%s)", from.Province, from.Ward)
		}
		return fmt.Sprintf("Same Province (%s) & Same Pre-Merger District (%s)", from.Province, from.District)
	case models.LaneSameProvince:
		if postMerger {
			return fmt.Sprintf("Same Province (%s), Different Wards (%s ≠ %s)", from.Province, from.Ward, to.Ward)
		}
		return fmt.Sprintf("Same Province (%s), Different Districts (%s ≠ %s)", from.Province, from.District, to.District)
	case models.LaneSameRegion:
		return fmt.Sprintf("Different Provinces (%s → %s), Same Region (%s)", from.Province, to.Province, from.Region)
	default:
		return fmt.Sprintf("Different Regions (%s → %s)", from.Region, to.Region)
	}
}
