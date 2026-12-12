package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/dispatch"
	"mini-delivery/internal/engine"
	"mini-delivery/internal/fuelsync"
	"mini-delivery/internal/models"
)

//go:embed static/*
var staticFiles embed.FS

type DatasetOption struct {
	ID            string          `json:"id"`
	Label         string          `json:"label"`
	ProvinceCount int             `json:"province_count"`
	RoadCount     int             `json:"road_count"`
	dir           string
	ds            *data.DataStore
}

type Server struct {
	mu              sync.Mutex
	eng             *engine.Engine
	ds              *data.DataStore
	addrParser      *AddressParser
	dataDir         string
	activeDatasetID string
	datasets        []*DatasetOption
	examplesPath    string
	presets         []PresetScenario
}

type PresetScenario struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Title       string               `json:"title"`
	Category    string               `json:"category"`
	Description string               `json:"description"`
	Highlight   bool                 `json:"highlight"`
	FocusStage  int                  `json:"focus_stage"`
	Orders      []models.RawOrder    `json:"orders"`
	Expected    []models.QuoteOutput `json:"expected,omitempty"`
}

type StatePayload struct {
	CacheSize    int                       `json:"cache_size"`
	HubSnapshots []dispatch.HubDaySnapshot `json:"hub_snapshots"`
}

type QuoteRequest struct {
	Order       *models.RawOrder      `json:"order"`
	Overrides   *engine.RuleOverrides `json:"overrides,omitempty"`
	ResetBefore bool                  `json:"reset_before,omitempty"`
}

type QuoteResponse struct {
	Order         models.RawOrder      `json:"order"`
	Quote         models.QuoteOutput   `json:"quote"`
	Trace         engine.PipelineTrace `json:"trace"`
	BaselineQuote *models.QuoteOutput  `json:"baseline_quote,omitempty"`
	State         StatePayload         `json:"state"`
}

type BatchQuoteRequest struct {
	Orders      []models.RawOrder     `json:"orders"`
	Overrides   *engine.RuleOverrides `json:"overrides,omitempty"`
	ResetBefore bool                  `json:"reset_before,omitempty"`
}

type BatchOrderResult struct {
	Order         models.RawOrder      `json:"order"`
	Quote         models.QuoteOutput   `json:"quote"`
	Trace         engine.PipelineTrace `json:"trace"`
	BaselineQuote *models.QuoteOutput  `json:"baseline_quote,omitempty"`
}

type BatchQuoteResponse struct {
	Results []BatchOrderResult `json:"results"`
	State   StatePayload       `json:"state"`
}

type GraphNode struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Region       string  `json:"region"`
	RegionZone   string  `json:"region_zone"` // "north" | "central" | "south"
	Lat          float64 `json:"lat"`
	Lon          float64 `json:"lon"`
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	Connected    bool    `json:"connected"`
	PreMergerKG  int     `json:"pre_merger_kg"`
	PostMergerKG int     `json:"post_merger_kg"`
	MergedInto   string  `json:"merged_into,omitempty"`
	IsIslandNote string  `json:"island_note,omitempty"`
}

type GraphResponse struct {
	EffectiveFrom  string             `json:"effective_from"`
	MotorbikeMaxKM int                `json:"motorbike_max_km"`
	ExtraDayKM     int                `json:"extra_day_km"`
	Nodes          []GraphNode        `json:"nodes"`
	Edges          []data.RawRoadEdge `json:"edges"`
}

func NewServer(dataDir, examplesPath string) (*Server, error) {
	ds, err := data.LoadAll(dataDir)
	if err != nil {
		return nil, fmt.Errorf("load data: %w", err)
	}

	cleanDir := filepath.Clean(dataDir)
	baseName := filepath.Base(cleanDir)
	parentDir := filepath.Dir(cleanDir)

	var datasets []*DatasetOption
	addOption := func(id, label, dir string, preloaded *data.DataStore) {
		loaded := preloaded
		if loaded == nil {
			var loadErr error
			loaded, loadErr = data.LoadAll(dir)
			if loadErr != nil {
				return
			}
		}
		datasets = append(datasets, &DatasetOption{
			ID:            id,
			Label:         label,
			ProvinceCount: len(loaded.Provinces),
			RoadCount:     len(loaded.RawRoads),
			dir:           dir,
			ds:            loaded,
		})
	}

	activeID := "demo"
	switch baseName {
	case "data":
		activeID = "demo"
		addOption("demo", "10-Prov Demo", cleanDir, ds)
		addOption("vn", "63-Prov VN", filepath.Join(parentDir, "data-vn"), nil)
	case "data-vn":
		activeID = "vn"
		addOption("demo", "10-Prov Demo", filepath.Join(parentDir, "data"), nil)
		addOption("vn", "63-Prov VN", cleanDir, ds)
	default:
		activeID = "custom"
		addOption("custom", baseName, cleanDir, ds)
		addOption("demo", "10-Prov Demo", filepath.Join(parentDir, "data"), nil)
		addOption("vn", "63-Prov VN", filepath.Join(parentDir, "data-vn"), nil)
	}

	s := &Server{
		eng:             engine.New(ds),
		ds:              ds,
		addrParser:      NewAddressParserFromEnv(ds),
		dataDir:         cleanDir,
		activeDatasetID: activeID,
		datasets:        datasets,
		examplesPath:    examplesPath,
	}
	if err := s.loadPresets(); err != nil {
		return nil, fmt.Errorf("load presets: %w", err)
	}
	return s, nil
}

