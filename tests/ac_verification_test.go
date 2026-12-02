package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"mini-delivery/internal/data"
	"mini-delivery/internal/engine"
)

func loadCustomEngine(t *testing.T, dir string) *engine.Engine {
	t.Helper()
	ds, err := data.LoadAll(dir)
	if err != nil {
		t.Fatalf("LoadAll(%q) failed: %v", dir, err)
	}
	return engine.New(ds)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) failed: %v", path, err)
	}
}

func assertRejected(t *testing.T, result map[string]interface{}, wantReason string) {
	t.Helper()
	assertEqual(t, result, "status", "rejected")
	assertEqual(t, result, "reason", wantReason)
	for _, k := range []string{"lane", "chargeable_g", "base", "surcharge", "total", "distance_km", "pickup_date", "promised_date"} {
		assertNull(t, result, k)
	}
}

// --- AC-01: Lane Determination & Vietnamese Name Normalization ---

func TestAC01_LaneAndNormalization(t *testing.T) {
	t.Run("NFD_vs_NFC_And_PrefixVariants", func(t *testing.T) {
		eng := loadEngine(t)

		// Pre-merger: NFD vs NFC and prefix variants ("TP. Hồ Chí Minh", "TP.Hồ Chí Minh",
		// "Thành phố Hồ Chí Minh", "Q. 1", "Q.1", "q 1", "Quận 1", extra spaces)
		cases := []struct {
			name string
			from string
			to   string
		}{
			{
				name: "TP_dot_space_and_Q_dot",
				from: fmt.Sprintf(`{"ward":%q,"district":%q,"province":%q}`,
					norm.NFD.String("Bến Nghé"), "Q.1", norm.NFD.String("TP. Hồ Chí Minh")),
				to: `{"ward":"P. Bến Thành","district":"Quận 1","province":"TP.Hồ Chí Minh"}`,
			},
			{
				name: "ThanhPho_and_q_space_extraSpaces",
				from: `{"ward":"  Phường   Bến   Nghé ","district":"  q   1 ","province":"  Thành   phố   Hồ   Chí   Minh  "}`,
				to:   `{"ward":"Bến Thành","district":"Q. 1","province":"Hồ Chí Minh"}`,
			},
		}

		for i, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				in := fmt.Sprintf(`{"order_id":"ac01-pre-%d","created_at":"2025-06-30","weight_g":1000,"from":%s,"to":%s}`, i, tc.from, tc.to)
				res := parseOutput(t, eng.ProcessOrder([]byte(in)))
				assertEqual(t, res, "status", "quoted")
				assertEqual(t, res, "lane", "LOCAL")
				assertEqualNum(t, res, "base", 15000)
			})
		}

		// Post-merger: NFD + prefixes on province & ward
		postOrder := fmt.Sprintf(
			`{"order_id":"ac01-post-nfd","created_at":"2025-07-07","weight_g":1000,"from":{"ward":%q,"province":%q},"to":{"ward":"  P.  Sài   Gòn ","province":"TP.Hồ Chí Minh"}}`,
			norm.NFD.String("Phường Sài Gòn"),
			norm.NFD.String("Thành phố Hồ Chí Minh"),
		)
		resPost := parseOutput(t, eng.ProcessOrder([]byte(postOrder)))
		assertEqual(t, resPost, "status", "quoted")
		assertEqual(t, resPost, "lane", "LOCAL")
		assertEqualNum(t, resPost, "base", 15000)
	})

	t.Run("Abbreviation_HCM_Rejected_As_UNKNOWN_PROVINCE", func(t *testing.T) {
		eng := loadEngine(t)
		in := []byte(`{"order_id":"ac01-hcm","created_at":"2025-07-07","weight_g":1000,"from":{"ward":"Sài Gòn","province":"HCM"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		res := parseOutput(t, eng.ProcessOrder(in))
		assertRejected(t, res, "UNKNOWN_PROVINCE")
	})

	t.Run("All_4_Lanes_PreMerger", func(t *testing.T) {
		eng := loadEngine(t)
		tests := []struct {
			id       string
			from     string
			to       string
			wantLane string
			wantBase int
			promised string
		}{
			{
				id:       "pre-local",
				from:     `{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}`,
				to:       `{"ward":"Bến Thành","district":"Q.1","province":"Hồ Chí Minh"}`,
				wantLane: "LOCAL",
				wantBase: 15000,
				promised: "2025-06-30",
			},
			{
				id:       "pre-same-prov",
				from:     `{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}`,
				to:       `{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}`,
				wantLane: "SAME_PROVINCE",
				wantBase: 22000,
				promised: "2025-07-01",
			},
			{
				id:       "pre-same-region",
				from:     `{"ward":"Phú Cường","district":"Thủ Dầu Một","province":"Bình Dương"}`,
				to:       `{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}`,
				wantLane: "SAME_REGION",
				wantBase: 30000,
				promised: "2025-07-02",
			},
			{
				id:       "pre-cross-region",
				from:     `{"ward":"Hàng Bạc","district":"Hoàn Kiếm","province":"Hà Nội"}`,
				to:       `{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}`,
				wantLane: "CROSS_REGION",
				wantBase: 38000,
				promised: "2025-07-03",
			},
		}

		for _, tc := range tests {
			in := fmt.Sprintf(`{"order_id":%q,"created_at":"2025-06-30","weight_g":1000,"from":%s,"to":%s}`, tc.id, tc.from, tc.to)
			res := parseOutput(t, eng.ProcessOrder([]byte(in)))
			assertEqual(t, res, "status", "quoted")
			assertEqual(t, res, "lane", tc.wantLane)
			assertEqualNum(t, res, "base", tc.wantBase)
			assertEqual(t, res, "promised_date", tc.promised)
		}
	})

	t.Run("All_4_Lanes_PostMerger", func(t *testing.T) {
		eng := loadEngine(t)
		tests := []struct {
			id       string
			from     string
			to       string
			wantLane string
			wantBase int
			promised string
		}{
			{
				id:       "post-local",
				from:     `{"ward":"Phú Cường","district":"Thủ Dầu Một","province":"Bình Dương"}`,
				to:       `{"ward":"Thủ Dầu Một","province":"Hồ Chí Minh"}`,
				wantLane: "LOCAL",
				wantBase: 15000,
				promised: "2025-07-07",
			},
			{
				id:       "post-same-prov",
				from:     `{"ward":"Phú Cường","district":"Thủ Dầu Một","province":"Bình Dương"}`,
				to:       `{"ward":"Sài Gòn","province":"Hồ Chí Minh"}`,
				wantLane: "SAME_PROVINCE",
				wantBase: 22000,
				promised: "2025-07-08",
			},
			{
				id:       "post-same-region",
				from:     `{"ward":"Trấn Biên","province":"Đồng Nai"}`,
				to:       `{"ward":"Sài Gòn","province":"Hồ Chí Minh"}`,
				wantLane: "SAME_REGION",
				wantBase: 30000,
				promised: "2025-07-09",
			},
			{
				id:       "post-cross-region",
				from:     `{"ward":"Vũ Ninh","district":"Bắc Ninh","province":"Bắc Ninh"}`,
				to:       `{"ward":"Sài Gòn","province":"Hồ Chí Minh"}`,
				wantLane: "CROSS_REGION",
				wantBase: 38000,
				promised: "2025-07-10",
			},
		}

		for _, tc := range tests {
			in := fmt.Sprintf(`{"order_id":%q,"created_at":"2025-07-07","weight_g":1000,"from":%s,"to":%s}`, tc.id, tc.from, tc.to)
			res := parseOutput(t, eng.ProcessOrder([]byte(in)))
			assertEqual(t, res, "status", "quoted")
			assertEqual(t, res, "lane", tc.wantLane)
			assertEqualNum(t, res, "base", tc.wantBase)
			assertEqual(t, res, "promised_date", tc.promised)
		}
	})
}

// --- AC-02: Chargeable Weight & Base Fee ---

func TestAC02_ChargeableWeightAndBaseFee(t *testing.T) {
	eng := loadEngine(t)

	// Volume weight rounding up: 7*7*7 / 5 = 68.6 -> 69g
	volOrder := []byte(`{"order_id":"ac02-vol","created_at":"2025-07-07","weight_g":50,"length_cm":7,"width_cm":7,"height_cm":7,"from":{"ward":"Sài Gòn","province":"Hồ Chí Minh"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
	resVol := parseOutput(t, eng.ProcessOrder(volOrder))
	assertEqual(t, resVol, "status", "quoted")
	assertEqualNum(t, resVol, "chargeable_g", 69)

	// max(actual, volume) when actual > volume
	actualWins := []byte(`{"order_id":"ac02-actual","created_at":"2025-07-07","weight_g":500,"length_cm":7,"width_cm":7,"height_cm":7,"from":{"ward":"Sài Gòn","province":"Hồ Chí Minh"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
	resActual := parseOutput(t, eng.ProcessOrder(actualWins))
	assertEqualNum(t, resActual, "chargeable_g", 500)

	// null dimensions ignored
	nullDims := []byte(`{"order_id":"ac02-nulldims","created_at":"2025-07-07","weight_g":800,"length_cm":null,"width_cm":null,"height_cm":null,"from":{"ward":"Sài Gòn","province":"Hồ Chí Minh"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
	resNullDims := parseOutput(t, eng.ProcessOrder(nullDims))
	assertEqualNum(t, resNullDims, "chargeable_g", 800)

	// Exact first_block_g (1000g) vs +1g (1001g) and extra block boundary (1500g vs 1501g) on LOCAL
	boundaries := []struct {
		id       string
		weightG  int
		wantBase int
	}{
		{"ac02-b1000", 1000, 15000},
		{"ac02-b1001", 1001, 18000},
		{"ac02-b1500", 1500, 18000},
		{"ac02-b1501", 1501, 21000},
	}
	for _, tc := range boundaries {
		in := fmt.Sprintf(`{"order_id":%q,"created_at":"2025-07-07","weight_g":%d,"from":{"ward":"Sài Gòn","province":"Hồ Chí Minh"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`, tc.id, tc.weightG)
		res := parseOutput(t, eng.ProcessOrder([]byte(in)))
		assertEqual(t, res, "status", "quoted")
		assertEqualNum(t, res, "base", tc.wantBase)
	}
}

// --- AC-03: Integer Surcharge & Three Roundings ---

func TestAC03_IntegerSurchargeAndThreeRoundings(t *testing.T) {
	dir := t.TempDir()

	// Craft a minimal custom dataset to hit exact integer floor and 499/500/501 total rounding boundaries.
	// With 1 step above ref (3% surcharge):
	// - LOCAL first_block=10033 -> 10033*3/100 = 300 (floor of 300.99), cap 15% -> 10033*15/100 = 1504
	// - SAME_PROVINCE first_block=15048 -> +3% (451) = 15499 -> rounds down to 15000
	// - SAME_REGION first_block=15049 -> +3% (451) = 15500 -> rounds half-up to 16000
	// - CROSS_REGION first_block=15050 -> +3% (451) = 15501 -> rounds up to 16000
	writeFile(t, filepath.Join(dir, "fees.json"), `{
  "lanes": {
    "LOCAL":         {"first_block": 10033, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 0},
    "SAME_PROVINCE": {"first_block": 15048, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 1},
    "SAME_REGION":   {"first_block": 15049, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 2},
    "CROSS_REGION":  {"first_block": 15050, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 3}
  },
  "fuel_surcharge": {
    "petrol_reference": 20000,
    "diesel_reference": 18000,
    "surcharge_percent_per_step": 3,
    "cap_percent": 15,
    "step_size": 1000
  }
}`)
	writeFile(t, filepath.Join(dir, "provinces.json"), `["ProvA", "ProvB", "ProvC"]`)
	writeFile(t, filepath.Join(dir, "regions.json"), `{"ProvA": "Reg1", "ProvB": "Reg1", "ProvC": "Reg2"}`)
	writeFile(t, filepath.Join(dir, "fuel-prices.json"), `[
  {"effective_from": "2025-06-01", "petrol": 19500, "diesel": 17500},
  {"effective_from": "2025-06-02", "petrol": 20000, "diesel": 18000},
  {"effective_from": "2025-06-03", "petrol": 20999, "diesel": 18999},
  {"effective_from": "2025-06-04", "petrol": 21000, "diesel": 19000},
  {"effective_from": "2025-06-05", "petrol": 30000, "diesel": 28000}
]`)
	writeFile(t, filepath.Join(dir, "capacity.json"), `[
  {"effective_from": "2025-06-01", "hubs": {"ProvA": 100, "Reg1": 100, "Reg2": 100}}
]`)
	writeFile(t, filepath.Join(dir, "mapping.csv"), `old_province,old_district,old_ward,new_province,new_ward,effective_from
ProvA,D1,W1,ProvA,NW1,2025-07-01
ProvA,D2,W2,ProvA,NW2,2025-07-01
ProvB,D3,W3,ProvB,NW3,2025-07-01
ProvC,D4,W4,ProvC,NW4,2025-07-01
`)
	writeFile(t, filepath.Join(dir, "roads.json"), `{
  "effective_from": "2025-09-01",
  "motorbike_max_km": 50,
  "extra_day_km": 500,
  "roads": []
}`)

	eng := loadCustomEngine(t, dir)

	// 1. Below reference, equal to reference, and partial step all yield 0 surcharge
	for _, tc := range []struct {
		id   string
		date string
	}{
		{"below-ref", "2025-06-01"},
		{"equal-ref", "2025-06-02"},
		{"partial-step", "2025-06-03"},
	} {
		in := fmt.Sprintf(`{"order_id":%q,"created_at":%q,"weight_g":500,"from":{"ward":"W1","district":"D1","province":"ProvA"},"to":{"ward":"W1","district":"D1","province":"ProvA"}}`, tc.id, tc.date)
		res := parseOutput(t, eng.ProcessOrder([]byte(in)))
		assertEqualNum(t, res, "base", 10033)
		assertEqualNum(t, res, "surcharge", 0)
		assertEqualNum(t, res, "total", 10000)
	}

	// 2. Integer floor rounding: 10033 * 3 / 100 = 300 (not 301)
	floorOrder := []byte(`{"order_id":"floor-300","created_at":"2025-06-04","weight_g":500,"from":{"ward":"W1","district":"D1","province":"ProvA"},"to":{"ward":"W1","district":"D1","province":"ProvA"}}`)
	resFloor := parseOutput(t, eng.ProcessOrder(floorOrder))
	assertEqualNum(t, resFloor, "base", 10033)
	assertEqualNum(t, resFloor, "surcharge", 300)
	assertEqualNum(t, resFloor, "total", 10000)

	// 3. Cap enforcement: 10 steps (30%) capped at 15% -> 10033 * 15 / 100 = 1504
	capOrder := []byte(`{"order_id":"cap-15","created_at":"2025-06-05","weight_g":500,"from":{"ward":"W1","district":"D1","province":"ProvA"},"to":{"ward":"W1","district":"D1","province":"ProvA"}}`)
	resCap := parseOutput(t, eng.ProcessOrder(capOrder))
	assertEqualNum(t, resCap, "base", 10033)
	assertEqualNum(t, resCap, "surcharge", 1504)
	assertEqualNum(t, resCap, "total", 12000) // 10033 + 1504 = 11537 -> 12000

	// 4. Half-up rounding to nearest 1,000 VND at remainder 499, 500, 501
	roundCases := []struct {
		id        string
		to        string
		wantBase  int
		wantSur   int
		wantTotal int
	}{
		// 15048 + 451 = 15499 -> 15000
		{"rem-499", `{"ward":"W2","district":"D2","province":"ProvA"}`, 15048, 451, 15000},
		// 15049 + 451 = 15500 -> 16000
		{"rem-500", `{"ward":"W3","district":"D3","province":"ProvB"}`, 15049, 451, 16000},
		// 15050 + 451 = 15501 -> 16000
		{"rem-501", `{"ward":"W4","district":"D4","province":"ProvC"}`, 15050, 451, 16000},
	}
	for _, tc := range roundCases {
		in := fmt.Sprintf(`{"order_id":%q,"created_at":"2025-06-04","weight_g":500,"from":{"ward":"W1","district":"D1","province":"ProvA"},"to":%s}`, tc.id, tc.to)
		res := parseOutput(t, eng.ProcessOrder([]byte(in)))
		assertEqualNum(t, res, "base", tc.wantBase)
		assertEqualNum(t, res, "surcharge", tc.wantSur)
		assertEqualNum(t, res, "total", tc.wantTotal)
	}
}

// --- AC-04: Validation Priority & Input Types ---

func TestAC04_ValidationPriorityAndInputTypes(t *testing.T) {
	t.Run("StrictPriorityOrder_And_BothEndpointsChecked", func(t *testing.T) {
		eng := loadEngine(t)

		cases := []struct {
			name   string
			json   string
			reason string
		}{
			{
				name:   "NO_PRICE_BOARD_beats_everything",
				json:   `{"order_id":"p1","created_at":"2025-06-01","weight_g":0,"length_cm":1,"from":{"province":"Nowhere"},"to":{"province":"Nowhere"}}`,
				reason: "NO_PRICE_BOARD",
			},
			{
				name:   "UNKNOWN_PROVINCE_from_beats_missing_district",
				json:   `{"order_id":"p2","created_at":"2025-06-30","weight_g":0,"length_cm":1,"from":{"province":"Atlantis"},"to":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}}`,
				reason: "UNKNOWN_PROVINCE",
			},
			{
				name:   "from_missing_district_plus_to_unknown_province_returns_UNKNOWN_PROVINCE",
				json:   `{"order_id":"p3","created_at":"2025-06-30","weight_g":0,"length_cm":1,"from":{"ward":"Bến Nghé","province":"Hồ Chí Minh"},"to":{"ward":"X","province":"Unknown"}}`,
				reason: "UNKNOWN_PROVINCE",
			},
			{
				name:   "from_valid_to_missing_district_plus_bad_weight_returns_MISSING_DISTRICT",
				json:   `{"order_id":"p4","created_at":"2025-06-30","weight_g":-5,"length_cm":1,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","province":"Hồ Chí Minh"}}`,
				reason: "MISSING_DISTRICT",
			},
			{
				name:   "from_blank_district_premerger_returns_MISSING_DISTRICT",
				json:   `{"order_id":"p5","created_at":"2025-06-30","weight_g":1000,"from":{"ward":"Bến Nghé","district":"   ","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`,
				reason: "MISSING_DISTRICT",
			},
			{
				name:   "BAD_WEIGHT_beats_BAD_DIMENSIONS",
				json:   `{"order_id":"p6","created_at":"2025-06-30","weight_g":0,"length_cm":10,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`,
				reason: "BAD_WEIGHT",
			},
			{
				name:   "BAD_DIMENSIONS_when_all_prior_valid",
				json:   `{"order_id":"p7","created_at":"2025-06-30","weight_g":1000,"length_cm":10,"width_cm":10,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`,
				reason: "BAD_DIMENSIONS",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res := parseOutput(t, eng.ProcessOrder([]byte(tc.json)))
				assertRejected(t, res, tc.reason)
			})
		}
	})

	t.Run("WeightAndDimensionJSONTypes", func(t *testing.T) {
		eng := loadEngine(t)
		baseAddr := `"from":{"ward":"Sài Gòn","province":"Hồ Chí Minh"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}`

		// Valid integer-valued float weight 1500.0
		okWeight := fmt.Sprintf(`{"order_id":"wt-float-int","created_at":"2025-07-07","weight_g":1500.0,%s}`, baseAddr)
		resOk := parseOutput(t, eng.ProcessOrder([]byte(okWeight)))
		assertEqual(t, resOk, "status", "quoted")
		assertEqualNum(t, resOk, "chargeable_g", 1500)

		// Invalid weights -> BAD_WEIGHT
		badWeights := []struct {
			name  string
			field string
		}{
			{"zero", `"weight_g":0`},
			{"negative", `"weight_g":-10`},
			{"fractional", `"weight_g":1.5`},
			{"string", `"weight_g":"1500"`},
			{"bool", `"weight_g":true`},
			{"null", `"weight_g":null`},
			{"missing", ``},
		}
		for _, tc := range badWeights {
			t.Run("bad_weight_"+tc.name, func(t *testing.T) {
				extra := ""
				if tc.field != "" {
					extra = tc.field + ","
				}
				in := fmt.Sprintf(`{"order_id":"bw-%s","created_at":"2025-07-07",%s%s}`, tc.name, extra, baseAddr)
				res := parseOutput(t, eng.ProcessOrder([]byte(in)))
				assertRejected(t, res, "BAD_WEIGHT")
			})
		}

		// Invalid dimensions -> BAD_DIMENSIONS
		badDims := []struct {
			name string
			dims string
		}{
			{"1_dim", `"length_cm":10`},
			{"2_dims", `"length_cm":10,"width_cm":10`},
			{"1_null_with_2_valid", `"length_cm":10,"width_cm":10,"height_cm":null`},
			{"fractional_dim", `"length_cm":10,"width_cm":10,"height_cm":10.5`},
			{"zero_dim", `"length_cm":0,"width_cm":10,"height_cm":10`},
			{"negative_dim", `"length_cm":-1,"width_cm":10,"height_cm":10`},
			{"string_dim", `"length_cm":"10","width_cm":10,"height_cm":10`},
			{"bool_dim", `"length_cm":true,"width_cm":10,"height_cm":10`},
		}
		for _, tc := range badDims {
			t.Run("bad_dims_"+tc.name, func(t *testing.T) {
				in := fmt.Sprintf(`{"order_id":"bd-%s","created_at":"2025-07-07","weight_g":1000,%s,%s}`, tc.name, tc.dims, baseAddr)
				res := parseOutput(t, eng.ProcessOrder([]byte(in)))
				assertRejected(t, res, "BAD_DIMENSIONS")
			})
		}

		// All 3 dims null -> valid
		allNull := fmt.Sprintf(`{"order_id":"dims-all-null","created_at":"2025-07-07","weight_g":1000,"length_cm":null,"width_cm":null,"height_cm":null,%s}`, baseAddr)
		resAllNull := parseOutput(t, eng.ProcessOrder([]byte(allNull)))
		assertEqual(t, resAllNull, "status", "quoted")
		assertEqualNum(t, resAllNull, "chargeable_g", 1000)
	})
}

// --- AC-06 & AC-07: Custom Dataset (Zero Hardcoding) & Mapping ---

func TestAC06_AC07_CustomDatasetZeroHardcodingAndMapping(t *testing.T) {
	dir := t.TempDir()

	// Completely custom dates (merger: 2026-03-15, roads: 2026-05-01), fees, capacities,
	// and irregular spacing/casing in regions.json.
	writeFile(t, filepath.Join(dir, "fees.json"), `{
  "lanes": {
    "LOCAL":         {"first_block": 11000, "first_block_g": 1000, "per_extra_block": 2000, "extra_block_g": 500, "transit_days": 0},
    "SAME_PROVINCE": {"first_block": 23000, "first_block_g": 1000, "per_extra_block": 3000, "extra_block_g": 500, "transit_days": 1},
    "SAME_REGION":   {"first_block": 31000, "first_block_g": 1000, "per_extra_block": 4000, "extra_block_g": 500, "transit_days": 2},
    "CROSS_REGION":  {"first_block": 41000, "first_block_g": 1000, "per_extra_block": 5000, "extra_block_g": 500, "transit_days": 3}
  },
  "fuel_surcharge": {
    "petrol_reference": 15000,
    "diesel_reference": 14000,
    "surcharge_percent_per_step": 7,
    "cap_percent": 21,
    "step_size": 500
  }
}`)
	writeFile(t, filepath.Join(dir, "provinces.json"), `["Alpha", "Beta", "Gamma"]`)
	// Irregular spacing and casing in regions.json
	writeFile(t, filepath.Join(dir, "regions.json"), `{
  "  tỉnh   ALPHA  ": "  MIỀN   TÂY  ",
  "TP.  beta": "miền tây",
  "  Gamma  ": "Miền Đông"
}`)
	writeFile(t, filepath.Join(dir, "fuel-prices.json"), `[
  {"effective_from": "2025-01-01", "petrol": 16000, "diesel": 15000}
]`)
	writeFile(t, filepath.Join(dir, "capacity.json"), `[
  {"effective_from": "2025-01-01", "hubs": {"Alpha": 30, "Beta": 50, "Gamma": 40, "Miền Tây": 100, "Miền Đông": 100}},
  {"effective_from": "2026-03-15", "hubs": {"Beta": 80, "Gamma": 40, "Miền Tây": 100, "Miền Đông": 100}}
]`)
	writeFile(t, filepath.Join(dir, "mapping.csv"), `old_province,old_district,old_ward,new_province,new_ward,effective_from
Alpha,Dist A1,Ward A1,Beta,NewWard A1,2026-03-15
Beta,Dist B1,Ward B1,Beta,NewWard B1,2026-03-15
Gamma,Dist G1,Ward G1,Gamma,NewWard G1,2026-03-15
`)
	writeFile(t, filepath.Join(dir, "roads.json"), `{
  "effective_from": "2026-05-01",
  "motorbike_max_km": 40,
  "extra_day_km": 200,
  "roads": [
    {"from": "Alpha", "to": "Beta", "km": 30},
    {"from": "Beta", "to": "Gamma", "km": 100}
  ]
}`)

	eng := loadCustomEngine(t, dir)

	// 1. Default 2025-07-01 is still PRE-merger in this dataset -> missing district must reject
	resDefaultMergerDate := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-not-merged-yet","created_at":"2025-07-01","weight_g":1000,"from":{"ward":"NewWard A1","province":"Beta"},"to":{"ward":"NewWard B1","province":"Beta"}}`,
	)))
	assertRejected(t, resDefaultMergerDate, "MISSING_DISTRICT")

	// 2. Default 2025-09-01 is still PRE-roads in this dataset -> distance_km must be null
	resDefaultRoadsDate := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-no-roads-yet","created_at":"2025-09-01","weight_g":1000,"from":{"ward":"Ward A1","district":"Dist A1","province":"Alpha"},"to":{"ward":"Ward B1","district":"Dist B1","province":"Beta"}}`,
	)))
	assertEqual(t, resDefaultRoadsDate, "status", "quoted")
	assertNull(t, resDefaultRoadsDate, "distance_km")

	// 3. AC-07 Rule 1 on custom dataset: day before custom merger (2026-03-14) keeps SAME_REGION & custom fees
	// base = 31000, diesel steps = (15000-14000)/500 = 2 -> 14% -> surcharge = 4340 -> raw = 35340 -> total = 35000
	resRule1 := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-rule1","created_at":"2026-03-14","weight_g":1000,"from":{"ward":"Ward A1","district":"Dist A1","province":"Alpha"},"to":{"ward":"Ward B1","district":"Dist B1","province":"Beta"}}`,
	)))
	assertEqual(t, resRule1, "status", "quoted")
	assertEqual(t, resRule1, "lane", "SAME_REGION")
	assertEqualNum(t, resRule1, "base", 31000)
	assertEqualNum(t, resRule1, "surcharge", 4340)
	assertEqualNum(t, resRule1, "total", 35000)
	assertNull(t, resRule1, "distance_km")

	// 4. Custom merger date (2026-03-15): mixed old + new format order
	// Alpha/Dist A1/Ward A1 -> Beta/NewWard A1; Beta/NewWard B1 -> SAME_PROVINCE
	// base = 23000, petrol steps = (16000-15000)/500 = 2 -> 14% -> surcharge = 3220 -> raw = 26220 -> total = 26000
	resMixed := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-mixed","created_at":"2026-03-15","weight_g":1000,"from":{"ward":"Ward A1","district":"Dist A1","province":"Alpha"},"to":{"ward":"NewWard B1","province":"Beta"}}`,
	)))
	assertEqual(t, resMixed, "status", "quoted")
	assertEqual(t, resMixed, "lane", "SAME_PROVINCE")
	assertEqualNum(t, resMixed, "base", 23000)
	assertEqualNum(t, resMixed, "surcharge", 3220)
	assertEqualNum(t, resMixed, "total", 26000)
	assertNull(t, resMixed, "distance_km")

	// 5. Whitespace-only district "   " post-merger treated as new format
	resBlankDistOK := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-blank-dist-ok","created_at":"2026-03-15","weight_g":1000,"from":{"ward":"NewWard A1","district":"   ","province":"Beta"},"to":{"ward":"NewWard B1","province":"Beta"}}`,
	)))
	assertEqual(t, resBlankDistOK, "status", "quoted")
	assertEqual(t, resBlankDistOK, "lane", "SAME_PROVINCE")

	resBlankDistBad := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-blank-dist-bad","created_at":"2026-03-15","weight_g":1000,"from":{"ward":"Ward A1","district":"   ","province":"Alpha"},"to":{"ward":"NewWard B1","province":"Beta"}}`,
	)))
	assertRejected(t, resBlankDistBad, "UNKNOWN_NEW_ADDRESS")

	// 6. Mapping check precedence: from checked before to
	resFromOldToNewBad := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-map-1","created_at":"2026-03-15","weight_g":1000,"from":{"ward":"NoWard","district":"Dist A1","province":"Alpha"},"to":{"ward":"NoNewWard","province":"Beta"}}`,
	)))
	assertRejected(t, resFromOldToNewBad, "UNKNOWN_WARD")

	resFromNewToOldBad := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-map-2","created_at":"2026-03-15","weight_g":1000,"from":{"ward":"NoNewWard","province":"Beta"},"to":{"ward":"NoWard","district":"Dist A1","province":"Alpha"}}`,
	)))
	assertRejected(t, resFromNewToOldBad, "UNKNOWN_NEW_ADDRESS")

	// 7. AC-07 Rule 2 on custom dataset after roads date (2026-05-01):
	// Old-format and New-format for same physical endpoints must yield identical quotes.
	oldFmt := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-r2-old","created_at":"2026-05-01","weight_g":1000,"from":{"ward":"Ward A1","district":"Dist A1","province":"Alpha"},"to":{"ward":"Ward B1","district":"Dist B1","province":"Beta"}}`,
	)))
	newFmt := parseOutput(t, eng.ProcessOrder([]byte(
		`{"order_id":"c-r2-new","created_at":"2026-05-01","weight_g":1000,"from":{"ward":"NewWard A1","province":"Beta"},"to":{"ward":"NewWard B1","province":"Beta"}}`,
	)))
	for _, field := range []string{"status", "lane", "pickup_date", "promised_date"} {
		assertEqual(t, oldFmt, field, newFmt[field].(string))
	}
	for _, numField := range []string{"chargeable_g", "base", "surcharge", "total", "distance_km"} {
		assertEqualNum(t, oldFmt, numField, int(newFmt[numField].(float64)))
	}
	assertEqualNum(t, oldFmt, "distance_km", 30)
}

