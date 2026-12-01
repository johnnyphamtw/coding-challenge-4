package dispatch

import (
	"sort"
	"strings"
	"sync"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/models"
	"mini-delivery/internal/normalize"
)

type HubState struct {
	mu             sync.Mutex
	remaining      map[string]int       // key: "normHub|YYYY-MM-DD" -> remaining grams
	firstAvailable map[string]time.Time // normHub -> earliest date that may have capacity > 0
	capacityLookup *data.BoardLookup[models.HubCapacity]
}

func NewHubState(capacityLookup *data.BoardLookup[models.HubCapacity]) *HubState {
	return &HubState{
		remaining:      make(map[string]int),
		firstAvailable: make(map[string]time.Time),
		capacityLookup: capacityLookup,
	}
}

type DispatchResult struct {
	PickupDate   time.Time
	PromisedDate time.Time
}

func (hs *HubState) getCapacity(normHub string, date time.Time) int {
	board := hs.capacityLookup.Lookup(date)
	if board == nil {
		return 0
	}
	return board.Hubs[normHub]
}

func (hs *HubState) getRemaining(normHub string, date time.Time) int {
	key := normHub + "|" + date.Format("2006-01-02")
	if rem, ok := hs.remaining[key]; ok {
		return rem
	}
	cap := hs.getCapacity(normHub, date)
	hs.remaining[key] = cap
	return cap
}

func (hs *HubState) deduct(normHub string, date time.Time, amount int) {
	key := normHub + "|" + date.Format("2006-01-02")
	rem := hs.getRemaining(normHub, date)
	newRem := rem - amount
	hs.remaining[key] = newRem

	// If this day is completely full (0 remaining) and matches firstAvailable, advance it
	if newRem <= 0 {
		firstAvail, ok := hs.firstAvailable[normHub]
		if !ok || !firstAvail.After(date) {
			nextDay := date.AddDate(0, 0, 1)
			for {
				nextKey := normHub + "|" + nextDay.Format("2006-01-02")
				if r, exists := hs.remaining[nextKey]; exists && r <= 0 {
					nextDay = nextDay.AddDate(0, 0, 1)
				} else {
					break
				}
			}
			hs.firstAvailable[normHub] = nextDay
		}
	}
}

func resolveHub(vehicle models.Vehicle, originProvince, originRegion, originalProvince string, candidateDay time.Time, ds *data.DataStore) string {
	if vehicle == models.VehicleTruck {
		return originRegion
	}
	// Motorbike
	if candidateDay.Before(ds.MergerDate) {
		return originalProvince
	}
	// Post-merger candidate day: check O(1) map first
	normOld := normalize.Name(originalProvince)
	if normNew, ok := ds.Mapping.OldToNewProv[normOld]; ok {
		return normNew
	}
	return originProvince
}

func Dispatch(
	chargeableG int,
	orderDate time.Time,
	transitDays int,
	extraDays int,
	vehicle models.Vehicle,
	originProvince string,
	originRegion string,
	originalProvince string,
	ds *data.DataStore,
	hubState *HubState,
) (*DispatchResult, *models.RejectionReason) {
	hubState.mu.Lock()
	defer hubState.mu.Unlock()

	// 1. Check daily capacity of the origin hub on orderDate
	orderHub := resolveHub(vehicle, originProvince, originRegion, originalProvince, orderDate, ds)
	normOrderHub := normalize.Name(orderHub)
	dailyCap := hubState.getCapacity(normOrderHub, orderDate)
	if dailyCap == 0 || chargeableG > dailyCap {
		reason := models.ReasonTooHeavy
		return nil, &reason
	}

	// 2. Search for earliest candidate pickup day
	candidateDay := orderDate
	for {
		dayHub := resolveHub(vehicle, originProvince, originRegion, originalProvince, candidateDay, ds)
		normDayHub := normalize.Name(dayHub)

		// Fast-forward candidateDay if this hub's earlier days are completely full
		if firstAvail, ok := hubState.firstAvailable[normDayHub]; ok && candidateDay.Before(firstAvail) {
			candidateDay = firstAvail
			// Re-resolve hub in case advancing date crossed merger boundary
			continue
		}

		rem := hubState.getRemaining(normDayHub, candidateDay)
		if rem >= chargeableG {
			hubState.deduct(normDayHub, candidateDay, chargeableG)
			pickupDate := candidateDay
			promisedDate := pickupDate.AddDate(0, 0, transitDays+extraDays)
			return &DispatchResult{
				PickupDate:   pickupDate,
				PromisedDate: promisedDate,
			}, nil
		}
		candidateDay = candidateDay.AddDate(0, 0, 1)
	}
}

// --- Traced Dispatch & Introspection Helpers (for Web UI & Sandbox) ---

type HubOverride struct {
	CapacityOverrideG *int
	BlockedHub        string
}

