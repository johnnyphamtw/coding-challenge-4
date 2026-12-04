package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mini-delivery/internal/data"
	"mini-delivery/internal/engine"
	"mini-delivery/internal/models"
)

func loadTestDataStore(t *testing.T) *data.DataStore {
	t.Helper()
	ds, err := data.LoadAll("../../data")
	if err != nil {
		t.Fatalf("data.LoadAll failed: %v", err)
	}
	return ds
}

func mockGeminiResponseJSON(payload string) []byte {
	resp := map[string]interface{}{
		"candidates": []map[string]interface{}{
			{
				"content": map[string]interface{}{
					"parts": []map[string]interface{}{
						{"text": payload},
					},
				},
			},
		},
	}
	b, _ := json.Marshal(resp)
	return b
}

func TestAddressParser_DisabledWhenNoCredentials(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("VERTEX_API_KEY", "")
	t.Setenv("VERTEX_PROJECT", "")
	t.Setenv("VERTEX_LOCATION", "")
	t.Setenv("VERTEX_ACCESS_TOKEN", "")

	ds := loadTestDataStore(t)
	parser := NewAddressParserFromEnv(ds)

	st := parser.Status()
	if st.Configured {
		t.Fatalf("expected Configured=false when no API key is set, got %+v", st)
	}
	if _, err := parser.Parse(context.Background(), ParseAddressRequest{
		FromText:  "Phu Cuong, TDM, BD",
		ToText:    "Ben Nghe, Q1, SG",
		CreatedAt: "2025-07-07",
	}); !errors.Is(err, ErrLLMNotConfigured) {
		t.Fatalf("expected ErrLLMNotConfigured, got %v", err)
	}
}

