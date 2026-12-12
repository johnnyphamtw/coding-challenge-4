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
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mini-delivery/internal/data"
	"mini-delivery/internal/models"
)

const (
	defaultGeminiModel    = "gemini-3-flash-preview"
	defaultVertexLocation = "global"
	defaultOAuthTokenURL  = "https://oauth2.googleapis.com/token"
)

var ErrLLMNotConfigured = errors.New("LLM address parser disabled: configure Vertex AI ADC or set GEMINI_API_KEY to enable")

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

type adcUserCreds struct {
	Type           string `json:"type"`
	ClientID       string `json:"client_id"`
	ClientSecret   string `json:"client_secret"`
	RefreshToken   string `json:"refresh_token"`
	QuotaProjectID string `json:"quota_project_id"`
}

type AddressParser struct {
	ds     *data.DataStore
	cfg    LLMConfig
	client *http.Client

	adc         *adcUserCreds
	tokenMu     sync.Mutex
	cachedToken string
	tokenExpiry time.Time
}

// NewAddressParserFromEnv builds an AddressParser from environment variables & ADC:
//   - Google AI Studio: GEMINI_API_KEY (or GOOGLE_API_KEY)
//   - Vertex AI Express: VERTEX_API_KEY
//   - Vertex AI Standard (Bearer): VERTEX_PROJECT + VERTEX_ACCESS_TOKEN (+ optional VERTEX_LOCATION)
//   - Vertex AI Standard (ADC): $GOOGLE_APPLICATION_CREDENTIALS or ~/.config/gcloud/application_default_credentials.json
//     (project resolved from VERTEX_PROJECT -> GOOGLE_CLOUD_PROJECT -> ADC quota_project_id)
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

	vProj := firstNonEmpty(os.Getenv("VERTEX_PROJECT"), os.Getenv("GOOGLE_CLOUD_PROJECT"))
	vLoc := firstNonEmpty(os.Getenv("VERTEX_LOCATION"), os.Getenv("GOOGLE_CLOUD_LOCATION"), defaultVertexLocation)
	vTok := strings.TrimSpace(os.Getenv("VERTEX_ACCESS_TOKEN"))
	if vProj != "" && vTok != "" {
		return NewAddressParser(ds, LLMConfig{
			Provider:       "vertex_ai",
			Model:          model,
			VertexProject:  vProj,
			VertexLocation: vLoc,
			AccessToken:    vTok,
		})
	}

	// Auto-discover Application Default Credentials (authorized_user)
	adcPath := strings.TrimSpace(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"))
	if adcPath == "" {
		if home := strings.TrimSpace(os.Getenv("HOME")); home != "" {
			adcPath = filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")
		}
	}
	if adcPath != "" {
		if creds, err := loadADCUserCreds(adcPath); err == nil {
			proj := firstNonEmpty(vProj, creds.QuotaProjectID)
			if proj != "" {
				return NewAddressParser(ds, LLMConfig{
					Provider:       "vertex_ai",
					Model:          model,
					VertexProject:  proj,
					VertexLocation: vLoc,
					ADCPath:        adcPath,
				})
			}
		}
	}

	return NewAddressParser(ds, LLMConfig{Model: model})
}

func NewAddressParser(ds *data.DataStore, cfg LLMConfig) *AddressParser {
	if cfg.Model == "" {
		cfg.Model = defaultGeminiModel
	}
	if cfg.VertexLocation == "" {
		cfg.VertexLocation = defaultVertexLocation
	}

	var adc *adcUserCreds
	if cfg.ADCPath != "" {
		if creds, err := loadADCUserCreds(cfg.ADCPath); err == nil {
			adc = creds
			if cfg.VertexProject == "" {
				cfg.VertexProject = creds.QuotaProjectID
			}
			if cfg.Provider == "" && cfg.VertexProject != "" {
				cfg.Provider = "vertex_ai"
			}
		}
	}

	return &AddressParser{
		ds:  ds,
		cfg: cfg,
		adc: adc,
		client: &http.Client{
			Timeout: 25 * time.Second,
		},
	}
}

// WithDataStore returns a new AddressParser bound to ds while preserving LLM credentials/config.
func (p *AddressParser) WithDataStore(ds *data.DataStore) *AddressParser {
	if p == nil {
		return NewAddressParserFromEnv(ds)
	}
	return NewAddressParser(ds, p.cfg)
}

