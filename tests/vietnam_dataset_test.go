package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/engine"
	"mini-delivery/internal/models"
	"mini-delivery/internal/normalize"
)

func TestVietnamDataset_UnchangedFilesVerbatim(t *testing.T) {
	for _, name := range []string{"fees.json", "fuel-prices.json"} {
		orig, err := os.ReadFile(filepath.Join("..", "data", name))
		if err != nil {
			t.Fatalf("read data/%s: %v", name, err)
		}
		vn, err := os.ReadFile(filepath.Join("..", "data-vn", name))
		if err != nil {
			t.Fatalf("read data-vn/%s: %v", name, err)
		}
		if !bytes.Equal(orig, vn) {
			t.Errorf("data-vn/%s differs from data/%s (expected verbatim unchanged copy)", name, name)
		}
	}
}

func TestVietnamDataset_CatalogMergerAndCapacityIntegrity(t *testing.T) {
	ds, err := data.LoadAll("../data-vn")
	if err != nil {
		t.Fatalf("LoadAll(../data-vn) failed: %v", err)
	}

	if len(ds.Provinces) != 63 {
		t.Fatalf("expected 63 provinces, got %d", len(ds.Provinces))
	}
	if len(ds.Regions) != 63 {
		t.Fatalf("expected 63 region entries, got %d", len(ds.Regions))
	}

	regionSet := make(map[string]bool)
	for prov := range ds.Provinces {
		reg, ok := ds.Regions[prov]
		if !ok || reg == "" {
			t.Errorf("province %q missing region mapping", prov)
		}
		regionSet[reg] = true
	}
	if len(regionSet) != 7 {
		t.Errorf("expected 7 regions, got %d", len(regionSet))
	}

	// Verify 63 -> 34 merger mapping completeness
	newProvs := make(map[string]bool)
	for prov := range ds.Provinces {
		np, ok := ds.Mapping.OldToNewProv[prov]
		if !ok || np == "" {
			t.Errorf("province %q missing from mapping.csv", prov)
			continue
		}
		newProvs[np] = true
	}
	if len(newProvs) != 34 {
		t.Errorf("expected 34 distinct post-merger provinces, got %d", len(newProvs))
	}

	// Verify capacity boards cover all pre-merger (63+7) and post-merger (34+7) hubs
	preDate, _ := time.Parse("2006-01-02", "2025-06-30")
	postDate, _ := time.Parse("2006-01-02", "2025-07-01")
	preBoard := ds.Capacity.Lookup(preDate)
	postBoard := ds.Capacity.Lookup(postDate)
	if preBoard == nil || postBoard == nil {
		t.Fatalf("missing pre or post capacity board")
	}

	for prov := range ds.Provinces {
		if preBoard.Hubs[prov] <= 0 {
			t.Errorf("pre-merger capacity missing for province %q", prov)
		}
	}
	for np := range newProvs {
		if postBoard.Hubs[np] <= 0 {
			t.Errorf("post-merger capacity missing for new province %q", np)
		}
	}
	for reg := range regionSet {
		if preBoard.Hubs[reg] <= 0 || postBoard.Hubs[reg] <= 0 {
			t.Errorf("regional hub capacity missing for region %q", reg)
		}
	}
}

func TestVietnamDataset_AllPairsConnectivityAndAPSPParity(t *testing.T) {
	ds, err := data.LoadAll("../data-vn")
	if err != nil {
		t.Fatalf("LoadAll(../data-vn) failed: %v", err)
	}

	// Independent non-precomputed RoadGraph to cross-check Floyd-Warshall against Dijkstra
	dijkstraRef := &data.RoadGraph{
		Adj:   ds.Roads.Adj,
		Cache: make(map[string]int),
	}

	provs := make([]string, 0, len(ds.Provinces))
	for p := range ds.Provinces {
		provs = append(provs, p)
	}

	for _, a := range provs {
		for _, b := range provs {
			dAB := ds.Roads.ShortestPath(a, b)
			dBA := ds.Roads.ShortestPath(b, a)
			if dAB != dBA {
				t.Fatalf("asymmetric shortest path: %q->%q=%d vs %q->%q=%d", a, b, dAB, b, a, dBA)
			}
			if a == b {
				if dAB != 0 {
					t.Fatalf("same depot %q expected 0, got %d", a, dAB)
				}
				continue
			}
			if dAB <= 0 {
				t.Fatalf("disconnected pair (%q, %q): got %d", a, b, dAB)
			}

			// Exact parity with Dijkstra
			dRef := dijkstraRef.ShortestPath(a, b)
			if dAB != dRef {
				t.Fatalf("Floyd-Warshall (%d) != Dijkstra (%d) for (%q, %q)", dAB, dRef, a, b)
			}
		}
	}

	// Verify ShortestPathWithRoute hop sums for key long-haul & regional corridors
	corridors := []struct {
		from, to   string
		minKM, maxKM int
	}{
		{"Hà Nội", "Hồ Chí Minh", 1550, 1800},
		{"Hà Nội", "Đà Nẵng", 700, 830},
		{"Đà Nẵng", "Hồ Chí Minh", 850, 1020},
		{"Lào Cai", "Cà Mau", 2000, 2500},
		{"Bình Dương", "Hồ Chí Minh", 15, 50},
		{"Đà Nẵng", "Quảng Nam", 51, 85},
		{"Hà Nội", "Hải Phòng", 90, 130},
		{"Cần Thơ", "Cà Mau", 130, 210},
	}
	for _, c := range corridors {
		a, b := normalize.Name(c.from), normalize.Name(c.to)
		dist, nodes, hops := ds.Roads.ShortestPathWithRoute(a, b)
		if dist < c.minKM || dist > c.maxKM {
			t.Errorf("corridor %s <-> %s = %d km, expected [%d, %d]", c.from, c.to, dist, c.minKM, c.maxKM)
		}
		if len(nodes) < 2 || nodes[0] != a || nodes[len(nodes)-1] != b {
			t.Errorf("corridor %s <-> %s invalid route nodes: %v", c.from, c.to, nodes)
		}
		sum := 0
		for _, h := range hops {
			sum += h.KM
		}
		if sum != dist {
			t.Errorf("corridor %s <-> %s hop sum %d != dist %d", c.from, c.to, sum, dist)
		}
	}
}

