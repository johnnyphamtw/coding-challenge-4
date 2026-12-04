package main

import (
	"context"
	"errors"

	"mini-delivery/internal/data"
	"mini-delivery/internal/models"
)

var ErrLLMNotConfigured = errors.New("LLM address parser disabled: set GEMINI_API_KEY or VERTEX_API_KEY to enable")

type LLMConfig struct {
	Provider       string // "google_ai" | "vertex_ai" | ""
	Model          string
	APIKey         string
	VertexProject  string
	VertexLocation string
	AccessToken    string
	BaseURL        string // optional override for tests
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
	ds  *data.DataStore
	cfg LLMConfig
}

func NewAddressParserFromEnv(ds *data.DataStore) *AddressParser {
	return &AddressParser{ds: ds}
}

func NewAddressParser(ds *data.DataStore, cfg LLMConfig) *AddressParser {
	return &AddressParser{ds: ds, cfg: cfg}
}

func (p *AddressParser) Status() LLMStatus {
	return LLMStatus{}
}

func (p *AddressParser) Parse(ctx context.Context, req ParseAddressRequest) (*ParseAddressResponse, error) {
	return nil, errors.New("not implemented")
}
