package data

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"mini-delivery/internal/models"
	"mini-delivery/internal/normalize"
)

// DataStore holds all loaded reference data
type DataStore struct {
	Fees           models.FeesConfig
	Provinces      map[string]bool          // normalized province names
	Regions        map[string]string        // normalized province → region name
	FuelPrices     *BoardLookup[models.FuelPrices]
	Capacity       *BoardLookup[models.HubCapacity]
	MergerDate     time.Time
	Mapping        *MappingData
	Roads          *RoadGraph
	RoadsDate      time.Time
	DistanceConfig DistanceConfig
	CanonicalNames map[string]string        // normalized name → canonical Vietnamese display name
	RawRoads       []RawRoadEdge            // original road segments from roads.json
	MappingRows    []MappingRow             // original mapping rows for UI address lookup
}

type RawRoadEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	KM   int    `json:"km"`
}

type MappingRow struct {
	OldProvince   string `json:"old_province"`
	OldDistrict   string `json:"old_district"`
	OldWard       string `json:"old_ward"`
	NewProvince   string `json:"new_province"`
	NewWard       string `json:"new_ward"`
	EffectiveFrom string `json:"effective_from"`
}

// DisplayName returns the canonical Vietnamese display name for a normalized or raw name
func (ds *DataStore) DisplayName(name string) string {
	if ds == nil {
		return name
	}
	norm := normalize.Name(name)
	if canon, ok := ds.CanonicalNames[norm]; ok {
		return canon
	}
	return name
}

type DistanceConfig struct {
	MotorbikeMaxKM int
	ExtraDayKM     int
}

// MappingData holds address mapping lookups
type MappingData struct {
	// OldToNew: key = "normProv|normDist|normWard" → NewAddr
	OldToNew map[string]NewAddr
	// NewAddrSet: key = "normProv|normWard" → OldProvince (original name for depot)
	NewAddrSet map[string]string
	// OldProvForNewProv: maps normalized new province to set of normalized old provinces that merged into it
	OldProvForNewProv map[string]map[string]bool
	// OldToNewProv: maps normalized old province directly to normalized new province
	OldToNewProv map[string]string
}

type NewAddr struct {
	Province string // canonical new province
	Ward     string // canonical new ward
}

// RoadGraph holds the adjacency list and precomputed all-pairs shortest paths.
type RoadGraph struct {
	Adj   map[string][]Edge // normalized province → edges
	Cache map[string]int    // legacy lazy cache (used only if Precompute() was not called)

	// Precomputed Floyd-Warshall APSP matrices (read-only after Precompute)
	apspReady bool
	apspN     int
	nodeIndex map[string]int // normalized depot → [0..n-1]
	nodeNames []string       // [0..n-1] → normalized depot
	apspDist  []int          // flat n*n shortest distances (-1 = unreachable)
	apspNext  []int          // flat n*n next-hop vertex index (-1 = unreachable/self)
	apspHopKM []int          // flat n*n direct min edge distance for O(1) hop km lookup
}

type Edge struct {
	To   string
	Dist int
}

func LoadAll(dir string) (*DataStore, error) {
	ds := &DataStore{
		Provinces:      make(map[string]bool),
		Regions:        make(map[string]string),
		CanonicalNames: make(map[string]string),
	}

	// Load fees
	if err := loadFees(dir, ds); err != nil {
		return nil, fmt.Errorf("fees: %w", err)
	}
	// Load provinces
	if err := loadProvinces(dir, ds); err != nil {
		return nil, fmt.Errorf("provinces: %w", err)
	}
	// Load regions
	if err := loadRegions(dir, ds); err != nil {
		return nil, fmt.Errorf("regions: %w", err)
	}
	// Load fuel prices
	if err := loadFuelPrices(dir, ds); err != nil {
		return nil, fmt.Errorf("fuel-prices: %w", err)
	}
	// Load capacity
	if err := loadCapacity(dir, ds); err != nil {
		return nil, fmt.Errorf("capacity: %w", err)
	}
	// Load mapping
	if err := loadMapping(dir, ds); err != nil {
		return nil, fmt.Errorf("mapping: %w", err)
	}
	// Load roads
	if err := loadRoads(dir, ds); err != nil {
		return nil, fmt.Errorf("roads: %w", err)
	}

	return ds, nil
}

func loadFees(dir string, ds *DataStore) error {
	raw, err := os.ReadFile(filepath.Join(dir, "fees.json"))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &ds.Fees)
}

func loadProvinces(dir string, ds *DataStore) error {
	raw, err := os.ReadFile(filepath.Join(dir, "provinces.json"))
	if err != nil {
		return err
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return err
	}
	for _, n := range names {
		norm := normalize.Name(n)
		ds.Provinces[norm] = true
		ds.CanonicalNames[norm] = n
	}
	return nil
}

func loadRegions(dir string, ds *DataStore) error {
	raw, err := os.ReadFile(filepath.Join(dir, "regions.json"))
	if err != nil {
		return err
	}
	var regionMap map[string]string
	if err := json.Unmarshal(raw, &regionMap); err != nil {
		return err
	}
	for prov, region := range regionMap {
		normProv := normalize.Name(prov)
		normRegion := normalize.Name(region)
		ds.Regions[normProv] = normRegion
		ds.CanonicalNames[normProv] = prov
		ds.CanonicalNames[normRegion] = region
	}
	return nil
}

