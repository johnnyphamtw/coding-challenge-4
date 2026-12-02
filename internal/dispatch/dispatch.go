package dispatch

import (
	"sort"
	"sync"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/models"
	"mini-delivery/internal/normalize"
)

const blockFullMask = ^uint64(0)

// dayBlock stores remaining capacity (in grams) for a contiguous 64-day window
// [blockID*64, blockID*64 + 63]. When all 64 bits of touched are set, maxRem
// equals the exact maximum remaining capacity across all 64 days, allowing safe
// O(1) skipping of saturated 64-day blocks without ever skipping an earlier day
// that still has partial capacity.
type dayBlock struct {
	touched uint64
	rems    [64]int
	maxRem  int
}

type hubCalendar struct {
	blocks map[int]*dayBlock // blockID (= dayNum >> 6) -> 64-day block
}

// DayPredicate optionally restricts which pickup days are open for a hub
// (e.g., holiday or weekend blackouts). Nil means every day is open.
type DayPredicate func(normHub string, day time.Time) bool

type HubState struct {
	mu             sync.Mutex
	calendars      map[string]*hubCalendar // normHub -> calendar
	capacityLookup *data.BoardLookup[models.HubCapacity]
	DayAllowed     DayPredicate // optional adaptability hook; nil = all days open
}

func NewHubState(capacityLookup *data.BoardLookup[models.HubCapacity]) *HubState {
	return &HubState{
		calendars:      make(map[string]*hubCalendar),
		capacityLookup: capacityLookup,
	}
}

type DispatchResult struct {
	PickupDate   time.Time
	PromisedDate time.Time
}

func dayNum(t time.Time) int {
	return int(t.UTC().Unix() / 86400)
}

func dayTime(d int) time.Time {
	return time.Unix(int64(d)*86400, 0).UTC()
}

func (hs *HubState) getCapacity(normHub string, date time.Time) int {
	board := hs.capacityLookup.Lookup(date)
	if board == nil {
		return 0
	}
	return board.Hubs[normHub]
}

func (hs *HubState) getRemaining(normHub string, d int) int {
	if cal := hs.calendars[normHub]; cal != nil {
		if blk, ok := cal.blocks[d>>6]; ok {
			idx := uint(d & 63)
			if (blk.touched & (uint64(1) << idx)) != 0 {
				return blk.rems[idx]
			}
		}
	}
	return hs.getCapacity(normHub, dayTime(d))
}

func (hs *HubState) deduct(normHub string, d int, amount int) {
	cal := hs.calendars[normHub]
	if cal == nil {
		cal = &hubCalendar{blocks: make(map[int]*dayBlock)}
		hs.calendars[normHub] = cal
	}
	blkID := d >> 6
	blk := cal.blocks[blkID]
	if blk == nil {
		blk = &dayBlock{}
		cal.blocks[blkID] = blk
	}
	idx := uint(d & 63)
	bit := uint64(1) << idx
	wasFullBlock := blk.touched == blockFullMask

	var oldRem int
	if (blk.touched & bit) != 0 {
		oldRem = blk.rems[idx]
	} else {
		oldRem = hs.getCapacity(normHub, dayTime(d))
		blk.touched |= bit
	}

	newRem := oldRem - amount
	blk.rems[idx] = newRem

	if blk.touched == blockFullMask {
		if !wasFullBlock || oldRem == blk.maxRem {
			m := blk.rems[0]
			for i := 1; i < 64; i++ {
				if blk.rems[i] > m {
					m = blk.rems[i]
				}
			}
			blk.maxRem = m
		}
	}
}

