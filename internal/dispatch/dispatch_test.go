package dispatch

import (
	"testing"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/models"
	"mini-delivery/internal/normalize"
)

func mustDate(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func makeCapBoard(date string, hubs map[string]int) data.Board[models.HubCapacity] {
	normHubs := make(map[string]int, len(hubs))
	for k, v := range hubs {
		normHubs[normalize.Name(k)] = v
	}
	return data.Board[models.HubCapacity]{
		Date: mustDate(date),
		Data: models.HubCapacity{Hubs: normHubs},
	}
}

func newTestDataStore(mergerDate string, boards []data.Board[models.HubCapacity], oldToNewProv map[string]string) *data.DataStore {
	normMapping := make(map[string]string, len(oldToNewProv))
	for k, v := range oldToNewProv {
		normMapping[normalize.Name(k)] = normalize.Name(v)
	}
	canon := make(map[string]string)
	for _, b := range boards {
		for h := range b.Data.Hubs {
			canon[h] = h
		}
	}
	return &data.DataStore{
		MergerDate:     mustDate(mergerDate),
		Capacity:       data.NewBoardLookup(boards),
		CanonicalNames: canon,
		Mapping: &data.MappingData{
			OldToNewProv: normMapping,
		},
	}
}

func snapshotRemaining(hs *HubState, ds *data.DataStore, hub, date string) (int, bool) {
	norm := normalize.Name(hub)
	for _, snap := range hs.Snapshots(ds) {
		if snap.NormHub == norm && snap.Date == date {
			return snap.RemainingG, true
		}
	}
	return 0, false
}

func TestDispatch_PartialFillThenSpilloverDoesNotSkipEarlierDay(t *testing.T) {
	ds := newTestDataStore("2025-07-01", []data.Board[models.HubCapacity]{
		makeCapBoard("2025-06-01", map[string]int{
			"Hồ Chí Minh": 60_000,
		}),
	}, nil)
	hs := NewHubState(ds.Capacity)
	d0628 := mustDate("2025-06-28")
	d0629 := mustDate("2025-06-29")

	// Order 1: 40kg on 2025-06-28 -> 20kg left on 2025-06-28
	res1, rej1 := Dispatch(40_000, d0628, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rej1 != nil {
		t.Fatalf("order 1 unexpected rejection: %s", *rej1)
	}
	if !res1.PickupDate.Equal(d0628) {
		t.Fatalf("order 1 pickup = %s, want 2025-06-28", res1.PickupDate.Format("2006-01-02"))
	}

	// Orders 2 & 3: 30kg each on 2025-06-28 -> both spill to 2025-06-29, filling 2025-06-29 to 0kg
	res2, rej2 := Dispatch(30_000, d0628, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rej2 != nil {
		t.Fatalf("order 2 unexpected rejection: %s", *rej2)
	}
	if !res2.PickupDate.Equal(d0629) {
		t.Fatalf("order 2 pickup = %s, want 2025-06-29", res2.PickupDate.Format("2006-01-02"))
	}

	res3, rej3 := Dispatch(30_000, d0628, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rej3 != nil {
		t.Fatalf("order 3 unexpected rejection: %s", *rej3)
	}
	if !res3.PickupDate.Equal(d0629) {
		t.Fatalf("order 3 pickup = %s, want 2025-06-29", res3.PickupDate.Format("2006-01-02"))
	}

	// Order 4: 10kg on 2025-06-28 MUST land on 2025-06-28 (not 2025-06-30)
	res4, rej4 := Dispatch(10_000, d0628, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rej4 != nil {
		t.Fatalf("order 4 unexpected rejection: %s", *rej4)
	}
	if !res4.PickupDate.Equal(d0628) {
		t.Fatalf("order 4 pickup = %s, want 2025-06-28", res4.PickupDate.Format("2006-01-02"))
	}

	if rem, ok := snapshotRemaining(hs, ds, "Hồ Chí Minh", "2025-06-28"); !ok || rem != 10_000 {
		t.Errorf("2025-06-28 remaining = (%d, %v), want (10000, true)", rem, ok)
	}
	if rem, ok := snapshotRemaining(hs, ds, "Hồ Chí Minh", "2025-06-29"); !ok || rem != 0 {
		t.Errorf("2025-06-29 remaining = (%d, %v), want (0, true)", rem, ok)
	}
}

func TestDispatch_OutOfOrderDatesDoNotSkipEarlierOpenDays(t *testing.T) {
	ds := newTestDataStore("2025-07-01", []data.Board[models.HubCapacity]{
		makeCapBoard("2025-06-01", map[string]int{
			"Hồ Chí Minh": 60_000,
		}),
	}, nil)
	hs := NewHubState(ds.Capacity)
	d0708 := mustDate("2025-07-08")
	d0710 := mustDate("2025-07-10")

	// Fill 2025-07-10 completely to 0kg first
	for i := 0; i < 2; i++ {
		res, rej := Dispatch(30_000, d0710, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
		if rej != nil {
			t.Fatalf("fill 07-10 order %d rejected: %s", i, *rej)
		}
		if !res.PickupDate.Equal(d0710) {
			t.Fatalf("fill 07-10 order %d pickup = %s, want 2025-07-10", i, res.PickupDate.Format("2006-01-02"))
		}
	}

	// Dispatch an order on earlier date 2025-07-08 -> MUST pick up on 2025-07-08
	res, rej := Dispatch(20_000, d0708, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rej != nil {
		t.Fatalf("07-08 order rejected: %s", *rej)
	}
	if !res.PickupDate.Equal(d0708) {
		t.Fatalf("07-08 order pickup = %s, want 2025-07-08", res.PickupDate.Format("2006-01-02"))
	}
}

func TestDispatch_MultiBlockSaturation64PlusDays(t *testing.T) {
	ds := newTestDataStore("2025-07-01", []data.Board[models.HubCapacity]{
		makeCapBoard("2025-06-01", map[string]int{
			"Hồ Chí Minh": 60_000,
		}),
	}, nil)
	hs := NewHubState(ds.Capacity)

	day0 := mustDate("2025-08-01")
	const saturatedDays = 75

	// Fill 75 consecutive days with two 25kg orders per day, leaving 10kg partial remainder every day.
	for i := 0; i < saturatedDays; i++ {
		d := day0.AddDate(0, 0, i)
		for k := 0; k < 2; k++ {
			res, rej := Dispatch(25_000, d, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
			if rej != nil {
				t.Fatalf("day %d order %d rejected: %s", i, k, *rej)
			}
			if !res.PickupDate.Equal(d) {
				t.Fatalf("day %d order %d pickup = %s, want %s", i, k, res.PickupDate.Format("2006-01-02"), d.Format("2006-01-02"))
			}
		}
	}

	// A 25kg order dated day0 must roll past all 75 days and land on day 75.
	res25kg, rej25kg := Dispatch(25_000, day0, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rej25kg != nil {
		t.Fatalf("25kg order on day0 rejected: %s", *rej25kg)
	}
	wantDay75 := day0.AddDate(0, 0, saturatedDays)
	if !res25kg.PickupDate.Equal(wantDay75) {
		t.Fatalf("25kg order pickup = %s, want %s (day 75)", res25kg.PickupDate.Format("2006-01-02"), wantDay75.Format("2006-01-02"))
	}

	// A 5kg order dated day0 MUST still find day 0 (the 10kg partial remainder was not skipped).
	res5kg, rej5kg := Dispatch(5_000, day0, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rej5kg != nil {
		t.Fatalf("5kg order on day0 rejected: %s", *rej5kg)
	}
	if !res5kg.PickupDate.Equal(day0) {
		t.Fatalf("5kg order pickup = %s, want %s (day 0)", res5kg.PickupDate.Format("2006-01-02"), day0.Format("2006-01-02"))
	}
}

func TestDispatch_SlipAcrossMergerDaySwitchesHub(t *testing.T) {
	ds := newTestDataStore("2025-07-01", []data.Board[models.HubCapacity]{
		makeCapBoard("2025-06-01", map[string]int{
			"Bình Dương":  20_000,
			"Hồ Chí Minh": 60_000,
		}),
		makeCapBoard("2025-07-01", map[string]int{
			"Hồ Chí Minh": 150_000,
		}),
	}, map[string]string{
		"Bình Dương": "Hồ Chí Minh",
	})
	hs := NewHubState(ds.Capacity)
	d0630 := mustDate("2025-06-30")
	d0701 := mustDate("2025-07-01")

	// Order 1: 15kg on 2025-06-30 from Bình Dương -> fits in Bình Dương (20kg cap -> 5kg left)
	res1, rej1 := Dispatch(15_000, d0630, 2, 0, models.VehicleMotorbike, "Bình Dương", "Đông Nam Bộ", "Bình Dương", ds, hs)
	if rej1 != nil {
		t.Fatalf("order 1 rejected: %s", *rej1)
	}
	if !res1.PickupDate.Equal(d0630) {
		t.Fatalf("order 1 pickup = %s, want 2025-06-30", res1.PickupDate.Format("2006-01-02"))
	}

	// Order 2: 15kg on 2025-06-30 from Bình Dương -> slips across merger to 2025-07-01 and deducts from Hồ Chí Minh (150kg cap)
	res2, rej2 := Dispatch(15_000, d0630, 2, 0, models.VehicleMotorbike, "Bình Dương", "Đông Nam Bộ", "Bình Dương", ds, hs)
	if rej2 != nil {
		t.Fatalf("order 2 rejected: %s", *rej2)
	}
	if !res2.PickupDate.Equal(d0701) {
		t.Fatalf("order 2 pickup = %s, want 2025-07-01", res2.PickupDate.Format("2006-01-02"))
	}

	if rem, ok := snapshotRemaining(hs, ds, "Bình Dương", "2025-06-30"); !ok || rem != 5_000 {
		t.Errorf("Bình Dương 2025-06-30 remaining = (%d, %v), want (5000, true)", rem, ok)
	}
	if rem, ok := snapshotRemaining(hs, ds, "Hồ Chí Minh", "2025-07-01"); !ok || rem != 135_000 {
		t.Errorf("Hồ Chí Minh 2025-07-01 remaining = (%d, %v), want (135000, true)", rem, ok)
	}

	// Verify 5kg order on 2025-06-30 still fits into Bình Dương's remaining 5kg
	res3, rej3 := Dispatch(5_000, d0630, 2, 0, models.VehicleMotorbike, "Bình Dương", "Đông Nam Bộ", "Bình Dương", ds, hs)
	if rej3 != nil {
		t.Fatalf("order 3 rejected: %s", *rej3)
	}
	if !res3.PickupDate.Equal(d0630) {
		t.Fatalf("order 3 pickup = %s, want 2025-06-30", res3.PickupDate.Format("2006-01-02"))
	}
}

func TestDispatch_ExactFillAndTooHeavy(t *testing.T) {
	ds := newTestDataStore("2025-07-01", []data.Board[models.HubCapacity]{
		makeCapBoard("2025-06-01", map[string]int{
			"Hồ Chí Minh": 50_000,
		}),
	}, nil)
	hs := NewHubState(ds.Capacity)
	dSaturday := mustDate("2025-06-28")

	// 1. chargeableG == dailyCap + 1 -> TOO_HEAVY without consuming capacity
	_, rejHeavy := Dispatch(50_001, dSaturday, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rejHeavy == nil || *rejHeavy != models.ReasonTooHeavy {
		t.Fatalf("expected TOO_HEAVY, got %v", rejHeavy)
	}

	// 2. Exact capacity fill works
	resExact, rejExact := Dispatch(50_000, dSaturday, 1, 0, models.VehicleMotorbike, "Hồ Chí Minh", "Đông Nam Bộ", "Hồ Chí Minh", ds, hs)
	if rejExact != nil {
		t.Fatalf("exact fill unexpected rejection: %s", *rejExact)
	}
	if !resExact.PickupDate.Equal(dSaturday) {
		t.Fatalf("exact fill pickup = %s, want 2025-06-28", resExact.PickupDate.Format("2006-01-02"))
	}
	if rem, ok := snapshotRemaining(hs, ds, "Hồ Chí Minh", "2025-06-28"); !ok || rem != 0 {
		t.Fatalf("after exact fill remaining = (%d, %v), want (0, true)", rem, ok)
	}
}
