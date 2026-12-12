package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	srv, err := NewServer("../../data", "../../examples/worked-examples.json")
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	return srv
}

func TestStaticAndEndpoints(t *testing.T) {
	srv := newTestServer(t)
	handler := srv.routes()

	// 1. GET /
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Mini Delivery/works") {
		t.Fatalf("GET / failed: status=%d", rec.Code)
	}

	// 2. GET /api/presets
	req = httptest.NewRequest(http.MethodGet, "/api/presets", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/presets status=%d", rec.Code)
	}
	var presets []PresetScenario
	if err := json.Unmarshal(rec.Body.Bytes(), &presets); err != nil {
		t.Fatalf("unmarshal presets: %v", err)
	}
	if len(presets) != 20 {
		t.Fatalf("expected 20 presets (19 official + duplicate-demo), got %d", len(presets))
	}

	// 3. GET /api/graph
	req = httptest.NewRequest(http.MethodGet, "/api/graph", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/graph status=%d", rec.Code)
	}
	var graph GraphResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil {
		t.Fatalf("unmarshal graph: %v", err)
	}
	if len(graph.Nodes) != 10 || len(graph.Edges) != 7 {
		t.Fatalf("expected 10 nodes and 7 edges, got %d nodes, %d edges", len(graph.Nodes), len(graph.Edges))
	}
	for _, n := range graph.Nodes {
		if n.Lat < 8.0 || n.Lat > 23.5 || n.Lon < 102.0 || n.Lon > 110.0 {
			t.Fatalf("node %s has out-of-bounds Vietnam coordinates: lat=%.2f lon=%.2f", n.Name, n.Lat, n.Lon)
		}
	}

	// 4. GET /api/metadata
	req = httptest.NewRequest(http.MethodGet, "/api/metadata", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/metadata status=%d", rec.Code)
	}

	// 5. POST /api/quote with plain RawOrder
	plainOrder := `{"order_id":"order-0001","created_at":"2025-06-30","weight_g":1500,"from":{"ward":"Phú Cường","district":"Thủ Dầu Một","province":"Bình Dương"},"to":{"ward":"Bến Nghé","district":"Quận 1","province":"Hồ Chí Minh"}}`
	req = httptest.NewRequest(http.MethodPost, "/api/quote", bytes.NewBufferString(plainOrder))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/quote status=%d body=%s", rec.Code, rec.Body.String())
	}
	var qResp QuoteResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &qResp); err != nil {
		t.Fatalf("unmarshal quote response: %v", err)
	}
	if qResp.Quote.Total == nil || *qResp.Quote.Total != 36000 {
		t.Fatalf("expected total 36000, got %+v", qResp.Quote)
	}
	if qResp.State.CacheSize != 1 {
		t.Fatalf("expected cache size 1, got %d", qResp.State.CacheSize)
	}

	// 6. POST /api/quote with What-If Date Shift override to 2025-07-07 -> should drop from 36,000 to 26,000
	overrideReq := `{"order":` + plainOrder + `,"overrides":{"date_override":"2025-07-07","dry_run":true}}`
	req = httptest.NewRequest(http.MethodPost, "/api/quote", bytes.NewBufferString(overrideReq))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/quote override status=%d", rec.Code)
	}
	var ovResp QuoteResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &ovResp); err != nil {
		t.Fatalf("unmarshal override response: %v", err)
	}
	if ovResp.Quote.Total == nil || *ovResp.Quote.Total != 26000 {
		t.Fatalf("expected post-merger total 26000, got %+v", ovResp.Quote)
	}
	if ovResp.BaselineQuote == nil || ovResp.BaselineQuote.Total == nil || *ovResp.BaselineQuote.Total != 36000 {
		t.Fatalf("expected baseline total 36000, got %+v", ovResp.BaselineQuote)
	}

	// 7. POST /api/reset
	req = httptest.NewRequest(http.MethodPost, "/api/reset", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/reset status=%d", rec.Code)
	}
	var resetResp struct {
		OK    bool         `json:"ok"`
		State StatePayload `json:"state"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resetResp)
	if !resetResp.OK || resetResp.State.CacheSize != 0 || len(resetResp.State.HubSnapshots) != 0 {
		t.Fatalf("expected clean state after reset, got %+v", resetResp)
	}

	// 8. POST /api/benchmark
	req = httptest.NewRequest(http.MethodPost, "/api/benchmark", bytes.NewBufferString(`{"count":2000}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/benchmark status=%d body=%s", rec.Code, rec.Body.String())
	}
	var benchResp BenchmarkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &benchResp); err != nil {
		t.Fatalf("unmarshal benchmark response: %v", err)
	}
	if benchResp.Count != 2000 || benchResp.Quoted+benchResp.Rejected != 2000 || benchResp.OrdersPerSec <= 0 {
		t.Fatalf("unexpected benchmark response: %+v", benchResp)
	}

	// 9. GET /api/benchmark-stream SSE progress frames
	req = httptest.NewRequest(http.MethodGet, "/api/benchmark-stream?count=4000", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/benchmark-stream status=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream content-type, got %q", ct)
	}
	sseBody := rec.Body.String()
	if !strings.Contains(sseBody, `"phase":"running"`) || !strings.Contains(sseBody, `"phase":"done"`) || !strings.Contains(sseBody, `"processed":4000`) {
		t.Fatalf("SSE stream missing expected running/done frames:\n%s", sseBody)
	}
}