func (s *Server) loadPresets() error {
	raw, err := os.ReadFile(s.examplesPath)
	if err != nil {
		return err
	}
	var blocks []struct {
		Name     string               `json:"name"`
		Orders   []models.RawOrder    `json:"orders"`
		Expected []models.QuoteOutput `json:"expected"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return err
	}

	metaMap := map[string]struct {
		title      string
		category   string
		desc       string
		highlight  bool
		focusStage int
	}{
		"order-0001": {
			title:      "Pre-Merger Same Region",
			category:   "Pre-Merger",
			desc:       "Bình Dương → Hồ Chí Minh on 2025-06-30. Pre-merger 63-province model classifies as SAME_REGION (Truck, Diesel surcharge).",
			highlight:  true,
			focusStage: 3,
		},
		"order-0002": {
			title:      "Prefix Normalization (Q.1 / TP HCM)",
			category:   "Normalization",
			desc:       "Normalizes 'TP Hồ Chí Minh' & 'Q.1' via NFC + prefix stripper to match 'Quận 1' → LOCAL lane, total rounds 15,450 → 15,000 VND.",
			highlight:  true,
			focusStage: 2,
		},
		"order-0003": {
			title:      "Pre-Merger Same Province",
			category:   "Pre-Merger",
			desc:       "Q.1 → Q.7 within Hồ Chí Minh (2.2 kg → 3 extra 500g blocks), SAME_PROVINCE via Motorbike.",
			highlight:  false,
			focusStage: 5,
		},
		"order-0004": {
			title:      "Reject: NO_PRICE_BOARD",
			category:   "Rejection",
			desc:       "Order dated 2025-06-20 precedes earliest fuel price board (2025-06-28). Rejected at Stage 1 Validation.",
			highlight:  true,
			focusStage: 1,
		},
		"order-0005": {
			title:      "Cross-Region (Hà Nội → HCM)",
			category:   "Pre-Merger",
			desc:       "Red River Delta → Southeast region (CROSS_REGION), 3 transit days via Truck.",
			highlight:  false,
			focusStage: 3,
		},
		"order-0006": {
			title:      "Volumetric Weight Override",
			category:   "Pricing",
			desc:       "Actual 800g vs Volumetric ceil(30×20×20/5) = 2,400g. Chargeable weight jumps 3×, driving base fee from 15k → 24k VND.",
			highlight:  true,
			focusStage: 5,
		},
		"order-0011 to 0013": {
			title:      "Capacity Saturation Rollover (×3)",
			category:   "Dispatch",
			desc:       "Three 25kg motorbike orders at HCM hub (60kg/day cap). Orders 11 & 12 fit on 06-28 (10kg left); Order 13 rolls over to 06-29.",
			highlight:  true,
			focusStage: 6,
		},
		"order-0015": {
			title:      "Reject: TOO_HEAVY (25kg > 20kg Hub)",
			category:   "Rejection",
			desc:       "25kg motorbike order at pre-merger Bình Dương hub (20kg daily cap). Rejected immediately as TOO_HEAVY.",
			highlight:  true,
			focusStage: 6,
		},
		"order-0016 and 0017": {
			title:      "Cross-Merger Rollover Hub Shift (×2)",
			category:   "Merger Day",
			desc:       "Two 15kg orders on 2025-06-30 at Bình Dương (20kg cap). Order 16 takes 15kg; Order 17 rolls to 2025-07-01 and shifts to merged HCM hub (150kg cap)!",
			highlight:  true,
			focusStage: 6,
		},
		"order-0007": {
			title:      "Post-Merger Shift (Old Format)",
			category:   "Merger Day",
			desc:       "Same old-format address as order-0001 on 2025-07-07. Bình Dương merges into HCM → lane drops from SAME_REGION to SAME_PROVINCE (36k → 26k VND!).",
			highlight:  true,
			focusStage: 2,
		},
		"order-0008": {
			title:      "Post-Merger New 2-Tier Address",
			category:   "Merger Day",
			desc:       "District-less new format (Thủ Dầu Một → Sài Gòn, Hồ Chí Minh) produces identical 26,000 VND quote as legacy order-0007.",
			highlight:  false,
			focusStage: 2,
		},
		"order-0009": {
			title:      "Post-Merger Ward Split",
			category:   "Merger Day",
			desc:       "Bến Nghé → Bến Thành (both old Q.1) become distinct post-merger wards (Sài Gòn ≠ Bến Thành) → shifts from LOCAL to SAME_PROVINCE.",
			highlight:  true,
			focusStage: 3,
		},
		"order-0010": {
			title:      "Post-Merger Ward Merge",
			category:   "Merger Day",
			desc:       "Tân Phong & Tân Quy (Q.7) both map to new ward Tân Phong → remains LOCAL lane (15,000 VND, 0% petrol surcharge on 07-07).",
			highlight:  false,
			focusStage: 2,
		},
		"order-0014": {
			title:      "Merger Day Capacity Unlock (25kg)",
			category:   "Merger Day",
			desc:       "25kg order from Bình Dương on 2025-07-01 succeeds (unlike pre-merger order-0015!) because merged HCM hub has 150kg daily cap.",
			highlight:  false,
			focusStage: 6,
		},
		"order-0018": {
			title:      "Distance Rule: 35km Motorbike",
			category:   "Dijkstra",
			desc:       "Post-Sept (2025-09-08): Đồng Nai → HCM is SAME_REGION, but 35km <= 50km overrides vehicle to Motorbike (petrol)!",
			highlight:  true,
			focusStage: 4,
		},
		"order-0019": {
			title:      "Distance Rule: 70km Truck",
			category:   "Dijkstra",
			desc:       "Hội An → Hải Châu (both new Đà Nẵng, SAME_PROVINCE), but old depots Quảng Nam → Đà Nẵng are 70km > 50km → Truck (diesel)!",
			highlight:  true,
			focusStage: 4,
		},
		"order-0020": {
			title:      "Dijkstra Indirect Beat (110 < 120km)",
			category:   "Dijkstra",
			desc:       "Bình Phước → Đồng Nai has a 120km direct road, but Dijkstra discovers 2-hop path via Bình Dương (85 + 25 = 110km)!",
			highlight:  true,
			focusStage: 4,
		},
		"order-0021": {
			title:      "Long Haul 1,630km (+3 Extra Days)",
			category:   "Dijkstra",
			desc:       "Hà Nội → Hồ Chí Minh on 2025-09-08: 1,630km adds floor(1630/500) = +3 extra transit days (total 6 days: 09-08 → 09-14).",
			highlight:  true,
			focusStage: 4,
		},
		"order-0022": {
			title:      "Reject: NO_ROUTE (Phú Quốc Island)",
			category:   "Rejection",
			desc:       "Phú Quốc (An Giang) → Sài Gòn on 2025-09-08: An Giang has no edges in road network → rejected at Stage 4 with NO_ROUTE.",
			highlight:  true,
			focusStage: 4,
		},
	}

	presets := make([]PresetScenario, 0, len(blocks)+1)
	for _, b := range blocks {
		m, ok := metaMap[b.Name]
		title := b.Name
		cat := "Scenario"
		desc := "Official worked example scenario."
		highlight := false
		focus := 1
		if ok {
			title = m.title
			cat = m.category
			desc = m.desc
			highlight = m.highlight
			focus = m.focusStage
		}
		presets = append(presets, PresetScenario{
			ID:          b.Name,
			Name:        b.Name,
			Title:       title,
			Category:    cat,
			Description: desc,
			Highlight:   highlight,
			FocusStage:  focus,
			Orders:      b.Orders,
			Expected:    b.Expected,
		})
	}

	// Add an idempotency / duplicate order demo preset (replays order-0001 twice)
	if len(blocks) > 0 && len(blocks[0].Orders) > 0 && len(blocks[0].Expected) > 0 {
		dupExp := blocks[0].Expected[0]
		dupExp.Duplicate = true
		presets = append(presets, PresetScenario{
			ID:          "duplicate-demo",
			Name:        "duplicate-demo",
			Title:       "Duplicate Order Cache Hit (×2)",
			Category:    "Idempotency",
			Description: "Submits order-0001 twice. First call computes & caches quote; second call hits Stage 1 dedupe cache (duplicate=true) without double-deducting hub capacity.",
			Highlight:   true,
			FocusStage:  1,
			Orders:      []models.RawOrder{blocks[0].Orders[0], blocks[0].Orders[0]},
			Expected:    []models.QuoteOutput{blocks[0].Expected[0], dupExp},
		})
	}

	s.presets = presets
	return nil
}

func (s *Server) currentStateLocked() StatePayload {
	return StatePayload{
		CacheSize:    s.eng.CacheSize(),
		HubSnapshots: s.eng.HubSnapshots(),
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// API routes
	mux.HandleFunc("/api/presets", s.handlePresets)
	mux.HandleFunc("/api/quote", s.handleQuote)
	mux.HandleFunc("/api/quote-batch", s.handleQuoteBatch)
	mux.HandleFunc("/api/graph", s.handleGraph)
	mux.HandleFunc("/api/metadata", s.handleMetadata)
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/reset", s.handleReset)
	mux.HandleFunc("/api/benchmark", s.handleBenchmark)
	mux.HandleFunc("/api/benchmark-stream", s.handleBenchmarkStream)
	mux.HandleFunc("/api/fuel-sync", s.handleFuelSync)
	mux.HandleFunc("/api/parse-address", s.handleParseAddress)
	mux.HandleFunc("/api/dataset", s.handleDataset)

	// Static SPA assets embedded in binary
	subFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(subFS))
	mux.Handle("/", fileServer)

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (s *Server) handlePresets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.presets)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	state := s.currentStateLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	s.eng.Reset()
	state := s.currentStateLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":    true,
		"state": state,
	})
}

func (s *Server) handleQuote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var rawBody json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}

	// Support both wrapped {order, overrides} and plain RawOrder payloads
	var req QuoteRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request: " + err.Error()})
		return
	}
	if req.Order == nil {
		var plain models.RawOrder
		if err := json.Unmarshal(rawBody, &plain); err != nil || plain.OrderID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing order payload"})
			return
		}
		req.Order = &plain
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if req.ResetBefore {
		s.eng.Reset()
	}

	var baseline *models.QuoteOutput
	if req.Overrides != nil && req.Overrides.HasRuleChanges() {
		baseQ, _ := s.eng.ProcessOrderWithTrace(req.Order, &engine.RuleOverrides{DryRun: true})
		baseline = &baseQ
	}

	quote, trace := s.eng.ProcessOrderWithTrace(req.Order, req.Overrides)
	state := s.currentStateLocked()

	writeJSON(w, http.StatusOK, QuoteResponse{
		Order:         *req.Order,
		Quote:         quote,
		Trace:         trace,
		BaselineQuote: baseline,
		State:         state,
	})
}

func (s *Server) handleQuoteBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req BatchQuoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	if len(req.Orders) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "orders list is empty"})
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if req.ResetBefore {
		s.eng.Reset()
	}

	results := make([]BatchOrderResult, 0, len(req.Orders))
	for _, ord := range req.Orders {
		ordCopy := ord
		var baseline *models.QuoteOutput
		if req.Overrides != nil && req.Overrides.HasRuleChanges() {
			baseQ, _ := s.eng.ProcessOrderWithTrace(&ordCopy, &engine.RuleOverrides{DryRun: true})
			baseline = &baseQ
		}
		q, tr := s.eng.ProcessOrderWithTrace(&ordCopy, req.Overrides)
		results = append(results, BatchOrderResult{
			Order:         ordCopy,
			Quote:         q,
			Trace:         tr,
			BaselineQuote: baseline,
		})
	}

	writeJSON(w, http.StatusOK, BatchQuoteResponse{
		Results: results,
		State:   s.currentStateLocked(),
	})
}

func (s *Server) handleDataset(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.mu.Lock()
		activeID := s.activeDatasetID
		opts := s.datasets
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"active_dataset": activeID,
			"datasets":       opts,
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Dataset string `json:"dataset"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}

	s.mu.Lock()
	var target *DatasetOption
	for _, opt := range s.datasets {
		if opt.ID == req.Dataset {
			target = opt
			break
		}
	}
	if target == nil {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("unknown dataset %q", req.Dataset)})
		return
	}

	s.activeDatasetID = target.ID
	s.dataDir = target.dir
	s.ds = target.ds
	s.eng = engine.New(target.ds)
	s.addrParser = s.addrParser.WithDataStore(target.ds)
	state := s.currentStateLocked()
	opts := s.datasets
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":             true,
		"active_dataset": target.ID,
		"datasets":       opts,
		"state":          state,
	})
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.mu.Lock()
	ds := s.ds
	s.mu.Unlock()

	// Real-world geographic coordinates (lat, lon) projected onto a 520x680 Vietnam SVG canvas.
	// Projection matches frontend projectVN(lon, lat): x = 115 + (lon-102.0)*39.5, y = 24 + (23.6-lat)*41.0
	projectVN := func(lon, lat float64) (float64, float64) {
		return 115.0 + (lon-102.0)*39.5, 24.0 + (23.6-lat)*41.0
	}

	preCapBoard := ds.Capacity.Lookup(ds.MergerDate.AddDate(0, 0, -1))
	postCapBoard := ds.Capacity.Lookup(ds.MergerDate)

	nodes := make([]GraphNode, 0, len(ds.Provinces))
	for normProv := range ds.Provinces {
		display := ds.DisplayName(normProv)
		_, connected := ds.Roads.Adj[normProv]
		c := vietnamProvinceCoords[normProv]
		if normProv == "an giang" && !connected {
			c = provinceCoord{
				lat:        10.22,
				lon:        103.98,
				zone:       "south",
				islandNote: "Phú Quốc Island (An Giang) — No road connection",
			}
		}
		if c.lat == 0 && c.lon == 0 {
			c.lat, c.lon, c.zone = 16.0, 107.0, "central"
		}
		px, py := projectVN(c.lon, c.lat)
		preKG := 0
		if preCapBoard != nil {
			preKG = preCapBoard.Hubs[normProv] / 1000
		}
		postKG := 0
		if postCapBoard != nil {
			postKG = postCapBoard.Hubs[normProv] / 1000
		}
		mergedInto := ""
		if newNorm, ok := ds.Mapping.OldToNewProv[normProv]; ok && newNorm != normProv {
			mergedInto = ds.DisplayName(newNorm)
		}
		nodes = append(nodes, GraphNode{
			ID:           normProv,
			Name:         display,
			Region:       ds.DisplayName(ds.Regions[normProv]),
			RegionZone:   c.zone,
			Lat:          c.lat,
			Lon:          c.lon,
			X:            px,
			Y:            py,
			Connected:    connected,
			PreMergerKG:  preKG,
			PostMergerKG: postKG,
			MergedInto:   mergedInto,
			IsIslandNote: c.islandNote,
		})
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Y < nodes[j].Y
	})

	writeJSON(w, http.StatusOK, GraphResponse{
		EffectiveFrom:  ds.RoadsDate.Format("2006-01-02"),
		MotorbikeMaxKM: ds.DistanceConfig.MotorbikeMaxKM,
		ExtraDayKM:     ds.DistanceConfig.ExtraDayKM,
		Nodes:          nodes,
		Edges:          ds.RawRoads,
	})
}

