package fuelsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultURL     = "https://webgia.com/gia-xang-dau/petrolimex/"
	DefaultTimeout = 3 * time.Second
	maxBodyBytes   = 2 << 20 // 2 MiB safety cap
)

// Entry matches one row in data/fuel-prices.json.
type Entry struct {
	EffectiveFrom string `json:"effective_from"`
	Petrol        int    `json:"petrol"`
	Diesel        int    `json:"diesel"`
}

// Result summarizes what SyncIfStale / SyncWithOptions did.
type Result struct {
	Updated bool   `json:"updated"`
	Entry   Entry  `json:"entry"`
	Message string `json:"message"`
}

var (
	reRow  = regexp.MustCompile(`(?is)<tr[^>]*>\s*<th[^>]*>(.*?)</th>\s*<td[^>]*>(.*?)</td>`)
	reTags = regexp.MustCompile(`<[^>]+>`)
)

// SyncIfStale checks <dataDir>/fuel-prices.json. If its latest effective_from
// date is not today, it fetches today's Petrolimex prices from DefaultURL
// (3-second timeout), extracts Petrol & Diesel from the first <tbody>, and
// appends today's board to fuel-prices.json. On any error, the existing JSON
// file is left completely untouched.
func SyncIfStale(dataDir string) (Result, error) {
	filePath := filepath.Join(dataDir, "fuel-prices.json")
	today := time.Now().Format("2006-01-02")
	client := &http.Client{Timeout: DefaultTimeout}
	return SyncWithOptions(filePath, DefaultURL, today, client)
}

// SyncWithOptions is the deterministic, testable sync entrypoint.
func SyncWithOptions(filePath, url, today string, client *http.Client) (Result, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return Result{}, fmt.Errorf("read fuel-prices.json: %w", err)
	}

	var entries []Entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return Result{}, fmt.Errorf("parse fuel-prices.json: %w", err)
	}

	// Find latest effective_from date in existing file
	var latest Entry
	for _, e := range entries {
		if e.EffectiveFrom > latest.EffectiveFrom {
			latest = e
		}
	}

	if latest.EffectiveFrom >= today {
		return Result{
			Updated: false,
			Entry:   latest,
			Message: fmt.Sprintf("fuel-prices.json already up to date (%s)", latest.EffectiveFrom),
		}, nil
	}

	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return Result{Entry: latest}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "MiniDeliveryEngine/1.0 (+fuel-sync)")

	resp, err := client.Do(req)
	if err != nil {
		return Result{Entry: latest}, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Result{Entry: latest}, fmt.Errorf("unexpected HTTP %d from %s", resp.StatusCode, url)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return Result{Entry: latest}, fmt.Errorf("read response body: %w", err)
	}

	petrol, diesel, err := ExtractFromHTML(string(body))
	if err != nil {
		return Result{Entry: latest}, fmt.Errorf("extract fuel prices: %w", err)
	}

	newEntry := Entry{
		EffectiveFrom: today,
		Petrol:        petrol,
		Diesel:        diesel,
	}
	entries = append(entries, newEntry)

	if err := writeEntriesAtomic(filePath, entries); err != nil {
		return Result{Entry: latest}, fmt.Errorf("write fuel-prices.json: %w", err)
	}

	return Result{
		Updated: true,
		Entry:   newEntry,
		Message: fmt.Sprintf("synced live prices for %s (petrol=%d, diesel=%d)", today, petrol, diesel),
	}, nil
}

// ExtractFromHTML extracts Region 1 Petrol (RON 95) and Diesel (DO 0,05S)
// prices in VND from the first <tbody> block of the fixed Petrolimex price HTML.
func ExtractFromHTML(html string) (petrol, diesel int, err error) {
	lower := strings.ToLower(html)
	start := strings.Index(lower, "<tbody")
	if start == -1 {
		return 0, 0, errors.New("no <tbody> tag found in HTML")
	}
	end := strings.Index(lower[start:], "</tbody>")
	if end == -1 {
		return 0, 0, errors.New("unclosed <tbody> tag in HTML")
	}
	tbody := html[start : start+end]

	var fallbackDiesel int
	matches := reRow.FindAllStringSubmatch(tbody, -1)
	for _, m := range matches {
		product := cleanText(m[1])
		price, ok := parseVNDPrice(cleanText(m[2]))
		if !ok {
			continue
		}
		upper := strings.ToUpper(product)
		if petrol == 0 && strings.Contains(upper, "RON 95") {
			petrol = price
		}
		if diesel == 0 && (strings.Contains(upper, "DO 0,05S") || strings.Contains(upper, "DO 0.05S")) {
			diesel = price
		}
		if fallbackDiesel == 0 && strings.Contains(upper, "DO 0,001S") {
			fallbackDiesel = price
		}
	}

	if diesel == 0 {
		diesel = fallbackDiesel
	}
	if petrol <= 0 || diesel <= 0 {
		return 0, 0, fmt.Errorf("incomplete prices extracted (petrol=%d, diesel=%d)", petrol, diesel)
	}
	return petrol, diesel, nil
}

func cleanText(s string) string {
	s = reTags.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

// parseVNDPrice converts Vietnamese formatted prices like "20.880" or "24,780" to 20880 / 24780.
func parseVNDPrice(s string) (int, bool) {
	cleaned := strings.NewReplacer(".", "", ",", "", " ", "").Replace(s)
	v, err := strconv.Atoi(cleaned)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// writeEntriesAtomic writes entries in compact 1-line-per-entry format via temp file + rename
// so fuel-prices.json is never partially written or corrupted on failure.
func writeEntriesAtomic(filePath string, entries []Entry) error {
	var buf bytes.Buffer
	buf.WriteString("[\n")
	for i, e := range entries {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		buf.WriteString("  ")
		buf.Write(line)
		if i < len(entries)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("]\n")

	tmpPath := filePath + ".tmp"
	if err := os.WriteFile(tmpPath, buf.Bytes(), 0644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, filePath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