func TestPresentationUIElementsAndCanonicalRegions(t *testing.T) {
	srv := newTestServer(t)
	handler := srv.routes()

	// 1. HTML includes 5th Design & AI tab, 20M Scale section, updated 5.10s / dayBlock copy, and Presenter Dock
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status=%d", rec.Code)
	}
	html := rec.Body.String()
	for _, token := range []string{
		`data-page="design"`,
		`id="pageDesign"`,
		`id="systemDesignDiagram"`,
		`What it is:`,
		`id="orderDrawerBackdrop"`,
		`id="datasetSwitcher"`,
		`id="addrModeTabs"`,
		`id="chkAiValidate"`,
		`id="aiReviewPanel"`,
		`New Order`,
		`id="scale20mSection"`,
		`id="btnPresenterToggle"`,
		`id="presenterDock"`,
		`id="adrModalBackdrop"`,
		`data-adr-lang="vn"`,
		`1M Live Demo`,
		`id="nyanProgressWrap"`,
		`id="nyanCatSprite"`,
		`id="btnCancelBenchmark"`,
		`data-arch-view="20m"`,
		`5.10s`,
		`196,215`,
		`dayBlock`,
	} {
		if !strings.Contains(html, token) {
			t.Errorf("GET / HTML missing expected presentation token %q", token)
		}
	}
	for _, removed := range []string{`id="btnOpenMessyDrawer"`, `id="messyDrawerBackdrop"`} {
		if strings.Contains(html, removed) {
			t.Errorf("GET / HTML should not contain removed split-drawer token %q", removed)
		}
	}

	// 2. /api/graph returns canonical DisplayName regions (not lowercased normalized strings)
	req = httptest.NewRequest(http.MethodGet, "/api/graph", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var graph GraphResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil {
		t.Fatalf("unmarshal graph: %v", err)
	}
	foundHCM := false
	for _, n := range graph.Nodes {
		if n.ID == "hồ chí minh" {
			foundHCM = true
			if n.Region != "Đông Nam Bộ" {
				t.Errorf("graph node HCM region = %q, want canonical %q", n.Region, "Đông Nam Bộ")
			}
		}
	}
	if !foundHCM {
		t.Fatalf("HCM node missing from /api/graph")
	}

	// 3. /api/metadata returns canonical DisplayName regions
	req = httptest.NewRequest(http.MethodGet, "/api/metadata", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var meta struct {
		Provinces []struct {
			Name   string `json:"name"`
			Region string `json:"region"`
		} `json:"provinces"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("unmarshal metadata: %v", err)
	}
	for _, p := range meta.Provinces {
		if p.Name == "Hồ Chí Minh" && p.Region != "Đông Nam Bộ" {
			t.Errorf("metadata province HCM region = %q, want canonical %q", p.Region, "Đông Nam Bộ")
		}
	}
}

func TestGraphFullVietnamDataset(t *testing.T) {
	srv, err := NewServer("../../data-vn", "../../examples/worked-examples.json")
	if err != nil {
		t.Fatalf("NewServer(data-vn) failed: %v", err)
	}
	handler := srv.routes()

	req := httptest.NewRequest(http.MethodGet, "/api/graph", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/graph status=%d", rec.Code)
	}
	var graph GraphResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil {
		t.Fatalf("unmarshal graph: %v", err)
	}
	if len(graph.Nodes) != 63 {
		t.Fatalf("expected 63 province nodes in data-vn, got %d", len(graph.Nodes))
	}
	if len(graph.Edges) < 120 {
		t.Fatalf("expected >= 120 road edges in data-vn, got %d", len(graph.Edges))
	}
	for _, n := range graph.Nodes {
		if !n.Connected {
			t.Errorf("node %s expected Connected=true in data-vn", n.Name)
		}
		if n.Lat < 8.0 || n.Lat > 23.5 || n.Lon < 102.0 || n.Lon > 110.0 {
			t.Errorf("node %s has out-of-bounds Vietnam coordinates: lat=%.2f lon=%.2f", n.Name, n.Lat, n.Lon)
		}
		if n.ID == "an giang" && n.IsIslandNote != "" {
			t.Errorf("connected mainland An Giang should not carry island note, got %q", n.IsIslandNote)
		}
	}
}

func TestDatasetSwitchEndpoint(t *testing.T) {
	srv := newTestServer(t)
	handler := srv.routes()

	// 1. Metadata exposes both demo (10-prov) and vn (63-prov) sibling datasets
	req := httptest.NewRequest(http.MethodGet, "/api/metadata", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/metadata status=%d", rec.Code)
	}
	var meta struct {
		ActiveDataset string          `json:"active_dataset"`
		Datasets      []DatasetOption `json:"datasets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("unmarshal metadata: %v", err)
	}
	if meta.ActiveDataset != "demo" || len(meta.Datasets) < 2 {
		t.Fatalf("expected active=demo with >=2 datasets, got active=%q count=%d", meta.ActiveDataset, len(meta.Datasets))
	}

	// 2. Switch live to "vn" -> /api/graph immediately returns 63 nodes & >=120 edges
	req = httptest.NewRequest(http.MethodPost, "/api/dataset", bytes.NewBufferString(`{"dataset":"vn"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/dataset(vn) status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/graph", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var vnGraph GraphResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &vnGraph); err != nil {
		t.Fatalf("unmarshal vn graph: %v", err)
	}
	if len(vnGraph.Nodes) != 63 || len(vnGraph.Edges) < 120 {
		t.Fatalf("expected 63 nodes and >=120 edges after switching to vn, got %d nodes, %d edges", len(vnGraph.Nodes), len(vnGraph.Edges))
	}

	// 3. Switch back to "demo" -> /api/graph returns 10 nodes & 7 edges
	req = httptest.NewRequest(http.MethodPost, "/api/dataset", bytes.NewBufferString(`{"dataset":"demo"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/dataset(demo) status=%d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/graph", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var demoGraph GraphResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &demoGraph)
	if len(demoGraph.Nodes) != 10 || len(demoGraph.Edges) != 7 {
		t.Fatalf("expected 10 nodes and 7 edges after switching back to demo, got %d nodes, %d edges", len(demoGraph.Nodes), len(demoGraph.Edges))
	}

	// 4. Unknown dataset returns 400
	req = httptest.NewRequest(http.MethodPost, "/api/dataset", bytes.NewBufferString(`{"dataset":"mars"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown dataset, got %d", rec.Code)
	}
}

func TestParseAddressEndpoint_DisabledAndEnabled(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("VERTEX_API_KEY", "")
	t.Setenv("VERTEX_PROJECT", "")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	t.Setenv("VERTEX_ACCESS_TOKEN", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(t.TempDir(), "missing-adc.json"))
	t.Setenv("HOME", t.TempDir())

	srv := newTestServer(t)
	handler := srv.routes()

	// 1. Metadata exposes llm.configured=false
	req := httptest.NewRequest(http.MethodGet, "/api/metadata", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var meta struct {
		LLM LLMStatus `json:"llm"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("unmarshal metadata: %v", err)
	}
	if meta.LLM.Configured {
		t.Fatalf("expected llm.configured=false, got %+v", meta.LLM)
	}

	// 2. POST /api/parse-address returns 503 when unconfigured
	body := `{"from_text":"Phu Cuong, TDM, BD","to_text":"Ben Nghe, Q1, SG","created_at":"2025-07-07"}`
	req = httptest.NewRequest(http.MethodPost, "/api/parse-address", bytes.NewBufferString(body))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when unconfigured, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. With a configured mock Gemini backend, POST /api/parse-address returns 200 with structured addresses
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(mockGeminiResponseJSON(`{
			"from": {"province": "Bình Dương", "district": "Thủ Dầu Một", "ward": "Phú Cường"},
			"to":   {"province": "Hồ Chí Minh", "district": "Quận 1", "ward": "Bến Nghé"},
			"changes": ["Expanded TDM & SG"],
			"warnings": [],
			"confidence": "high"
		}`))
	}))
	defer ts.Close()

	srv.addrParser = NewAddressParser(srv.ds, LLMConfig{
		Provider: "google_ai",
		Model:    "gemini-2.5-flash",
		APIKey:   "mock-key",
		BaseURL:  ts.URL,
	})

	req = httptest.NewRequest(http.MethodPost, "/api/parse-address", bytes.NewBufferString(body))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with mock Gemini, got %d body=%s", rec.Code, rec.Body.String())
	}
	var parsed ParseAddressResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal parse response: %v", err)
	}
	if parsed.From.Province != "Bình Dương" || parsed.To.Province != "Hồ Chí Minh" || parsed.Provider != "google_ai" {
		t.Fatalf("unexpected parse response: %+v", parsed)
	}
}