func (s *Server) handleMetadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.mu.Lock()
	ds := s.ds
	parser := s.addrParser
	activeDataset := s.activeDatasetID
	datasets := s.datasets
	s.mu.Unlock()

	type FuelBoardItem struct {
		EffectiveFrom string `json:"effective_from"`
		Petrol        int    `json:"petrol"`
		Diesel        int    `json:"diesel"`
	}
	fuelBoards := make([]FuelBoardItem, 0)
	for _, b := range ds.FuelPrices.Boards() {
		fuelBoards = append(fuelBoards, FuelBoardItem{
			EffectiveFrom: b.Date.Format("2006-01-02"),
			Petrol:        b.Data.Petrol,
			Diesel:        b.Data.Diesel,
		})
	}

	type CapBoardItem struct {
		EffectiveFrom string         `json:"effective_from"`
		HubsKG        map[string]int `json:"hubs_kg"`
	}
	hubSet := make(map[string]bool)
	capBoards := make([]CapBoardItem, 0)
	for _, b := range ds.Capacity.Boards() {
		m := make(map[string]int, len(b.Data.Hubs))
		for nh, g := range b.Data.Hubs {
			name := ds.DisplayName(nh)
			m[name] = g / 1000
			hubSet[name] = true
		}
		capBoards = append(capBoards, CapBoardItem{
			EffectiveFrom: b.Date.Format("2006-01-02"),
			HubsKG:        m,
		})
	}
	allHubs := make([]string, 0, len(hubSet))
	for h := range hubSet {
		allHubs = append(allHubs, h)
	}
	sort.Strings(allHubs)

	type ProvItem struct {
		Name   string `json:"name"`
		Region string `json:"region"`
	}
	provinces := make([]ProvItem, 0, len(ds.Provinces))
	for np := range ds.Provinces {
		provinces = append(provinces, ProvItem{
			Name:   ds.DisplayName(np),
			Region: ds.DisplayName(ds.Regions[np]),
		})
	}
	sort.Slice(provinces, func(i, j int) bool { return provinces[i].Name < provinces[j].Name })

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"active_dataset":  activeDataset,
		"datasets":        datasets,
		"merger_date":     ds.MergerDate.Format("2006-01-02"),
		"roads_date":      ds.RoadsDate.Format("2006-01-02"),
		"distance_config": ds.DistanceConfig,
		"fees":            ds.Fees,
		"fuel_boards":     fuelBoards,
		"capacity_boards": capBoards,
		"all_hubs":        allHubs,
		"provinces":       provinces,
		"mapping_rows":    ds.MappingRows,
		"llm":             parser.Status(),
	})
}