// --- AC-08: Duplicate Quoted & Rejected with Modified Payload ---

func TestAC08_DuplicateQuotedAndRejectedAndModifiedPayload(t *testing.T) {
	t.Run("Duplicate_Quoted_ModifiedPayload_DoesNotConsumeCapacity", func(t *testing.T) {
		eng := loadEngine(t)
		// Hồ Chí Minh pre-merger capacity on 2025-06-28 is 60kg (60,000g).
		order1 := []byte(`{"order_id":"dup-q-1","created_at":"2025-06-28","weight_g":40000,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`)
		// Modified date, weight, and addresses with same order_id
		order1Dup := []byte(`{"order_id":"dup-q-1","created_at":"2025-07-07","weight_g":25000,"from":{"ward":"Hoàn Kiếm","province":"Hà Nội"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		// Remaining 20kg on 2025-06-28 must still be available if duplicate didn't consume capacity
		order2 := []byte(`{"order_id":"dup-q-2","created_at":"2025-06-28","weight_g":20000,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`)

		r1 := parseOutput(t, eng.ProcessOrder(order1))
		rDup := parseOutput(t, eng.ProcessOrder(order1Dup))
		r2 := parseOutput(t, eng.ProcessOrder(order2))

		assertEqual(t, r1, "status", "quoted")
		assertBool(t, r1, "duplicate", false)
		assertEqual(t, r1, "pickup_date", "2025-06-28")

		assertBool(t, rDup, "duplicate", true)
		assertEqual(t, rDup, "status", "quoted")
		assertEqual(t, rDup, "lane", r1["lane"].(string))
		assertEqualNum(t, rDup, "chargeable_g", int(r1["chargeable_g"].(float64)))
		assertEqualNum(t, rDup, "total", int(r1["total"].(float64)))
		assertEqual(t, rDup, "pickup_date", "2025-06-28")

		assertEqual(t, r2, "status", "quoted")
		assertEqual(t, r2, "pickup_date", "2025-06-28")
	})

	t.Run("Duplicate_Rejected_ModifiedToValid_ReturnsFirstRejectionAndNoCapacityConsumed", func(t *testing.T) {
		eng := loadEngine(t)

		// Case 1: NO_PRICE_BOARD first, then valid payload with same order_id
		npbFirst := []byte(`{"order_id":"dup-npb","created_at":"2025-06-01","weight_g":60000,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`)
		npbValidRetry := []byte(`{"order_id":"dup-npb","created_at":"2025-06-28","weight_g":60000,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`)

		rNpb1 := parseOutput(t, eng.ProcessOrder(npbFirst))
		rNpb2 := parseOutput(t, eng.ProcessOrder(npbValidRetry))
		assertRejected(t, rNpb1, "NO_PRICE_BOARD")
		assertBool(t, rNpb1, "duplicate", false)
		assertRejected(t, rNpb2, "NO_PRICE_BOARD")
		assertBool(t, rNpb2, "duplicate", true)

		// Case 2: BAD_WEIGHT first, then valid payload with same order_id
		bwFirst := []byte(`{"order_id":"dup-bw","created_at":"2025-06-28","weight_g":0,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`)
		bwValidRetry := []byte(`{"order_id":"dup-bw","created_at":"2025-06-28","weight_g":60000,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`)

		rBw1 := parseOutput(t, eng.ProcessOrder(bwFirst))
		rBw2 := parseOutput(t, eng.ProcessOrder(bwValidRetry))
		assertRejected(t, rBw1, "BAD_WEIGHT")
		assertBool(t, rBw1, "duplicate", false)
		assertRejected(t, rBw2, "BAD_WEIGHT")
		assertBool(t, rBw2, "duplicate", true)

		// Verify full 60kg capacity on 2025-06-28 is still completely untouched
		afterOrder := []byte(`{"order_id":"after-rej","created_at":"2025-06-28","weight_g":60000,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"},"to":{"ward":"Tân Phong","district":"Quận 7","province":"Hồ Chí Minh"}}`)
		rAfter := parseOutput(t, eng.ProcessOrder(afterOrder))
		assertEqual(t, rAfter, "status", "quoted")
		assertEqual(t, rAfter, "pickup_date", "2025-06-28")
	})
}

// --- AC-10: Distance Rule Edge Cases ---

func TestAC10_DistanceRuleEdgeCases(t *testing.T) {
	t.Run("SameDepot_UnlistedInRoads_QuotedWithZeroKM", func(t *testing.T) {
		eng := loadEngine(t)
		in := []byte(`{"order_id":"dist-ag-same","created_at":"2025-09-08","weight_g":1000,"from":{"ward":"Phú Quốc","province":"An Giang"},"to":{"ward":"Phú Quốc","province":"An Giang"}}`)
		res := parseOutput(t, eng.ProcessOrder(in))
		assertEqual(t, res, "status", "quoted")
		assertEqual(t, res, "lane", "LOCAL")
		assertEqualNum(t, res, "distance_km", 0)
	})

	t.Run("DifferentDepots_OneUnlisted_NoRoute", func(t *testing.T) {
		eng := loadEngine(t)
		in := []byte(`{"order_id":"dist-ag-hcm","created_at":"2025-09-08","weight_g":1000,"from":{"ward":"Phú Quốc","province":"An Giang"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		res := parseOutput(t, eng.ProcessOrder(in))
		assertRejected(t, res, "NO_ROUTE")
	})

	t.Run("DisconnectedComponents_NoRoute", func(t *testing.T) {
		eng := loadEngine(t)
		in := []byte(`{"order_id":"dist-dn-hcm","created_at":"2025-09-08","weight_g":1000,"from":{"ward":"Hải Châu","province":"Đà Nẵng"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		res := parseOutput(t, eng.ProcessOrder(in))
		assertRejected(t, res, "NO_ROUTE")
	})

	t.Run("NoRoute_Precedes_TooHeavy", func(t *testing.T) {
		eng := loadEngine(t)
		// Đà Nẵng -> Hồ Chí Minh is unreachable AND 500kg exceeds every hub's capacity
		in := []byte(`{"order_id":"dist-noroute-heavy","created_at":"2025-09-08","weight_g":500000,"from":{"ward":"Hải Châu","province":"Đà Nẵng"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		res := parseOutput(t, eng.ProcessOrder(in))
		assertRejected(t, res, "NO_ROUTE")
	})

	t.Run("Boundary_MotorbikeMaxKM_vs_PlusOne", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "fees.json"), `{
  "lanes": {
    "LOCAL":         {"first_block": 10000, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 0},
    "SAME_PROVINCE": {"first_block": 10000, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 1},
    "SAME_REGION":   {"first_block": 10000, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 2},
    "CROSS_REGION":  {"first_block": 10000, "first_block_g": 1000, "per_extra_block": 1000, "extra_block_g": 500, "transit_days": 3}
  },
  "fuel_surcharge": {
    "petrol_reference": 20000,
    "diesel_reference": 18000,
    "surcharge_percent_per_step": 3,
    "cap_percent": 15,
    "step_size": 1000
  }
}`)
		writeFile(t, filepath.Join(dir, "provinces.json"), `["HubA", "HubB", "HubC"]`)
		writeFile(t, filepath.Join(dir, "regions.json"), `{"HubA": "RegSouth", "HubB": "RegSouth", "HubC": "RegSouth"}`)
		// Petrol: 1 step (3% = 300). Diesel: 4 steps (12% = 1200).
		writeFile(t, filepath.Join(dir, "fuel-prices.json"), `[{"effective_from": "2025-06-01", "petrol": 21000, "diesel": 22000}]`)
		// Province hub HubA has 10kg cap; Region hub RegSouth has 100kg cap.
		// A 15kg order succeeds ONLY if dispatched as truck (RegSouth), whereas 1kg reveals petrol vs diesel surcharge.
		writeFile(t, filepath.Join(dir, "capacity.json"), `[{"effective_from": "2025-06-01", "hubs": {"HubA": 10, "HubB": 50, "HubC": 50, "RegSouth": 100}}]`)
		writeFile(t, filepath.Join(dir, "mapping.csv"), `old_province,old_district,old_ward,new_province,new_ward,effective_from
HubA,DA,WA,HubA,WA,2025-07-01
HubB,DB,WB,HubB,WB,2025-07-01
HubC,DC,WC,HubC,WC,2025-07-01
`)
		writeFile(t, filepath.Join(dir, "roads.json"), `{
  "effective_from": "2025-09-01",
  "motorbike_max_km": 50,
  "extra_day_km": 500,
  "roads": [
    {"from": "HubA", "to": "HubB", "km": 50},
    {"from": "HubA", "to": "HubC", "km": 51}
  ]
}`)

		eng := loadCustomEngine(t, dir)

		// dist == motorbike_max_km (50) -> motorbike (petrol 3% = 300)
		res50 := parseOutput(t, eng.ProcessOrder([]byte(
			`{"order_id":"km-50","created_at":"2025-09-05","weight_g":1000,"from":{"ward":"WA","province":"HubA"},"to":{"ward":"WB","province":"HubB"}}`,
		)))
		assertEqual(t, res50, "status", "quoted")
		assertEqualNum(t, res50, "distance_km", 50)
		assertEqualNum(t, res50, "surcharge", 300)

		// dist == motorbike_max_km (50) with 15kg -> TOO_HEAVY because motorbike uses HubA (10kg cap)
		res50Heavy := parseOutput(t, eng.ProcessOrder([]byte(
			`{"order_id":"km-50-heavy","created_at":"2025-09-05","weight_g":15000,"from":{"ward":"WA","province":"HubA"},"to":{"ward":"WB","province":"HubB"}}`,
		)))
		assertRejected(t, res50Heavy, "TOO_HEAVY")

		// dist == motorbike_max_km + 1 (51) -> truck (diesel 12% = 1200)
		res51 := parseOutput(t, eng.ProcessOrder([]byte(
			`{"order_id":"km-51","created_at":"2025-09-05","weight_g":1000,"from":{"ward":"WA","province":"HubA"},"to":{"ward":"WC","province":"HubC"}}`,
		)))
		assertEqual(t, res51, "status", "quoted")
		assertEqualNum(t, res51, "distance_km", 51)
		assertEqualNum(t, res51, "surcharge", 1200)

		// dist == motorbike_max_km + 1 (51) with 15kg -> quoted because truck uses RegSouth (100kg cap)
		res51Heavy := parseOutput(t, eng.ProcessOrder([]byte(
			`{"order_id":"km-51-heavy","created_at":"2025-09-05","weight_g":15000,"from":{"ward":"WA","province":"HubA"},"to":{"ward":"WC","province":"HubC"}}`,
		)))
		assertEqual(t, res51Heavy, "status", "quoted")
		assertEqualNum(t, res51Heavy, "distance_km", 51)
	})

	t.Run("ExtraDays_FloorDivision", func(t *testing.T) {
		eng := loadEngine(t)
		// Hà Nội -> Hồ Chí Minh = 1630km; extra = floor(1630/500) = 3; CROSS_REGION transit = 3; total = 6 days
		in := []byte(`{"order_id":"dist-hn-hcm","created_at":"2025-09-08","weight_g":1000,"from":{"ward":"Hoàn Kiếm","province":"Hà Nội"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		res := parseOutput(t, eng.ProcessOrder(in))
		assertEqual(t, res, "status", "quoted")
		assertEqualNum(t, res, "distance_km", 1630)
		assertEqual(t, res, "pickup_date", "2025-09-08")
		assertEqual(t, res, "promised_date", "2025-09-14")
	})

	t.Run("PreRoads_NullDistance_LaneVehicle_And_DisconnectedAllowed", func(t *testing.T) {
		eng := loadEngine(t)
		// 2025-08-31: day before roads.json effective_from (2025-09-01)
		hnToHcm := []byte(`{"order_id":"preroads-1","created_at":"2025-08-31","weight_g":1000,"from":{"ward":"Hoàn Kiếm","province":"Hà Nội"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		res1 := parseOutput(t, eng.ProcessOrder(hnToHcm))
		assertEqual(t, res1, "status", "quoted")
		assertNull(t, res1, "distance_km")
		assertEqual(t, res1, "pickup_date", "2025-08-31")
		assertEqual(t, res1, "promised_date", "2025-09-03") // 3 transit days, 0 extra days

		// Đà Nẵng -> Hồ Chí Minh is disconnected in roads.json, but pre-roads order must succeed!
		dnToHcm := []byte(`{"order_id":"preroads-2","created_at":"2025-08-31","weight_g":1000,"from":{"ward":"Hải Châu","province":"Đà Nẵng"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`)
		res2 := parseOutput(t, eng.ProcessOrder(dnToHcm))
		assertEqual(t, res2, "status", "quoted")
		assertNull(t, res2, "distance_km")
		assertEqual(t, res2, "lane", "CROSS_REGION")
	})
}

// --- CLI Black-Box Verification ---

func TestCLI_RunScriptFromExternalWorkingDirWithRelativeDataPath(t *testing.T) {
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("Abs(..) failed: %v", err)
	}
	srcDataDir := filepath.Join(repoRoot, "data")
	runScript := filepath.Join(repoRoot, "run.sh")

	tmpDir := t.TempDir()
	dstDataDir := filepath.Join(tmpDir, "custom-data")
	if err := os.MkdirAll(dstDataDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	entries, err := os.ReadDir(srcDataDir)
	if err != nil {
		t.Fatalf("ReadDir(%q) failed: %v", srcDataDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(srcDataDir, entry.Name()))
		if err != nil {
			t.Fatalf("ReadFile(%q) failed: %v", entry.Name(), err)
		}
		if err := os.WriteFile(filepath.Join(dstDataDir, entry.Name()), b, 0o644); err != nil {
			t.Fatalf("WriteFile(%q) failed: %v", entry.Name(), err)
		}
	}

	stdinPayload := strings.Join([]string{
		`{"order_id":"order-0001","created_at":"2025-06-30","weight_g":1500,"from":{"ward":"Phú Cường","district":"Thủ Dầu Một","province":"Bình Dương"},"to":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}}`,
		`{"order_id":"order-0001","created_at":"2025-07-07","weight_g":5000,"from":{"ward":"Sài Gòn","province":"Hồ Chí Minh"},"to":{"ward":"Sài Gòn","province":"Hồ Chí Minh"}}`,
		`{"order_id":"cli-reject","created_at":"2025-06-30","weight_g":1500,"from":{"ward":"Bến Nghé","district":"Quận 1","province":"HCM"},"to":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}}`,
	}, "\n") + "\n"

	cmd := exec.Command(runScript, "./custom-data")
	cmd.Dir = tmpDir
	cmd.Stdin = strings.NewReader(stdinPayload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("run.sh failed: %v\nstderr: %s", err, stderr.String())
	}

	rawOut := strings.TrimSpace(stdout.String())
	lines := strings.Split(rawOut, "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSONL lines on stdout, got %d:\n%s", len(lines), rawOut)
	}

	// Ensure integer JSON values have no decimal ".0"
	decimalPattern := regexp.MustCompile(`:\s*-?\d+\.\d+`)
	for i, line := range lines {
		if decimalPattern.MatchString(line) {
			t.Errorf("line %d contains non-integer decimal JSON number: %s", i, line)
		}
	}

	// Line 1: order-0001 quoted
	r1 := parseOutput(t, []byte(lines[0]))
	assertEqual(t, r1, "order_id", "order-0001")
	assertEqual(t, r1, "status", "quoted")
	assertEqual(t, r1, "lane", "SAME_REGION")
	assertEqualNum(t, r1, "chargeable_g", 1500)
	assertEqualNum(t, r1, "base", 35000)
	assertEqualNum(t, r1, "surcharge", 1050)
	assertEqualNum(t, r1, "total", 36000)
	assertNull(t, r1, "distance_km")
	assertEqual(t, r1, "pickup_date", "2025-06-30")
	assertEqual(t, r1, "promised_date", "2025-07-02")
	assertBool(t, r1, "duplicate", false)

	// Line 2: duplicate of order-0001
	r2 := parseOutput(t, []byte(lines[1]))
	assertEqual(t, r2, "order_id", "order-0001")
	assertEqual(t, r2, "status", "quoted")
	assertEqual(t, r2, "lane", "SAME_REGION")
	assertEqualNum(t, r2, "total", 36000)
	assertBool(t, r2, "duplicate", true)

	// Line 3: cli-reject
	r3 := parseOutput(t, []byte(lines[2]))
	assertEqual(t, r3, "order_id", "cli-reject")
	assertRejected(t, r3, "UNKNOWN_PROVINCE")
	assertBool(t, r3, "duplicate", false)

	// Double-check UseNumber decoding confirms integer formatting
	var numCheck map[string]interface{}
	dec := json.NewDecoder(strings.NewReader(lines[0]))
	dec.UseNumber()
	if err := dec.Decode(&numCheck); err != nil {
		t.Fatalf("Decode with UseNumber failed: %v", err)
	}
	for _, k := range []string{"chargeable_g", "base", "surcharge", "total"} {
		n, ok := numCheck[k].(json.Number)
		if !ok {
			t.Errorf("field %q is not json.Number: %T", k, numCheck[k])
			continue
		}
		if _, err := n.Int64(); err != nil {
			t.Errorf("field %q = %q is not a pure integer: %v", k, n.String(), err)
		}
	}
}
