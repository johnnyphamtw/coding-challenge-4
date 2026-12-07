package fuelsync

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const sampleWebgiaHTML = `
<div class="table-responsive">
  <table class="table table-radius table-hover">
    <thead><tr><th>Sản phẩm</th><th class="text-right">Vùng 1</th><th class="text-right">Vùng 2</th></tr></thead>
    <tbody>
      <tr><th><a href="#">Xăng E10 RON 95 mức 5</a></th><td class="text-right">20.880</td><td class="text-right">21.290</td></tr>
      <tr><th><a href="#">Xăng E10 RON 95 mức 3</a></th><td class="text-right">18.580</td><td class="text-right">18.950</td></tr>
      <tr><th><a href="#">Xăng E5 RON 92 mức 2</a></th><td class="text-right">17.840</td><td class="text-right">18.190</td></tr>
      <tr><th><a href="#">Dầu DO 0,001S mức 5</a></th><td class="text-right">26.880</td><td class="text-right">27.410</td></tr>
      <tr><th><a href="#">Dầu DO 0,05S mức 2</a></th><td class="text-right">24.780</td><td class="text-right">25.270</td></tr>
      <tr><th><a href="#">Dầu hỏa 2-K</a></th><td class="text-right">24.300</td><td class="text-right">24.780</td></tr>
      <tr><td colspan="3" class="donvi"><small>Đơn vị: đồng / lít</small></td></tr>
    </tbody>
  </table>
</div>
`

const seedFuelJSON = `[
  {"effective_from": "2025-06-28", "petrol": 21050, "diesel": 19707},
  {"effective_from": "2025-09-01", "petrol": 21150, "diesel": 20480}
]
`

func TestExtractFromHTML(t *testing.T) {
	petrol, diesel, err := ExtractFromHTML(sampleWebgiaHTML)
	if err != nil {
		t.Fatalf("ExtractFromHTML returned error: %v", err)
	}
	if petrol != 20880 {
		t.Errorf("petrol = %d, want 20880", petrol)
	}
	if diesel != 24780 {
		t.Errorf("diesel = %d, want 24780", diesel)
	}
}

func TestExtractFromHTML_MalformedErrors(t *testing.T) {
	cases := []struct {
		name string
		html string
	}{
		{"empty", ""},
		{"no_tbody", "<html><body><table><tr><td>hello</td></tr></table></body></html>"},
		{"unclosed_tbody", "<tbody><tr><th>Xăng RON 95</th><td>20.880</td></tr>"},
		{"missing_diesel", "<tbody><tr><th>Xăng RON 95</th><td>20.880</td></tr></tbody>"},
		{"non_numeric", "<tbody><tr><th>Xăng RON 95</th><td>N/A</td></tr><tr><th>Dầu DO 0,05S</th><td>bad</td></tr></tbody>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if p, d, err := ExtractFromHTML(tc.html); err == nil {
				t.Fatalf("expected error for %s, got petrol=%d diesel=%d", tc.name, p, d)
			}
		})
	}
}

func TestSyncWithOptions_AppendsWhenStaleAndSkipsWhenCurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fuel-prices.json")
	if err := os.WriteFile(path, []byte(seedFuelJSON), 0644); err != nil {
		t.Fatal(err)
	}

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(sampleWebgiaHTML))
	}))
	defer srv.Close()

	// 1st call: stale (2025-09-01 < 2026-12-07) -> fetches once & appends
	res, err := SyncWithOptions(path, srv.URL, "2026-12-07", srv.Client())
	if err != nil {
		t.Fatalf("1st sync failed: %v", err)
	}
	if !res.Updated || res.Entry.EffectiveFrom != "2026-12-07" || res.Entry.Petrol != 20880 || res.Entry.Diesel != 24780 {
		t.Fatalf("unexpected 1st sync result: %+v", res)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", hits)
	}

	// Verify file contents now have 3 entries and original 2 are preserved
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var entries []Entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("updated file is invalid JSON: %v\n%s", err, string(raw))
	}
	if len(entries) != 3 || entries[0].EffectiveFrom != "2025-06-28" || entries[2].EffectiveFrom != "2026-12-07" {
		t.Fatalf("unexpected entries: %+v", entries)
	}

	// 2nd call on same day -> skips network completely (0 additional hits)
	res2, err := SyncWithOptions(path, srv.URL, "2026-12-07", srv.Client())
	if err != nil {
		t.Fatalf("2nd sync failed: %v", err)
	}
	if res2.Updated {
		t.Fatalf("expected Updated=false on same day, got %+v", res2)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 0 new HTTP calls on 2nd sync, total hits=%d", hits)
	}
}

func TestSyncWithOptions_FallbackPreservesExistingJSON(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		timeout time.Duration
	}{
		{
			name: "http_500",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
			timeout: time.Second,
		},
		{
			name: "broken_html_no_tbody",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("<html><body>Just a moment...</body></html>"))
			},
			timeout: time.Second,
		},
		{
			name: "timeout",
			handler: func(w http.ResponseWriter, r *http.Request) {
				time.Sleep(150 * time.Millisecond)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(sampleWebgiaHTML))
			},
			timeout: 30 * time.Millisecond,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fuel-prices.json")
			if err := os.WriteFile(path, []byte(seedFuelJSON), 0644); err != nil {
				t.Fatal(err)
			}

			srv := httptest.NewServer(tc.handler)
			defer srv.Close()

			client := &http.Client{Timeout: tc.timeout}
			res, err := SyncWithOptions(path, srv.URL, "2026-12-07", client)
			if err == nil {
				t.Fatalf("expected error for %s, got nil (res=%+v)", tc.name, res)
			}
			if res.Updated {
				t.Fatalf("expected Updated=false on failure")
			}

			// Existing JSON file must remain byte-for-byte intact
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(after) != seedFuelJSON {
				t.Fatalf("fuel-prices.json was modified on failure!\ngot:\n%s\nwant:\n%s", string(after), seedFuelJSON)
			}
		})
	}
}