func (s *Server) handleParseAddress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	parser := s.addrParser
	s.mu.Unlock()

	if parser == nil || !parser.Status().Configured {
		writeJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
			"error":      ErrLLMNotConfigured.Error(),
			"configured": false,
		})
		return
	}
	var req ParseAddressRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	res, err := parser.Parse(r.Context(), req)
	if err != nil {
		status := http.StatusBadGateway
		if err == ErrLLMNotConfigured {
			status = http.StatusServiceUnavailable
		} else if req.FromText == "" || req.ToText == "" {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type BenchmarkRequest struct {
	Count int `json:"count"`
}

type BenchmarkResponse struct {
	Count        int     `json:"count"`
	ElapsedMS    float64 `json:"elapsed_ms"`
	GenMS        float64 `json:"gen_ms"`
	OrdersPerSec float64 `json:"orders_per_sec"`
	USPerOrder   float64 `json:"us_per_order"`
	Quoted       int     `json:"quoted"`
	Rejected     int     `json:"rejected"`
	Duplicates   int     `json:"duplicates"`
}

// handleBenchmark executes N synthetic orders through a fresh, isolated engine.ProcessOrder hot path
// so evaluators can verify live throughput right in the browser without mutating session state.
func (s *Server) handleBenchmark(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req BenchmarkRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	count := req.Count
	if count <= 0 {
		count = 50000
	}
	if count < 1000 {
		count = 1000
	}
	if count > 1000000 {
		count = 1000000
	}

	s.mu.Lock()
	ds := s.ds
	s.mu.Unlock()

	rows := ds.MappingRows
	if len(rows) == 0 {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "no mapping rows loaded"})
		return
	}

	// Pre-generate authentic JSONL order lines (mirrors cmd/loadgen/main.go)
	genStart := time.Now()
	rng := rand.New(rand.NewSource(42))
	dates := []string{"2025-06-28", "2025-06-30", "2025-07-01", "2025-07-07", "2025-09-08", "2025-11-11"}
	weights := []int{500, 800, 1200, 1500, 2200, 3500, 5000}

	lines := make([][]byte, count)
	for i := 0; i < count; i++ {
		orderID := fmt.Sprintf("bench-%07d", i+1)
		// Inject ~2% duplicate order IDs
		if i > 20 && rng.Intn(50) == 0 {
			orderID = fmt.Sprintf("bench-%07d", rng.Intn(i)+1)
		}
		d := dates[rng.Intn(len(dates))]
		wG := weights[rng.Intn(len(weights))]
		fromRow := rows[rng.Intn(len(rows))]
		toRow := rows[rng.Intn(len(rows))]

		var line string
		if d >= "2025-07-01" && rng.Intn(2) == 0 {
			// Post-merger 2-tier format
			line = fmt.Sprintf(
				`{"order_id":"%s","created_at":"%s","weight_g":%d,"from":{"province":"%s","ward":"%s"},"to":{"province":"%s","ward":"%s"}}`,
				orderID, d, wG, fromRow.NewProvince, fromRow.NewWard, toRow.NewProvince, toRow.NewWard,
			)
		} else {
			// Legacy 3-tier format
			line = fmt.Sprintf(
				`{"order_id":"%s","created_at":"%s","weight_g":%d,"from":{"province":"%s","district":"%s","ward":"%s"},"to":{"province":"%s","district":"%s","ward":"%s"}}`,
				orderID, d, wG, fromRow.OldProvince, fromRow.OldDistrict, fromRow.OldWard, toRow.OldProvince, toRow.OldDistrict, toRow.OldWard,
			)
		}
		lines[i] = []byte(line)
	}
	genElapsed := time.Since(genStart)

	// Run through a fresh isolated engine using the exact untouched CLI hot path
	benchEng := engine.New(ds)
	quotedTok := []byte(`"status":"quoted"`)
	dupTok := []byte(`"duplicate":true`)

	var quoted, rejected, duplicates int
	execStart := time.Now()
	for _, line := range lines {
		out := benchEng.ProcessOrder(line)
		if bytes.Contains(out, dupTok) {
			duplicates++
		}
		if bytes.Contains(out, quotedTok) {
			quoted++
		} else {
			rejected++
		}
	}
	execElapsed := time.Since(execStart)

	secs := execElapsed.Seconds()
	if secs <= 0 {
		secs = 1e-6
	}
	writeJSON(w, http.StatusOK, BenchmarkResponse{
		Count:        count,
		ElapsedMS:    float64(execElapsed.Microseconds()) / 1000.0,
		GenMS:        float64(genElapsed.Microseconds()) / 1000.0,
		OrdersPerSec: float64(count) / secs,
		USPerOrder:   float64(execElapsed.Nanoseconds()) / float64(count) / 1000.0,
		Quoted:       quoted,
		Rejected:     rejected,
		Duplicates:   duplicates,
	})
}