func resolveHubPair(vehicle models.Vehicle, originProvince, originRegion, originalProvince string, ds *data.DataStore) (normPreHub, normPostHub string) {
	if vehicle == models.VehicleTruck {
		r := normalize.Name(originRegion)
		return r, r
	}
	normPre := normalize.Name(originalProvince)
	if ds.Mapping != nil {
		if normNew, ok := ds.Mapping.OldToNewProv[normPre]; ok {
			return normPre, normNew
		}
	}
	return normPre, normalize.Name(originProvince)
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

	orderDay := dayNum(orderDate)
	mergerDay := dayNum(ds.MergerDate)
	normPreHub, normPostHub := resolveHubPair(vehicle, originProvince, originRegion, originalProvince, ds)

	// 1. Check daily capacity of the origin hub on orderDate (TOO_HEAVY is the last check)
	normOrderHub := normPostHub
	if orderDay < mergerDay {
		normOrderHub = normPreHub
	}
	dailyCap := hubState.getCapacity(normOrderHub, orderDate)
	if dailyCap == 0 || chargeableG > dailyCap {
		reason := models.ReasonTooHeavy
		return nil, &reason
	}

	// 2. Search for earliest candidate pickup day >= orderDate
	d := orderDay
	for {
		normDayHub := normPostHub
		if d < mergerDay {
			normDayHub = normPreHub
		}

		// Safe O(1) block skip: only when all 64 days in the block are touched AND maxRem < chargeableG.
		if cal := hubState.calendars[normDayHub]; cal != nil {
			blkID := d >> 6
			if blk, ok := cal.blocks[blkID]; ok && blk.touched == blockFullMask && blk.maxRem < chargeableG {
				nextD := (blkID + 1) << 6
				if vehicle == models.VehicleMotorbike && d < mergerDay && nextD > mergerDay {
					nextD = mergerDay
				}
				if nextD > d {
					d = nextD
					continue
				}
			}
		}

		dayT := dayTime(d)
		if hubState.DayAllowed != nil && !hubState.DayAllowed(normDayHub, dayT) {
			d++
			continue
		}

		rem := hubState.getRemaining(normDayHub, d)
		if rem >= chargeableG {
			hubState.deduct(normDayHub, d, chargeableG)
			pickupDate := dayT
			promisedDate := pickupDate.AddDate(0, 0, transitDays+extraDays)
			return &DispatchResult{
				PickupDate:   pickupDate,
				PromisedDate: promisedDate,
			}, nil
		}
		d++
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

	calCopy := make(map[string]*hubCalendar, len(hs.calendars))
	for hub, cal := range hs.calendars {
		blkCopy := make(map[int]*dayBlock, len(cal.blocks))
		for id, blk := range cal.blocks {
			b := *blk
			blkCopy[id] = &b
		}
		calCopy[hub] = &hubCalendar{blocks: blkCopy}
	}
	return &HubState{
		calendars:      calCopy,
		capacityLookup: hs.capacityLookup,
		DayAllowed:     hs.DayAllowed,
	}
}

// Reset clears all allocated capacity.
func (hs *HubState) Reset() {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.calendars = make(map[string]*hubCalendar)
}

// Snapshots returns sorted hub-day utilization records for all touched hub-days.
func (hs *HubState) Snapshots(ds *data.DataStore) []HubDaySnapshot {
	hs.mu.Lock()
	defer hs.mu.Unlock()

	var out []HubDaySnapshot
	for normHub, cal := range hs.calendars {
		for blkID, blk := range cal.blocks {
			base := blkID << 6
			for i := 0; i < 64; i++ {
				if (blk.touched & (uint64(1) << uint(i))) == 0 {
					continue
				}
				d := dayTime(base + i)
				rem := blk.rems[i]
				capG := hs.getCapacity(normHub, d)
				usedG := capG - rem
				if usedG < 0 {
					usedG = 0
				}
				pct := 0.0
				if capG > 0 {
					pct = float64(usedG) * 100.0 / float64(capG)
				}
				out = append(out, HubDaySnapshot{
					Hub:        ds.DisplayName(normHub),
					NormHub:    normHub,
					Date:       d.Format("2006-01-02"),
					DailyCapG:  capG,
					UsedG:      usedG,
					RemainingG: rem,
					UtilPct:    pct,
				})
			}
		}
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

func (hs *HubState) effectiveRemaining(normHub string, d int, ov *HubOverride) int {
	date := dayTime(d)
	capG := hs.effectiveCapacity(normHub, date, ov)
	if ov != nil && (ov.CapacityOverrideG != nil || (ov.BlockedHub != "" && normalize.Name(ov.BlockedHub) == normHub)) {
		baseCap := hs.getCapacity(normHub, date)
		used := 0
		if cal := hs.calendars[normHub]; cal != nil {
			if blk, ok := cal.blocks[d>>6]; ok {
				idx := uint(d & 63)
				if (blk.touched & (uint64(1) << idx)) != 0 {
					used = baseCap - blk.rems[idx]
					if used < 0 {
						used = 0
					}
				}
			}
		}
		rem := capG - used
		if rem < 0 {
			rem = 0
		}
		return rem
	}
	return hs.getRemaining(normHub, d)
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

	orderDay := dayNum(orderDate)
	mergerDay := dayNum(ds.MergerDate)
	normPreHub, normPostHub := resolveHubPair(vehicle, originProvince, originRegion, originalProvince, ds)

	normOrderHub := normPostHub
	if orderDay < mergerDay {
		normOrderHub = normPreHub
	}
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
		rem := hubState.effectiveRemaining(normOrderHub, orderDay, ov)
		traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
			Date:             orderDate.Format("2006-01-02"),
			Hub:              ds.DisplayName(normOrderHub),
			DailyCapG:        dailyCap,
			RemainingBeforeG: rem,
			RemainingAfterG:  rem,
			Selected:         false,
			Note:             note,
		})
		return traceRes, &reason
	}

	hasCapOverride := ov != nil && (ov.CapacityOverrideG != nil || ov.BlockedHub != "")
	d := orderDay
	for steps := 0; steps < 365; steps++ {
		normDayHub := normPostHub
		if d < mergerDay {
			normDayHub = normPreHub
		}
		dayT := dayTime(d)
		dispHub := ds.DisplayName(normDayHub)

		if !hasCapOverride {
			if cal := hubState.calendars[normDayHub]; cal != nil {
				blkID := d >> 6
				if blk, ok := cal.blocks[blkID]; ok && blk.touched == blockFullMask && blk.maxRem < chargeableG {
					nextD := (blkID + 1) << 6
					if vehicle == models.VehicleMotorbike && d < mergerDay && nextD > mergerDay {
						nextD = mergerDay
					}
					if nextD > d {
						nextT := dayTime(nextD)
						traceRes.FastForwardUsed = true
						traceRes.FastForwardTo = nextT.Format("2006-01-02")
						traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
							Date:          dayT.Format("2006-01-02"),
							Hub:           dispHub,
							DailyCapG:     hubState.effectiveCapacity(normDayHub, dayT, ov),
							FastForwarded: true,
							Note:          "O(1) 64-day block fast-forward to " + nextT.Format("2006-01-02"),
						})
						d = nextD
						continue
					}
				}
			}
		}

		if hubState.DayAllowed != nil && !hubState.DayAllowed(normDayHub, dayT) {
			traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
				Date:             dayT.Format("2006-01-02"),
				Hub:              dispHub,
				DailyCapG:        hubState.effectiveCapacity(normDayHub, dayT, ov),
				RemainingBeforeG: hubState.effectiveRemaining(normDayHub, d, ov),
				RemainingAfterG:  hubState.effectiveRemaining(normDayHub, d, ov),
				Selected:         false,
				Note:             "Hub closed by day policy — rolling over to next day",
			})
			d++
			continue
		}

		dayCap := hubState.effectiveCapacity(normDayHub, dayT, ov)
		rem := hubState.effectiveRemaining(normDayHub, d, ov)
		if rem >= chargeableG {
			if !hasCapOverride {
				hubState.deduct(normDayHub, d, chargeableG)
			}
			remAfter := rem - chargeableG
			pickupDate := dayT
			promisedDate := pickupDate.AddDate(0, 0, transitDays+extraDays)

			note := "Reserved capacity slot"
			if normDayHub != normOrderHub {
				note = "Hub shifted across Merger Day (" + ds.DisplayName(normOrderHub) + " → " + dispHub + ") & reserved slot"
			} else if d != orderDay {
				note = "Rolled over to next available day & reserved slot"
			}

			traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
				Date:             dayT.Format("2006-01-02"),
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
			traceRes.RolloverDays = d - orderDay
			return traceRes, nil
		}

		traceRes.CheckedDays = append(traceRes.CheckedDays, DayCheck{
			Date:             dayT.Format("2006-01-02"),
			Hub:              dispHub,
			DailyCapG:        dayCap,
			RemainingBeforeG: rem,
			RemainingAfterG:  rem,
			Selected:         false,
			Note:             "Insufficient remaining capacity — rolling over to next day",
		})
		d++
	}

	reason := models.ReasonTooHeavy
	return traceRes, &reason
}