func TestAddressParser_GoogleAIStudio_AndDeterministicQuote(t *testing.T) {
	ds := loadTestDataStore(t)

	var gotPath, gotAPIKey, gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("x-goog-api-key")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)

		w.Header().Set("Content-Type", "application/json")
		w.Write(mockGeminiResponseJSON(`{
			"from": {"province": "Bình Dương", "district": "Thủ Dầu Một", "ward": "Phú Cường"},
			"to":   {"province": "Hồ Chí Minh", "district": "Quận 1", "ward": "Bến Nghé"},
			"changes": ["Stripped street '230 Dai lo Binh Duong'", "Expanded 'TDM, BD' -> 'Thủ Dầu Một, Bình Dương'", "Expanded 'SG' -> 'Hồ Chí Minh'"],
			"warnings": [],
			"confidence": "high"
		}`))
	}))
	defer ts.Close()

	parser := NewAddressParser(ds, LLMConfig{
		Provider: "google_ai",
		Model:    "gemini-2.5-flash",
		APIKey:   "test-ai-key",
		BaseURL:  ts.URL,
	})

	if !parser.Status().Configured || parser.Status().Provider != "google_ai" {
		t.Fatalf("unexpected status: %+v", parser.Status())
	}

	res, err := parser.Parse(context.Background(), ParseAddressRequest{
		FromText:  "230 Dai lo Binh Duong, P. Phu Cuong, TDM, BD (goi truoc)",
		ToText:    "45 Le Loi, gan cho Ben Thanh, Ben Nghe, Q1, SG",
		CreatedAt: "2025-07-07",
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	if gotPath != "/v1beta/models/gemini-2.5-flash:generateContent" {
		t.Errorf("request path = %q, want /v1beta/models/gemini-2.5-flash:generateContent", gotPath)
	}
	if gotAPIKey != "test-ai-key" {
		t.Errorf("x-goog-api-key = %q, want test-ai-key", gotAPIKey)
	}
	// Verify catalog grounding from DataStore (not hardcoded) & structured JSON mode
	for _, needle := range []string{"Phú Cường", "Bến Nghé", "2025-07-01", "application/json"} {
		if !strings.Contains(gotBody, needle) {
			t.Errorf("request body missing expected grounding/config token %q", needle)
		}
	}
	if res.Provider != "google_ai" || res.Model != "gemini-2.5-flash" || res.Confidence != "high" {
		t.Errorf("unexpected response metadata: %+v", res)
	}
	if res.From.Province != "Bình Dương" || res.To.Province != "Hồ Chí Minh" {
		t.Errorf("unexpected parsed addresses: from=%+v to=%+v", res.From, res.To)
	}

	// Verify parsed addresses flow cleanly through our untouched deterministic engine!
	eng := engine.New(ds)
	rawOrd := models.RawOrder{
		OrderID:   "llm-demo-1",
		CreatedAt: "2025-07-07",
		WeightG:   1500,
		From:      res.From,
		To:        res.To,
	}
	ordBytes, _ := json.Marshal(rawOrd)
	outBytes := eng.ProcessOrder(ordBytes)

	var quote models.QuoteOutput
	if err := json.Unmarshal(outBytes, &quote); err != nil {
		t.Fatalf("unmarshal quote: %v", err)
	}
	if quote.Status != "quoted" || quote.Lane == nil || *quote.Lane != "SAME_PROVINCE" || quote.Total == nil || *quote.Total != 26000 {
		t.Fatalf("expected quoted SAME_PROVINCE 26000 from deterministic engine, got %s", string(outBytes))
	}
}

func TestAddressParser_VertexAI_ExpressAndStandard(t *testing.T) {
	ds := loadTestDataStore(t)

	t.Run("vertex_express_api_key", func(t *testing.T) {
		var gotPath, gotKey string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotKey = r.URL.Query().Get("key")
			w.Header().Set("Content-Type", "application/json")
			w.Write(mockGeminiResponseJSON(`{
				"from": {"province": "Hồ Chí Minh", "ward": "Thủ Dầu Một"},
				"to":   {"province": "Hồ Chí Minh", "ward": "Sài Gòn"},
				"changes": ["Mapped to 2-tier post-merger wards"],
				"warnings": [],
				"confidence": "high"
			}`))
		}))
		defer ts.Close()

		parser := NewAddressParser(ds, LLMConfig{
			Provider: "vertex_ai",
			Model:    "gemini-2.5-flash",
			APIKey:   "vertex-express-key",
			BaseURL:  ts.URL,
		})
		res, err := parser.Parse(context.Background(), ParseAddressRequest{
			FromText:  "TDM, HCM",
			ToText:    "Sai Gon, HCM",
			CreatedAt: "2025-07-07",
		})
		if err != nil {
			t.Fatalf("Vertex Express Parse failed: %v", err)
		}
		if gotPath != "/v1/publishers/google/models/gemini-2.5-flash:generateContent" {
			t.Errorf("Vertex Express path = %q", gotPath)
		}
		if gotKey != "vertex-express-key" {
			t.Errorf("Vertex Express query key = %q, want vertex-express-key", gotKey)
		}
		if res.Provider != "vertex_ai" {
			t.Errorf("provider = %q, want vertex_ai", res.Provider)
		}
	})

	t.Run("vertex_standard_project_bearer", func(t *testing.T) {
		var gotPath, gotAuth string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			w.Write(mockGeminiResponseJSON(`{
				"from": {"province": "Đà Nẵng", "ward": "Hội An"},
				"to":   {"province": "Đà Nẵng", "ward": "Hải Châu"},
				"changes": ["Resolved Hoi An -> Đà Nẵng"],
				"warnings": ["'DN' could mean Đà Nẵng or Đồng Nai; inferred Đà Nẵng from Hải Châu"],
				"confidence": "medium"
			}`))
		}))
		defer ts.Close()

		parser := NewAddressParser(ds, LLMConfig{
			Provider:       "vertex_ai",
			Model:          "gemini-2.5-flash",
			VertexProject:  "demo-proj",
			VertexLocation: "us-central1",
			AccessToken:    "tok-abc",
			BaseURL:        ts.URL,
		})
		res, err := parser.Parse(context.Background(), ParseAddressRequest{
			FromText:  "Hoi An, QNam",
			ToText:    "Hai Chau, DN",
			CreatedAt: "2025-09-08",
		})
		if err != nil {
			t.Fatalf("Vertex Standard Parse failed: %v", err)
		}
		wantPath := "/v1/projects/demo-proj/locations/us-central1/publishers/google/models/gemini-2.5-flash:generateContent"
		if gotPath != wantPath {
			t.Errorf("Vertex Standard path = %q, want %q", gotPath, wantPath)
		}
		if gotAuth != "Bearer tok-abc" {
			t.Errorf("Authorization = %q, want Bearer tok-abc", gotAuth)
		}
		if len(res.Warnings) == 0 {
			t.Errorf("expected ambiguity warning to be preserved")
		}
	})
}

func TestAddressParser_HandlesHTTPError(t *testing.T) {
	ds := loadTestDataStore(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"API key invalid"}}`, http.StatusUnauthorized)
	}))
	defer ts.Close()

	parser := NewAddressParser(ds, LLMConfig{
		Provider: "google_ai",
		Model:    "gemini-2.5-flash",
		APIKey:   "bad-key",
		BaseURL:  ts.URL,
	})
	if _, err := parser.Parse(context.Background(), ParseAddressRequest{
		FromText:  "Q1, SG",
		ToText:    "Q7, SG",
		CreatedAt: "2025-07-07",
	}); err == nil {
		t.Fatalf("expected error on 401 response, got nil")
	}
}