type BenchmarkProgressEvent struct {
	Phase        string  `json:"phase"` // "generating" | "running" | "done" | "error"
	Processed    int     `json:"processed"`
	Count        int     `json:"count"`
	Pct          float64 `json:"pct"`
	ElapsedMS    float64 `json:"elapsed_ms"`
	GenMS        float64 `json:"gen_ms"`
	OrdersPerSec float64 `json:"orders_per_sec"`
	USPerOrder   float64 `json:"us_per_order"`
	Quoted       int     `json:"quoted"`
	Rejected     int     `json:"rejected"`
	Duplicates   int     `json:"duplicates"`
	Message      string  `json:"message,omitempty"`
}

// handleBenchmarkStream runs up to 1,000,000 synthetic orders through a fresh isolated
// engine.ProcessOrder hot path while emitting ~40 smooth SSE progress frames for the UI.
func (s *Server) handleBenchmarkStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	count := 1000000
	if rawCount := r.URL.Query().Get("count"); rawCount != "" {
		if n, err := strconv.Atoi(rawCount); err == nil && n > 0 {
			count = n
		}
	}
	if count < 1000 {
		count = 1000
	}
	if count > 1000000 {
		count = 1000000
	}

	s.mu.Lock()
	ds := s.ds
	s.mu.Unlock()

	rows := ds.MappingRows
	if len(rows) == 0 {
		http.Error(w, "no mapping rows loaded", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sendEvent := func(ev BenchmarkProgressEvent) {
		b, _ := json.Marshal(ev)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}

	ctx := r.Context()

	// Phase 1: Pre-generate authentic synthetic JSONL order payloads in memory
	sendEvent(BenchmarkProgressEvent{
		Phase:   "generating",
		Count:   count,
		Pct:     0,
		Message: "Generating synthetic JSONL orders…",
	})

	genStart := time.Now()
	rng := rand.New(rand.NewSource(42))
	dates := []string{"2025-06-28", "2025-06-30", "2025-07-01", "2025-07-07", "2025-09-08", "2025-11-11"}
	weights := []int{500, 800, 1200, 1500, 2200, 3500, 5000}

	genTick := count / 5
	if genTick < 50000 {
		genTick = 50000
	}

	lines := make([][]byte, count)
	for i := 0; i < count; i++ {
		if i > 0 && i%genTick == 0 {
			if ctx.Err() != nil {
				return
			}
			sendEvent(BenchmarkProgressEvent{
				Phase:     "generating",
				Processed: i,
				Count:     count,
				GenMS:     float64(time.Since(genStart).Microseconds()) / 1000.0,
				Message:   fmt.Sprintf("Generated %d / %d JSONL payloads…", i, count),
			})
		}
		orderID := fmt.Sprintf("bench-%07d", i+1)
		if i > 20 && rng.Intn(50) == 0 {
			orderID = fmt.Sprintf("bench-%07d", rng.Intn(i)+1)
		}
		d := dates[rng.Intn(len(dates))]
		wG := weights[rng.Intn(len(weights))]
		fromRow := rows[rng.Intn(len(rows))]
		toRow := rows[rng.Intn(len(rows))]

		var line string
		if d >= "2025-07-01" && rng.Intn(2) == 0 {
			line = fmt.Sprintf(
				`{"order_id":"%s","created_at":"%s","weight_g":%d,"from":{"province":"%s","ward":"%s"},"to":{"province":"%s","ward":"%s"}}`,
				orderID, d, wG, fromRow.NewProvince, fromRow.NewWard, toRow.NewProvince, toRow.NewWard,
			)
		} else {
			line = fmt.Sprintf(
				`{"order_id":"%s","created_at":"%s","weight_g":%d,"from":{"province":"%s","district":"%s","ward":"%s"},"to":{"province":"%s","district":"%s","ward":"%s"}}`,
				orderID, d, wG, fromRow.OldProvince, fromRow.OldDistrict, fromRow.OldWard, toRow.OldProvince, toRow.OldDistrict, toRow.OldWard,
			)
		}
		lines[i] = []byte(line)
	}
	genMS := float64(time.Since(genStart).Microseconds()) / 1000.0

	if ctx.Err() != nil {
		return
	}

	// Phase 2: Stream through fresh isolated CLI hot path, emitting ~40 SSE progress ticks
	benchEng := engine.New(ds)
	quotedTok := []byte(`"status":"quoted"`)
	dupTok := []byte(`"duplicate":true`)

	step := count / 40
	if step < 2000 {
		step = 2000
	}

	var quoted, rejected, duplicates int
	execStart := time.Now()
	sendEvent(BenchmarkProgressEvent{
		Phase: "running",
		Count: count,
		GenMS: genMS,
	})

	for i, line := range lines {
		out := benchEng.ProcessOrder(line)
		if bytes.Contains(out, dupTok) {
			duplicates++
		}
		if bytes.Contains(out, quotedTok) {
			quoted++
		} else {
			rejected++
		}

		doneCount := i + 1
		if doneCount%step == 0 && doneCount < count {
			if ctx.Err() != nil {
				return
			}
			elapsed := time.Since(execStart)
			secs := elapsed.Seconds()
			if secs <= 0 {
				secs = 1e-6
			}
			sendEvent(BenchmarkProgressEvent{
				Phase:        "running",
				Processed:    doneCount,
				Count:        count,
				Pct:          float64(doneCount) * 100.0 / float64(count),
				ElapsedMS:    float64(elapsed.Microseconds()) / 1000.0,
				GenMS:        genMS,
				OrdersPerSec: float64(doneCount) / secs,
				USPerOrder:   float64(elapsed.Nanoseconds()) / float64(doneCount) / 1000.0,
				Quoted:       quoted,
				Rejected:     rejected,
				Duplicates:   duplicates,
			})
		}
	}

	execElapsed := time.Since(execStart)
	secs := execElapsed.Seconds()
	if secs <= 0 {
		secs = 1e-6
	}
	sendEvent(BenchmarkProgressEvent{
		Phase:        "done",
		Processed:    count,
		Count:        count,
		Pct:          100.0,
		ElapsedMS:    float64(execElapsed.Microseconds()) / 1000.0,
		GenMS:        genMS,
		OrdersPerSec: float64(count) / secs,
		USPerOrder:   float64(execElapsed.Nanoseconds()) / float64(count) / 1000.0,
		Quoted:       quoted,
		Rejected:     rejected,
		Duplicates:   duplicates,
	})
}

func (s *Server) handleFuelSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.mu.Lock()
	dataDir := s.dataDir
	s.mu.Unlock()

	res, err := fuelsync.SyncIfStale(dataDir)
	s.mu.Lock()
	if err == nil && res.Updated {
		_ = s.ds.ReloadFuelPrices(dataDir)
	}
	boards := s.ds.FuelPrices.Boards()
	s.mu.Unlock()

	type FuelBoardItem struct {
		EffectiveFrom string `json:"effective_from"`
		Petrol        int    `json:"petrol"`
		Diesel        int    `json:"diesel"`
	}
	items := make([]FuelBoardItem, 0, len(boards))
	for _, b := range boards {
		items = append(items, FuelBoardItem{
			EffectiveFrom: b.Date.Format("2006-01-02"),
			Petrol:        b.Data.Petrol,
			Diesel:        b.Data.Diesel,
		})
	}

	payload := map[string]interface{}{
		"ok":          err == nil,
		"updated":     res.Updated,
		"entry":       res.Entry,
		"message":     res.Message,
		"fuel_boards": items,
	}
	if err != nil {
		payload["fallback"] = true
		payload["error"] = err.Error()
		payload["message"] = "Fallback to existing fuel-prices.json"
	}
	writeJSON(w, http.StatusOK, payload)
}

