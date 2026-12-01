package engine_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"mini-delivery/internal/data"
	"mini-delivery/internal/engine"
	"mini-delivery/internal/models"
)

func TestProcessOrderWithTraceMatchesWorkedExamples(t *testing.T) {
	ds, err := data.LoadAll("../../data")
	if err != nil {
		t.Fatalf("LoadAll failed: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "worked-examples.json"))
	if err != nil {
		t.Fatalf("read worked-examples.json failed: %v", err)
	}

	var blocks []struct {
		Name     string               `json:"name"`
		Orders   []models.RawOrder    `json:"orders"`
		Expected []models.QuoteOutput `json:"expected"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	for _, block := range blocks {
		t.Run(block.Name, func(t *testing.T) {
			eng := engine.New(ds)
			for i, ord := range block.Orders {
				got, trace := eng.ProcessOrderWithTrace(&ord, nil)
				exp := block.Expected[i]
				if !reflect.DeepEqual(got, exp) {
					gJSON, _ := json.Marshal(got)
					eJSON, _ := json.Marshal(exp)
					t.Errorf("order %s mismatch:\ngot:  %s\nwant: %s", ord.OrderID, gJSON, eJSON)
				}
				if got.Status == "quoted" && trace.FailedStage != 0 {
					t.Errorf("quoted order %s had FailedStage=%d", ord.OrderID, trace.FailedStage)
				}
				if got.Status == "rejected" && trace.FailedStage == 0 {
					t.Errorf("rejected order %s had FailedStage=0", ord.OrderID)
				}
			}
		})
	}
}

func TestProcessOrderWithTraceIndirectRouteAndOverrides(t *testing.T) {
	ds, err := data.LoadAll("../../data")
	if err != nil {
		t.Fatalf("LoadAll failed: %v", err)
	}
	eng := engine.New(ds)

	// order-0020: Bình Phước -> Đồng Nai (direct 120km, indirect via Bình Dương 85+25=110km)
	ord := models.RawOrder{
		OrderID:   "order-0020",
		CreatedAt: "2025-09-08",
		WeightG:   float64(1000),
		From:      models.RawAddress{Province: "Đồng Nai", Ward: "Bình Phước"},
		To:        models.RawAddress{Province: "Đồng Nai", Ward: "Trấn Biên"},
	}
	q, tr := eng.ProcessOrderWithTrace(&ord, nil)
	if q.Status != "quoted" || q.DistanceKM == nil || *q.DistanceKM != 110 {
		t.Fatalf("expected 110km quote, got %+v", q)
	}
	if !tr.Stage4.IndirectBeat || len(tr.Stage4.PathHops) != 2 {
		t.Fatalf("expected IndirectBeat with 2 hops, got %+v", tr.Stage4)
	}

	// Test What-If override: raise MotorbikeMaxKM to 120 -> vehicle switches from truck to motorbike
	maxKM := 120
	qOv, trOv := eng.ProcessOrderWithTrace(&ord, &engine.RuleOverrides{
		MotorbikeMaxKM: &maxKM,
		DryRun:         true,
	})
	if trOv.Stage4.Vehicle != "motorbike" {
		t.Fatalf("expected motorbike with MotorbikeMaxKM=120, got %s", trOv.Stage4.Vehicle)
	}
	if qOv.Duplicate {
		t.Fatalf("expected dry-run override not to short-circuit as duplicate")
	}

	// Test duplicate detection in non-dry-run mode
	qDup, trDup := eng.ProcessOrderWithTrace(&ord, nil)
	if !qDup.Duplicate || !trDup.Stage1.CacheHit {
		t.Fatalf("expected duplicate cache hit, got quote=%+v stage1=%+v", qDup, trDup.Stage1)
	}
}