type DayCheck struct {
	Date             string `json:"date"`
	Hub              string `json:"hub"`
	DailyCapG        int    `json:"daily_cap_g"`
	RemainingBeforeG int    `json:"remaining_before_g"`
	RemainingAfterG  int    `json:"remaining_after_g"`
	Selected         bool   `json:"selected"`
	FastForwarded    bool   `json:"fast_forwarded"`
	Note             string `json:"note"`
}

type DispatchTraceResult struct {
	PickupDate             time.Time  `json:"-"`
	PromisedDate           time.Time  `json:"-"`
	OrderHub               string     `json:"order_hub"`
	FinalHub               string     `json:"final_hub"`
	OrderDateDailyCapG     int        `json:"order_date_daily_cap_g"`
	FinalHubDailyCapG      int        `json:"final_hub_daily_cap_g"`
	RemainingBeforeG       int        `json:"remaining_before_g"`
	RemainingAfterG        int        `json:"remaining_after_g"`
	HubShiftedAcrossMerger bool       `json:"hub_shifted_across_merger"`
	RolloverDays           int        `json:"rollover_days"`
	FastForwardUsed        bool       `json:"fast_forward_used"`
	FastForwardTo          string     `json:"fast_forward_to,omitempty"`
	CheckedDays            []DayCheck `json:"checked_days"`
}

type HubDaySnapshot struct {
	Hub                string  `json:"hub"`
	NormHub            string  `json:"norm_hub"`
	Date               string  `json:"date"`
	DailyCapG          int     `json:"daily_cap_g"`
	UsedG              int     `json:"used_g"`
	RemainingG         int     `json:"remaining_g"`
	UtilPct            float64 `json:"util_pct"`
	FirstAvailableDate string  `json:"first_available_date,omitempty"`
}

// Clone creates an independent copy of HubState for dry-run / sandbox previews.
func (hs *HubState) Clone() *HubState {
	hs.mu.Lock()
	defer hs.mu.Unlock()

	remCopy := make(map[string]int, len(hs.remaining))
	for k, v := range hs.remaining {
		remCopy[k] = v
	}
	faCopy := make(map[string]time.Time, len(hs.firstAvailable))
	for k, v := range hs.firstAvailable {
		faCopy[k] = v
	}
	return &HubState{
		remaining:      remCopy,
		firstAvailable: faCopy,
		capacityLookup: hs.capacityLookup,
	}
}

// Reset clears all allocated capacity and fast-forward pointers.
func (hs *HubState) Reset() {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.remaining = make(map[string]int)
	hs.firstAvailable = make(map[string]time.Time)
}

// Snapshots returns sorted hub-day utilization records for all touched hub-days.
func (hs *HubState) Snapshots(ds *data.DataStore) []HubDaySnapshot {
	hs.mu.Lock()
	defer hs.mu.Unlock()

	out := make([]HubDaySnapshot, 0, len(hs.remaining))
	for key, rem := range hs.remaining {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			continue
		}
		normHub, dateStr := parts[0], parts[1]
		d, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			continue
		}
		capG := hs.getCapacity(normHub, d)
		usedG := capG - rem
		if usedG < 0 {
			usedG = 0
		}
		pct := 0.0
		if capG > 0 {
			pct = float64(usedG) * 100.0 / float64(capG)
		}
		faStr := ""
		if fa, ok := hs.firstAvailable[normHub]; ok {
			faStr = fa.Format("2006-01-02")
		}
		out = append(out, HubDaySnapshot{
			Hub:                ds.DisplayName(normHub),
			NormHub:            normHub,
			Date:               dateStr,
			DailyCapG:          capG,
			UsedG:              usedG,
			RemainingG:         rem,
			UtilPct:            pct,
			FirstAvailableDate: faStr,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].Hub < out[j].Hub
	})
	return out
}

func (hs *HubState) effectiveCapacity(normHub string, date time.Time, ov *HubOverride) int {
	if ov != nil {
		if ov.BlockedHub != "" && normalize.Name(ov.BlockedHub) == normHub {
			return 0
		}
		if ov.CapacityOverrideG != nil {
			return *ov.CapacityOverrideG
		}
	}
	return hs.getCapacity(normHub, date)
}

func (hs *HubState) effectiveRemaining(normHub string, date time.Time, ov *HubOverride) int {
	capG := hs.effectiveCapacity(normHub, date, ov)
	if ov != nil && (ov.CapacityOverrideG != nil || (ov.BlockedHub != "" && normalize.Name(ov.BlockedHub) == normHub)) {
		// In override mode, compute remaining relative to overridden capacity minus already used grams
		baseCap := hs.getCapacity(normHub, date)
		key := normHub + "|" + date.Format("2006-01-02")
		used := 0
		if existingRem, ok := hs.remaining[key]; ok {
			used = baseCap - existingRem
			if used < 0 {
				used = 0
			}
		}
		rem := capG - used
		if rem < 0 {
			rem = 0
		}
		return rem
	}
	return hs.getRemaining(normHub, date)
}