func loadADCUserCreds(path string) (*adcUserCreds, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c adcUserCreds
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if c.Type != "authorized_user" || c.ClientID == "" || c.ClientSecret == "" || c.RefreshToken == "" {
		return nil, errors.New("unsupported or incomplete ADC file")
	}
	return &c, nil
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
		if p.cfg.APIKey != "" {
			return true
		}
		if p.cfg.VertexProject != "" && (p.cfg.AccessToken != "" || p.adc != nil) {
			return true
		}
		return false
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
			Label:      "Disabled — configure Vertex AI ADC or set GEMINI_API_KEY",
		}
	}
	label := fmt.Sprintf("Google AI · %s", p.cfg.Model)
	if p.cfg.Provider == "vertex_ai" {
		if p.adc != nil {
			label = fmt.Sprintf("Vertex AI (ADC) · %s", p.cfg.Model)
		} else {
			label = fmt.Sprintf("Vertex AI · %s", p.cfg.Model)
		}
	}
	return LLMStatus{
		Configured: true,
		Provider:   p.cfg.Provider,
		Model:      p.cfg.Model,
		Label:      label,
	}
}

func (p *AddressParser) getADCAccessToken(ctx context.Context) (string, error) {
	if p.adc == nil {
		return "", ErrLLMNotConfigured
	}
	p.tokenMu.Lock()
	defer p.tokenMu.Unlock()

	if p.cachedToken != "" && time.Now().Before(p.tokenExpiry.Add(-60*time.Second)) {
		return p.cachedToken, nil
	}

	tokenURL := p.cfg.TokenURL
	if tokenURL == "" {
		tokenURL = defaultOAuthTokenURL
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", p.adc.ClientID)
	form.Set("client_secret", p.adc.ClientSecret)
	form.Set("refresh_token", p.adc.RefreshToken)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("build OAuth2 refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("ADC token refresh failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", fmt.Errorf("read OAuth2 token response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("ADC token refresh HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tokResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tokResp); err != nil {
		return "", fmt.Errorf("decode OAuth2 token response: %w", err)
	}
	if tokResp.AccessToken == "" {
		return "", errors.New("OAuth2 token response missing access_token")
	}
	if tokResp.ExpiresIn <= 0 {
		tokResp.ExpiresIn = 3600
	}

	p.cachedToken = tokResp.AccessToken
	p.tokenExpiry = time.Now().Add(time.Duration(tokResp.ExpiresIn) * time.Second)
	return p.cachedToken, nil
}

func (p *AddressParser) endpointAndHeaders(ctx context.Context) (endpoint string, headers map[string]string, err error) {
	modelPath := url.PathEscape(p.cfg.Model)
	headers = make(map[string]string)

	switch p.cfg.Provider {
	case "google_ai":
		base := strings.TrimRight(p.cfg.BaseURL, "/")
		if base == "" {
			base = "https://generativelanguage.googleapis.com"
		}
		headers["x-goog-api-key"] = p.cfg.APIKey
		return fmt.Sprintf("%s/v1beta/models/%s:generateContent", base, modelPath), headers, nil

	case "vertex_ai":
		if p.cfg.APIKey != "" {
			base := strings.TrimRight(p.cfg.BaseURL, "/")
			if base == "" {
				base = "https://aiplatform.googleapis.com"
			}
			return fmt.Sprintf("%s/v1/publishers/google/models/%s:generateContent?key=%s",
				base, modelPath, url.QueryEscape(p.cfg.APIKey)), headers, nil
		}

		token := p.cfg.AccessToken
		if token == "" && p.adc != nil {
			token, err = p.getADCAccessToken(ctx)
			if err != nil {
				return "", nil, err
			}
			headers["x-goog-user-project"] = p.cfg.VertexProject
		}
		if token == "" {
			return "", nil, ErrLLMNotConfigured
		}

		loc := p.cfg.VertexLocation
		if loc == "" {
			loc = defaultVertexLocation
		}
		base := strings.TrimRight(p.cfg.BaseURL, "/")
		if base == "" {
			if loc == "global" {
				base = "https://aiplatform.googleapis.com"
			} else {
				base = fmt.Sprintf("https://%s-aiplatform.googleapis.com", loc)
			}
		}
		headers["Authorization"] = "Bearer " + token
		return fmt.Sprintf("%s/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
			base, url.PathEscape(p.cfg.VertexProject), url.PathEscape(loc), modelPath), headers, nil

	default:
		return "", nil, ErrLLMNotConfigured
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
	b.WriteString("5. If an input address is already clean and matches the catalog for the given created_at date, keep its fields unchanged and do not list spurious edits in `changes`.\n")
	b.WriteString("6. Respond with JSON only matching the schema.\n")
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

	endpoint, headers, err := p.endpointAndHeaders(ctx)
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
	for k, v := range headers {
		httpReq.Header.Set(k, v)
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