func loadFuelPrices(dir string, ds *DataStore) error {
	raw, err := os.ReadFile(filepath.Join(dir, "fuel-prices.json"))
	if err != nil {
		return err
	}
	var entries []struct {
		EffectiveFrom string `json:"effective_from"`
		Petrol        int    `json:"petrol"`
		Diesel        int    `json:"diesel"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	var boards []Board[models.FuelPrices]
	for _, e := range entries {
		d, err := time.Parse("2006-01-02", e.EffectiveFrom)
		if err != nil {
			return err
		}
		boards = append(boards, Board[models.FuelPrices]{
			Date: d,
			Data: models.FuelPrices{Petrol: e.Petrol, Diesel: e.Diesel},
		})
	}
	ds.FuelPrices = NewBoardLookup(boards)
	return nil
}

// ReloadFuelPrices re-reads fuel-prices.json into ds.FuelPrices.
func (ds *DataStore) ReloadFuelPrices(dir string) error {
	return loadFuelPrices(dir, ds)
}

func loadCapacity(dir string, ds *DataStore) error {
	raw, err := os.ReadFile(filepath.Join(dir, "capacity.json"))
	if err != nil {
		return err
	}
	var entries []struct {
		EffectiveFrom string         `json:"effective_from"`
		Hubs          map[string]int `json:"hubs"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	var boards []Board[models.HubCapacity]
	for _, e := range entries {
		d, err := time.Parse("2006-01-02", e.EffectiveFrom)
		if err != nil {
			return err
		}
		normalized := make(map[string]int)
		for hub, kg := range e.Hubs {
			// Convert kg to grams
			normHub := normalize.Name(hub)
			normalized[normHub] = kg * 1000
			ds.CanonicalNames[normHub] = hub
		}
		boards = append(boards, Board[models.HubCapacity]{
			Date: d,
			Data: models.HubCapacity{Hubs: normalized},
		})
	}
	ds.Capacity = NewBoardLookup(boards)
	return nil
}

func loadMapping(dir string, ds *DataStore) error {
	f, err := os.Open(filepath.Join(dir, "mapping.csv"))
	if err != nil {
		return err
	}
	defer f.Close()

	reader := csv.NewReader(f)
	records, err := reader.ReadAll()
	if err != nil {
		return err
	}

	ds.Mapping = &MappingData{
		OldToNew:          make(map[string]NewAddr),
		NewAddrSet:        make(map[string]string),
		OldProvForNewProv: make(map[string]map[string]bool),
		OldToNewProv:      make(map[string]string),
	}

	// Find column indices from header
	header := records[0]
	colIdx := make(map[string]int)
	for i, h := range header {
		colIdx[h] = i
	}

	for _, row := range records[1:] {
		oldProv := row[colIdx["old_province"]]
		oldDist := row[colIdx["old_district"]]
		oldWard := row[colIdx["old_ward"]]
		newProv := row[colIdx["new_province"]]
		newWard := row[colIdx["new_ward"]]
		effFrom := row[colIdx["effective_from"]]

		// Parse merger date from first data row
		if ds.MergerDate.IsZero() {
			d, err := time.Parse("2006-01-02", effFrom)
			if err != nil {
				return err
			}
			ds.MergerDate = d
		}

		// Build old → new lookup
		oldKey := normalize.Name(oldProv) + "|" + normalize.Name(oldDist) + "|" + normalize.Name(oldWard)
		ds.Mapping.OldToNew[oldKey] = NewAddr{Province: newProv, Ward: newWard}

		// Build new address set (province, ward) → old province
		newKey := normalize.Name(newProv) + "|" + normalize.Name(newWard)
		ds.Mapping.NewAddrSet[newKey] = oldProv

		// Track which old provinces map to which new provinces
		normNewProv := normalize.Name(newProv)
		normOldProv := normalize.Name(oldProv)
		ds.Mapping.OldToNewProv[normOldProv] = normNewProv
		if ds.Mapping.OldProvForNewProv[normNewProv] == nil {
			ds.Mapping.OldProvForNewProv[normNewProv] = make(map[string]bool)
		}
		ds.Mapping.OldProvForNewProv[normNewProv][normOldProv] = true

		ds.MappingRows = append(ds.MappingRows, MappingRow{
			OldProvince:   oldProv,
			OldDistrict:   oldDist,
			OldWard:       oldWard,
			NewProvince:   newProv,
			NewWard:       newWard,
			EffectiveFrom: effFrom,
		})
	}

	return nil
}

func loadRoads(dir string, ds *DataStore) error {
	raw, err := os.ReadFile(filepath.Join(dir, "roads.json"))
	if err != nil {
		return err
	}
	var data struct {
		EffectiveFrom  string `json:"effective_from"`
		MotorbikeMaxKM int    `json:"motorbike_max_km"`
		ExtraDayKM     int    `json:"extra_day_km"`
		Roads          []struct {
			From string `json:"from"`
			To   string `json:"to"`
			KM   int    `json:"km"`
		} `json:"roads"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}

	d, err := time.Parse("2006-01-02", data.EffectiveFrom)
	if err != nil {
		return err
	}
	ds.RoadsDate = d
	ds.DistanceConfig = DistanceConfig{
		MotorbikeMaxKM: data.MotorbikeMaxKM,
		ExtraDayKM:     data.ExtraDayKM,
	}

	ds.Roads = &RoadGraph{
		Adj:   make(map[string][]Edge),
		Cache: make(map[string]int),
	}
	for _, r := range data.Roads {
		from := normalize.Name(r.From)
		to := normalize.Name(r.To)
		ds.CanonicalNames[from] = r.From
		ds.CanonicalNames[to] = r.To
		ds.Roads.Adj[from] = append(ds.Roads.Adj[from], Edge{To: to, Dist: r.KM})
		ds.Roads.Adj[to] = append(ds.Roads.Adj[to], Edge{To: from, Dist: r.KM})
		ds.RawRoads = append(ds.RawRoads, RawRoadEdge{From: r.From, To: r.To, KM: r.KM})
	}

	ds.Roads.Precompute()
	return nil
}