func main() {
	defaultPort := os.Getenv("PORT")
	if defaultPort == "" {
		defaultPort = "8080"
	}

	port := flag.String("port", defaultPort, "HTTP port to listen on")
	dataDir := flag.String("data", "./data", "Path to reference data directory")
	examplesPath := flag.String("examples", "./examples/worked-examples.json", "Path to worked examples JSON")
	flag.Parse()

	// Sync today's live fuel prices into fuel-prices.json if latest date != today.
	// Any failure falls back cleanly to the existing JSON file.
	if res, err := fuelsync.SyncIfStale(*dataDir); err != nil {
		fmt.Fprintf(os.Stderr, "[FuelSync] Fallback to existing fuel-prices.json: %v\n", err)
	} else if res.Updated {
		fmt.Fprintf(os.Stderr, "[FuelSync] Updated fuel-prices.json for %s (petrol=%d, diesel=%d)\n",
			res.Entry.EffectiveFrom, res.Entry.Petrol, res.Entry.Diesel)
	}

	srv, err := NewServer(*dataDir, *examplesPath)
	if err != nil {
		log.Fatalf("Failed to initialize server: %v", err)
	}

	addr := ":" + *port
	fmt.Printf("\n  Mini Delivery/works — Interactive Architecture & Live Walkthrough UI\n")
	fmt.Printf("  Listening on:  http://localhost:%s\n", *port)
	fmt.Printf("  Data dir:      %s\n", *dataDir)
	fmt.Printf("  Presets file:  %s (%d scenarios loaded)\n", *examplesPath, len(srv.presets))
	fmt.Printf("  LLM parser:    %s\n\n", srv.addrParser.Status().Label)

	if err := http.ListenAndServe(addr, srv.routes()); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