// DispatchTraced performs the exact same dispatch algorithm as Dispatch,
// while collecting full step-by-step trace details and supporting sandbox overrides.
func DispatchTraced(
	chargeableG int,
	orderDate time.Time,
	transitDays int,
	extraDays int,
	vehicle models.Vehicle,
	originProvince string,
	originRegion string,
	originalProvince string,
	ds *data.DataStore,
	hubState *HubState,
	ov *HubOverride,
) (*DispatchTraceResult, *models.RejectionReason) {
	hubState.mu.Lock()
	defer hubState.mu.Unlock()

	orderHub := resolveHub(vehicle, originProvince, originRegion, originalProvince, orderDate, ds)
	normOrderHub := normalize.Name(orderHub)
	dailyCap := hubState.effectiveCapacity(normOrderHub, orderDate, ov)

	traceRes := &DispatchTraceResult{
		OrderHub:           ds.DisplayName(normOrderHub),
		OrderDateDailyCapG: dailyCap,
	}

	if dailyCap == 0 || chargeableG > dailyCap {
		reason := models.ReasonTooHeavy
		note := "Chargeable weight exceeds hub daily capacity"
		if dailyCap == 0 {
			note = "Hub capacity is 0 g (hub unavailable or blocked in sandbox)"
		}
		traceRes.FinalHub = traceRes.OrderHub
		traceRes.FinalHubDailyCapG = dailyCap
		traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
			Date:             orderDate.Format("2006-01-02"),
			Hub:              ds.DisplayName(normOrderHub),
			DailyCapG:        dailyCap,
			RemainingBeforeG: hubState.effectiveRemaining(normOrderHub, orderDate, ov),
			RemainingAfterG:  hubState.effectiveRemaining(normOrderHub, orderDate, ov),
			Selected:         false,
			Note:             note,
		})
		return traceRes, &reason
	}

	hasCapOverride := ov != nil && (ov.CapacityOverrideG != nil || ov.BlockedHub != "")
	candidateDay := orderDate
	for steps := 0; steps < 365; steps++ {
		dayHub := resolveHub(vehicle, originProvince, originRegion, originalProvince, candidateDay, ds)
		normDayHub := normalize.Name(dayHub)
		dispHub := ds.DisplayName(normDayHub)

		if !hasCapOverride {
			if firstAvail, ok := hubState.firstAvailable[normDayHub]; ok && candidateDay.Before(firstAvail) {
				traceRes.FastForwardUsed = true
				traceRes.FastForwardTo = firstAvail.Format("2006-01-02")
				traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
					Date:          candidateDay.Format("2006-01-02"),
					Hub:           dispHub,
					DailyCapG:     hubState.effectiveCapacity(normDayHub, candidateDay, ov),
					FastForwarded: true,
					Note:          "O(1) fast-forward via firstAvailable frontier to " + firstAvail.Format("2006-01-02"),
				})
				candidateDay = firstAvail
				continue
			}
		}

		dayCap := hubState.effectiveCapacity(normDayHub, candidateDay, ov)
		rem := hubState.effectiveRemaining(normDayHub, candidateDay, ov)
		if rem >= chargeableG {
			if !hasCapOverride {
				hubState.deduct(normDayHub, candidateDay, chargeableG)
			}
			remAfter := rem - chargeableG
			pickupDate := candidateDay
			promisedDate := pickupDate.AddDate(0, 0, transitDays+extraDays)

			note := "Reserved capacity slot"
			if normDayHub != normOrderHub {
				note = "Hub shifted across Merger Day (" + ds.DisplayName(normOrderHub) + " → " + dispHub + ") & reserved slot"
			} else if !candidateDay.Equal(orderDate) {
				note = "Rolled over to next available day & reserved slot"
			}

			traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
				Date:             candidateDay.Format("2006-01-02"),
				Hub:              dispHub,
				DailyCapG:        dayCap,
				RemainingBeforeG: rem,
				RemainingAfterG:  remAfter,
				Selected:         true,
				Note:             note,
			})

			traceRes.PickupDate = pickupDate
			traceRes.PromisedDate = promisedDate
			traceRes.FinalHub = dispHub
			traceRes.FinalHubDailyCapG = dayCap
			traceRes.RemainingBeforeG = rem
			traceRes.RemainingAfterG = remAfter
			traceRes.HubShiftedAcrossMerger = normDayHub != normOrderHub
			traceRes.RolloverDays = int(pickupDate.Sub(orderDate).Hours() / 24)
			return traceRes, nil
		}

		traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
			Date:             candidateDay.Format("2006-01-02"),
			Hub:              dispHub,
			DailyCapG:        dayCap,
			RemainingBeforeG: rem,
			RemainingAfterG:  rem,
			Selected:         false,
			Note:             "Insufficient remaining capacity — rolling over to next day",
		})
		candidateDay = candidateDay.AddDate(0, 0, 1)
	}

	reason := models.ReasonTooHeavy
	return traceRes, &reason
}
