package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/models"
)

const defaultGeminiModel = "gemini-2.5-flash"

var ErrLLMNotConfigured = errors.New("LLM address parser disabled: set GEMINI_API_KEY or VERTEX_API_KEY to enable")

type LLMConfig struct {
	Provider       string // "google_ai" | "vertex_ai" | ""
	Model          string
	APIKey         string
	VertexProject  string
	VertexLocation string
	AccessToken    string
	ADCPath        string // path to application_default_credentials.json
	TokenURL       string // optional OAuth2 token endpoint override for tests
	BaseURL        string // optional override for unit tests
}

type LLMStatus struct {
	Configured bool   `json:"configured"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Label      string `json:"label"`
}

type ParseAddressRequest struct {
	FromText  string `json:"from_text"`
	ToText    string `json:"to_text"`
	CreatedAt string `json:"created_at"`
}

type ParseAddressResponse struct {
	From       models.RawAddress `json:"from"`
	To         models.RawAddress `json:"to"`
	Changes    []string          `json:"changes"`
	Warnings   []string          `json:"warnings"`
	Confidence string            `json:"confidence"`
	Provider   string            `json:"provider"`
	Model      string            `json:"model"`
	LatencyMS  float64           `json:"latency_ms"`
}

type AddressParser struct {
	ds     *data.DataStore
	cfg    LLMConfig
	client *http.Client
}

// NewAddressParserFromEnv builds an AddressParser from environment variables:
//   - Google AI Studio: GEMINI_API_KEY (or GOOGLE_API_KEY)
//   - Vertex AI Express: VERTEX_API_KEY
//   - Vertex AI Standard: VERTEX_PROJECT + VERTEX_ACCESS_TOKEN (+ optional VERTEX_LOCATION, default us-central1)
//   - Optional model override: GEMINI_MODEL (default gemini-2.5-flash)
func NewAddressParserFromEnv(ds *data.DataStore) *AddressParser {
	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if model == "" {
		model = defaultGeminiModel
	}

	if key := firstNonEmpty(os.Getenv("GEMINI_API_KEY"), os.Getenv("GOOGLE_API_KEY")); key != "" {
		return NewAddressParser(ds, LLMConfig{
			Provider: "google_ai",
			Model:    model,
			APIKey:   key,
		})
	}

	if vKey := strings.TrimSpace(os.Getenv("VERTEX_API_KEY")); vKey != "" {
		return NewAddressParser(ds, LLMConfig{
			Provider: "vertex_ai",
			Model:    model,
			APIKey:   vKey,
		})
	}

	vProj := strings.TrimSpace(os.Getenv("VERTEX_PROJECT"))
	vTok := strings.TrimSpace(os.Getenv("VERTEX_ACCESS_TOKEN"))
	if vProj != "" && vTok != "" {
		vLoc := strings.TrimSpace(os.Getenv("VERTEX_LOCATION"))
		if vLoc == "" {
			vLoc = "us-central1"
		}
		return NewAddressParser(ds, LLMConfig{
			Provider:       "vertex_ai",
			Model:          model,
			VertexProject:  vProj,
			VertexLocation: vLoc,
			AccessToken:    vTok,
		})
	}

	return NewAddressParser(ds, LLMConfig{Model: model})
}

func NewAddressParser(ds *data.DataStore, cfg LLMConfig) *AddressParser {
	if cfg.Model == "" {
		cfg.Model = defaultGeminiModel
	}
	return &AddressParser{
		ds:  ds,
		cfg: cfg,
		client: &http.Client{
			Timeout: 25 * time.Second,
		},
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func (p *AddressParser) isConfigured() bool {
	if p == nil {
		return false
	}
	switch p.cfg.Provider {
	case "google_ai":
		return p.cfg.APIKey != ""
	case "vertex_ai":
		return p.cfg.APIKey != "" || (p.cfg.VertexProject != "" && p.cfg.AccessToken != "")
	default:
		return false
	}
}

func (p *AddressParser) Status() LLMStatus {
	if !p.isConfigured() {
		return LLMStatus{
			Configured: false,
			Provider:   "disabled",
			Model:      p.cfg.Model,
			Label:      "Disabled — set GEMINI_API_KEY or VERTEX_API_KEY",
		}
	}
	label := fmt.Sprintf("Google AI · %s", p.cfg.Model)
	if p.cfg.Provider == "vertex_ai" {
		label = fmt.Sprintf("Vertex AI · %s", p.cfg.Model)
	}
	return LLMStatus{
		Configured: true,
		Provider:   p.cfg.Provider,
		Model:      p.cfg.Model,
		Label:      label,
	}
}

func (p *AddressParser) endpointAndAuth() (endpoint string, headerKey string, headerVal string, err error) {
	modelPath := url.PathEscape(p.cfg.Model)
	switch p.cfg.Provider {
	case "google_ai":
		base := strings.TrimRight(p.cfg.BaseURL, "/")
		if base == "" {
			base = "https://generativelanguage.googleapis.com"
		}
		return fmt.Sprintf("%s/v1beta/models/%s:generateContent", base, modelPath),
			"x-goog-api-key", p.cfg.APIKey, nil

	case "vertex_ai":
		if p.cfg.APIKey != "" {
			base := strings.TrimRight(p.cfg.BaseURL, "/")
			if base == "" {
				base = "https://aiplatform.googleapis.com"
			}
			return fmt.Sprintf("%s/v1/publishers/google/models/%s:generateContent?key=%s",
				base, modelPath, url.QueryEscape(p.cfg.APIKey)), "", "", nil
		}
		loc := p.cfg.VertexLocation
		if loc == "" {
			loc = "us-central1"
		}
		base := strings.TrimRight(p.cfg.BaseURL, "/")
		if base == "" {
			if loc == "global" {
				base = "https://aiplatform.googleapis.com"
			} else {
				base = fmt.Sprintf("https://%s-aiplatform.googleapis.com", loc)
			}
		}
		return fmt.Sprintf("%s/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
				base, url.PathEscape(p.cfg.VertexProject), url.PathEscape(loc), modelPath),
			"Authorization", "Bearer " + p.cfg.AccessToken, nil

	default:
		return "", "", "", ErrLLMNotConfigured
	}
}

func (p *AddressParser) buildSystemPrompt() string {
	var b strings.Builder
	b.WriteString("You are a Vietnamese delivery address parser for Mini Delivery/works.\n")
	b.WriteString("Your job is to convert messy, free-text Vietnamese addresses (with street numbers, landmarks, typos, missing diacritics, slang/abbreviations like SG/TPHCM/TDM/BD/HN/Q1, or delivery notes) into clean structured JSON for our deterministic pricing engine.\n\n")

	if p.ds != nil {
		b.WriteString(fmt.Sprintf("Administrative Merger Date: %s\n", p.ds.MergerDate.Format("2006-01-02")))
		b.WriteString("- If order created_at is BEFORE the merger date: return 3-tier old format (province, district, ward).\n")
		b.WriteString("- If order created_at is ON OR AFTER the merger date: you may return either valid 3-tier old format OR 2-tier new format (province, ward with district omitted/empty).\n\n")

		provs := make([]string, 0, len(p.ds.Provinces))
		for np := range p.ds.Provinces {
			provs = append(provs, p.ds.DisplayName(np))
		}
		sort.Strings(provs)
		b.WriteString("Known Provinces:\n")
		b.WriteString(strings.Join(provs, ", "))
		b.WriteString("\n\nKnown Address Catalog (old_province, old_district, old_ward -> new_province, new_ward):\n")
		for _, row := range p.ds.MappingRows {
			b.WriteString(fmt.Sprintf("- %s, %s, %s -> %s, %s\n",
				row.OldProvince, row.OldDistrict, row.OldWard, row.NewProvince, row.NewWard))
		}
	}

	b.WriteString("\nRules:\n")
	b.WriteString("1. Strip street numbers, building names, landmarks, and phone/delivery notes.\n")
	b.WriteString("2. Restore proper Vietnamese diacritics and match canonical catalog names whenever possible.\n")
	b.WriteString("3. Never invent nonexistent wards; if an abbreviation is ambiguous (e.g. 'DN' = Đà Nẵng vs Đồng Nai), use context from ward/district and note the ambiguity in warnings.\n")
	b.WriteString("4. List concise human-readable transformations in `changes` and rate `confidence` as high, medium, or low.\n")
	b.WriteString("5. Respond with JSON only matching the schema.\n")
	return b.String()
}

type llmAddrOut struct {
	Province string `json:"province"`
	District string `json:"district,omitempty"`
	Ward     string `json:"ward,omitempty"`
}

type llmParsedPayload struct {
	From       llmAddrOut `json:"from"`
	To         llmAddrOut `json:"to"`
	Changes    []string   `json:"changes"`
	Warnings   []string   `json:"warnings"`
	Confidence string     `json:"confidence"`
}

func (a llmAddrOut) toRawAddress() models.RawAddress {
	raw := models.RawAddress{
		Province: strings.TrimSpace(a.Province),
	}
	if d := strings.TrimSpace(a.District); d != "" {
		raw.District = d
	}
	if w := strings.TrimSpace(a.Ward); w != "" {
		raw.Ward = w
	}
	return raw
}

func (p *AddressParser) Parse(ctx context.Context, req ParseAddressRequest) (*ParseAddressResponse, error) {
	if !p.isConfigured() {
		return nil, ErrLLMNotConfigured
	}
	if strings.TrimSpace(req.FromText) == "" || strings.TrimSpace(req.ToText) == "" {
		return nil, errors.New("both from_text and to_text are required")
	}

	endpoint, hdrKey, hdrVal, err := p.endpointAndAuth()
	if err != nil {
		return nil, err
	}

	dateStr := strings.TrimSpace(req.CreatedAt)
	if dateStr == "" {
		dateStr = "2025-07-07"
	}

	userMsg := fmt.Sprintf(
		"Order created_at: %s\nMessy Origin (from): %s\nMessy Destination (to): %s\nReturn structured JSON.",
		dateStr, req.FromText, req.ToText,
	)

	addrSchema := map[string]interface{}{
		"type": "OBJECT",
		"properties": map[string]interface{}{
			"province": map[string]interface{}{"type": "STRING"},
			"district": map[string]interface{}{"type": "STRING"},
			"ward":     map[string]interface{}{"type": "STRING"},
		},
		"required": []string{"province"},
	}

	reqBody := map[string]interface{}{
		"systemInstruction": map[string]interface{}{
			"parts": []map[string]string{{"text": p.buildSystemPrompt()}},
		},
		"contents": []map[string]interface{}{
			{
				"role":  "user",
				"parts": []map[string]string{{"text": userMsg}},
			},
		},
		"generationConfig": map[string]interface{}{
			"temperature":      0,
			"responseMimeType": "application/json",
			"responseSchema": map[string]interface{}{
				"type": "OBJECT",
				"properties": map[string]interface{}{
					"from":       addrSchema,
					"to":         addrSchema,
					"changes":    map[string]interface{}{"type": "ARRAY", "items": map[string]interface{}{"type": "STRING"}},
					"warnings":   map[string]interface{}{"type": "ARRAY", "items": map[string]interface{}{"type": "STRING"}},
					"confidence": map[string]interface{}{"type": "STRING", "enum": []string{"high", "medium", "low"}},
				},
				"required": []string{"from", "to", "changes", "warnings", "confidence"},
			},
		},
	}

	payloadBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal gemini request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("build http request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if hdrKey != "" {
		httpReq.Header.Set(hdrKey, hdrVal)
	}

	start := time.Now()
	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini request failed: %w", err)
	}
	defer httpResp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(httpResp.Body, 2*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read gemini response: %w", err)
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		var apiErr struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(respBytes, &apiErr) == nil && apiErr.Error.Message != "" {
			return nil, fmt.Errorf("gemini API HTTP %d: %s", httpResp.StatusCode, apiErr.Error.Message)
		}
		return nil, fmt.Errorf("gemini API HTTP %d: %s", httpResp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var genResp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &genResp); err != nil {
		return nil, fmt.Errorf("decode gemini envelope: %w", err)
	}
	if len(genResp.Candidates) == 0 || len(genResp.Candidates[0].Content.Parts) == 0 {
		return nil, errors.New("gemini returned empty candidates")
	}

	rawJSON := strings.TrimSpace(genResp.Candidates[0].Content.Parts[0].Text)
	rawJSON = strings.TrimPrefix(rawJSON, "```json")
	rawJSON = strings.TrimPrefix(rawJSON, "```")
	rawJSON = strings.TrimSuffix(rawJSON, "```")
	rawJSON = strings.TrimSpace(rawJSON)

	var parsed llmParsedPayload
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return nil, fmt.Errorf("decode gemini structured JSON: %w", err)
	}

	if parsed.Changes == nil {
		parsed.Changes = []string{}
	}
	if parsed.Warnings == nil {
		parsed.Warnings = []string{}
	}
	if parsed.Confidence == "" {
		parsed.Confidence = "medium"
	}

	return &ParseAddressResponse{
		From:       parsed.From.toRawAddress(),
		To:         parsed.To.toRawAddress(),
		Changes:    parsed.Changes,
		Warnings:   parsed.Warnings,
		Confidence: parsed.Confidence,
		Provider:   p.cfg.Provider,
		Model:      p.cfg.Model,
		LatencyMS:  float64(time.Since(start).Microseconds()) / 1000.0,
	}, nil
}
