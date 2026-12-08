package data

import (
	"sync"
	"testing"

	"mini-delivery/internal/models"
)

func TestShortestPath(t *testing.T) {
	rg := &RoadGraph{
		Adj: map[string][]Edge{
			"a": {
				{To: "b", Dist: 10},
				{To: "c", Dist: 30},
			},
			"b": {
				{To: "a", Dist: 10},
				{To: "c", Dist: 15},
				{To: "d", Dist: 50},
			},
			"c": {
				{To: "a", Dist: 30},
				{To: "b", Dist: 15},
				{To: "d", Dist: 10},
			},
			"d": {
				{To: "b", Dist: 50},
				{To: "c", Dist: 10},
			},
			"isolated": {},
		},
		Cache: make(map[string]int),
	}

	// Same depot
	if d := rg.ShortestPath("a", "a"); d != 0 {
		t.Errorf("expected 0 for same depot, got %d", d)
	}

	// Route a -> c via b is 10 + 15 = 25 (better than direct 30)
	if d := rg.ShortestPath("a", "c"); d != 25 {
		t.Errorf("expected 25 for a -> c, got %d", d)
	}

	// Route c -> a should hit cache (symmetric key "a|c")
	if d := rg.ShortestPath("c", "a"); d != 25 {
		t.Errorf("expected 25 for c -> a, got %d", d)
	}
	if rg.Cache["a|c"] != 25 {
		t.Errorf("expected cache key 'a|c' to be 25, got %d", rg.Cache["a|c"])
	}

	// Route a -> d: a -> b (10) -> c (15) -> d (10) = 35
	if d := rg.ShortestPath("a", "d"); d != 35 {
		t.Errorf("expected 35 for a -> d, got %d", d)
	}

	// Disconnected
	if d := rg.ShortestPath("a", "isolated"); d != -1 {
		t.Errorf("expected -1 for isolated node, got %d", d)
	}

	// Unknown node
	if d := rg.ShortestPath("unknown", "a"); d != -1 {
		t.Errorf("expected -1 for unknown start node, got %d", d)
	}
	if d := rg.ShortestPath("a", "unknown"); d != -1 {
		t.Errorf("expected -1 for unknown end node, got %d", d)
	}
}

func TestDetermineVehicle(t *testing.T) {
	if v := DetermineVehicle(50, 50); v != models.VehicleMotorbike {
		t.Errorf("expected motorbike for 50km with max 50km, got %v", v)
	}
	if v := DetermineVehicle(49, 50); v != models.VehicleMotorbike {
		t.Errorf("expected motorbike for 49km with max 50km, got %v", v)
	}
	if v := DetermineVehicle(51, 50); v != models.VehicleTruck {
		t.Errorf("expected truck for 51km with max 50km, got %v", v)
	}
}

func TestExtraDays(t *testing.T) {
	if days := ExtraDays(100, 0); days != 0 {
		t.Errorf("expected 0 extra days for non-positive extraDayKM, got %d", days)
	}
	if days := ExtraDays(100, -10); days != 0 {
		t.Errorf("expected 0 extra days for negative extraDayKM, got %d", days)
	}
	if days := ExtraDays(450, 200); days != 2 {
		t.Errorf("expected 2 extra days for 450km / 200km, got %d", days)
	}
	if days := ExtraDays(150, 200); days != 0 {
		t.Errorf("expected 0 extra days for 150km / 200km, got %d", days)
	}
}

func TestFloydWarshallMatchesDijkstra(t *testing.T) {
	rg := &RoadGraph{
		Adj: map[string][]Edge{
			"a": {
				{To: "b", Dist: 10},
				{To: "c", Dist: 35}, // parallel edge (worse)
				{To: "c", Dist: 30}, // parallel edge (better, still beaten by a->b->c = 25)
			},
			"b": {
				{To: "a", Dist: 10},
				{To: "c", Dist: 15},
				{To: "d", Dist: 50},
			},
			"c": {
				{To: "a", Dist: 35},
				{To: "a", Dist: 30},
				{To: "b", Dist: 15},
				{To: "d", Dist: 10},
			},
			"d": {
				{To: "b", Dist: 50},
				{To: "c", Dist: 10},
			},
			"isolated": {},
		},
	}
	rg.Precompute()

	nodes := []string{"a", "b", "c", "d", "isolated", "unlisted"}
	for _, u := range nodes {
		for _, v := range nodes {
			got := rg.ShortestPath(u, v)
			var want int
			if u == v {
				want = 0
			} else {
				want = rg.dijkstra(u, v)
			}
			if got != want {
				t.Fatalf("ShortestPath(%q, %q) = %d, dijkstra = %d", u, v, got, want)
			}

			rDist, rNodes, rHops := rg.ShortestPathWithRoute(u, v)
			if rDist != want {
				t.Fatalf("ShortestPathWithRoute(%q, %q) dist = %d, want %d", u, v, rDist, want)
			}
			if want == -1 {
				if len(rNodes) != 0 || len(rHops) != 0 {
					t.Fatalf("unreachable pair (%q, %q) returned non-empty route: %v %v", u, v, rNodes, rHops)
				}
				continue
			}
			if len(rNodes) == 0 || rNodes[0] != u || rNodes[len(rNodes)-1] != v {
				t.Fatalf("invalid route endpoints for (%q, %q): %v", u, v, rNodes)
			}
			sum := 0
			for i, h := range rHops {
				if h.From != rNodes[i] || h.To != rNodes[i+1] {
					t.Fatalf("hop %d mismatch: %+v vs nodes %v", i, h, rNodes)
				}
				sum += h.KM
			}
			if sum != rDist {
				t.Fatalf("hop sum %d != dist %d for (%q, %q)", sum, rDist, u, v)
			}
		}
	}

	// Verify concurrent lock-free reads under -race
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				if d := rg.ShortestPath("a", "d"); d != 35 {
					t.Errorf("concurrent ShortestPath(a,d) = %d, want 35", d)
				}
				if d, _, _ := rg.ShortestPathWithRoute("d", "a"); d != 35 {
					t.Errorf("concurrent ShortestPathWithRoute(d,a) = %d, want 35", d)
				}
			}
		}()
	}
	wg.Wait()
}