func TestVietnamDataset_EndToEndOrdersAndCLIMigration(t *testing.T) {
	ds, err := data.LoadAll("../data-vn")
	if err != nil {
		t.Fatalf("LoadAll(../data-vn) failed: %v", err)
	}
	eng := engine.New(ds)

	// 1. Pre-merger order across Northern Mountains -> Mekong Delta
	preOrder := `{"order_id":"vn-pre-1","created_at":"2025-06-30","weight_g":1500,"from":{"province":"Lào Cai","district":"Lào Cai","ward":"Cốc Lếu"},"to":{"province":"Cà Mau","district":"Cà Mau","ward":"Phường 1"}}`
	var q1 models.QuoteOutput
	if err := json.Unmarshal(eng.ProcessOrder([]byte(preOrder)), &q1); err != nil {
		t.Fatalf("unmarshal q1: %v", err)
	}
	if q1.Status != "quoted" || q1.Lane == nil || *q1.Lane != "CROSS_REGION" || q1.DistanceKM != nil {
		t.Fatalf("unexpected pre-merger quote: %+v", q1)
	}

	// 2. Post-merger 2-tier order (pre-roads): merged Lâm Đồng (Đà Lạt -> Phan Thiết, formerly Bình Thuận)
	postOrder := `{"order_id":"vn-post-1","created_at":"2025-07-07","weight_g":1000,"from":{"province":"Lâm Đồng","ward":"Đà Lạt"},"to":{"province":"Lâm Đồng","ward":"Phan Thiết"}}`
	var q2 models.QuoteOutput
	if err := json.Unmarshal(eng.ProcessOrder([]byte(postOrder)), &q2); err != nil {
		t.Fatalf("unmarshal q2: %v", err)
	}
	if q2.Status != "quoted" || q2.Lane == nil || *q2.Lane != "SAME_PROVINCE" || q2.DistanceKM != nil {
		t.Fatalf("unexpected post-merger quote: %+v", q2)
	}

	// 3. Distance-rule order via CLI ./run.sh ./data-vn (path-only migration test!)
	cliOrder := `{"order_id":"vn-cli-1","created_at":"2025-09-08","weight_g":1500,"from":{"province":"Lào Cai","ward":"Lào Cai"},"to":{"province":"Cà Mau","ward":"Cà Mau"}}` + "\n"
	cmd := exec.Command("../run.sh", "../data-vn")
	cmd.Stdin = strings.NewReader(cliOrder)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("../run.sh ../data-vn failed: %v\noutput: %s", err, string(out))
	}
	var q3 models.QuoteOutput
	if err := json.Unmarshal(bytes.TrimSpace(out), &q3); err != nil {
		t.Fatalf("unmarshal CLI output %q: %v", string(out), err)
	}
	if q3.Status != "quoted" || q3.Lane == nil || *q3.Lane != "CROSS_REGION" {
		t.Fatalf("unexpected CLI quote: %+v", q3)
	}
	if q3.DistanceKM == nil || *q3.DistanceKM < 2000 || *q3.DistanceKM > 2500 {
		t.Fatalf("unexpected Lào Cai -> Cà Mau distance_km: %v", q3.DistanceKM)
	}
	// Cross-region transit (3 days) + floor(~2305/500 = 4 extra days) = 7 days: 2025-09-08 -> 2025-09-15
	if q3.PickupDate == nil || *q3.PickupDate != "2025-09-08" || q3.PromisedDate == nil || *q3.PromisedDate != "2025-09-15" {
		t.Fatalf("unexpected dates for Lào Cai -> Cà Mau (%d km): pickup=%v promised=%v", *q3.DistanceKM, q3.PickupDate, q3.PromisedDate)
	}
}
