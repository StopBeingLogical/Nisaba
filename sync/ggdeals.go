package sync

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const ggDealsBase = "https://api.gg.deals/v1/prices/by-steam-app-id/"
const ggDealsChunkSize = 100 // max IDs per request per API docs

func parseGGPrice(s string) float64 {
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

// ── API types ─────────────────────────────────────────────────────────────────

type ggDealsPriceFields struct {
	CurrentRetail      string `json:"currentRetail"`
	CurrentKeyshops    string `json:"currentKeyshops"`
	HistoricalRetail   string `json:"historicalRetail"`
	HistoricalKeyshops string `json:"historicalKeyshops"`
	Currency           string `json:"currency"`
}

type ggDealsGamePrices struct {
	Title  string             `json:"title"`
	URL    string             `json:"url"`
	Prices ggDealsPriceFields `json:"prices"`
}

type ggDealsResponse struct {
	Success bool                          `json:"success"`
	Data    map[string]*ggDealsGamePrices `json:"data"`
}

// ggDealsFetch calls the gg.deals API for a slice of Steam App IDs.
func ggDealsFetch(client *http.Client, apiKey string, appIDs []string) (map[string]*ggDealsGamePrices, error) {
	url := fmt.Sprintf("%s?key=%s&ids=%s&region=us",
		ggDealsBase, apiKey, strings.Join(appIDs, ","))

	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("rate limit exceeded (429)")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	var parsed ggDealsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if !parsed.Success {
		return nil, fmt.Errorf("API error: %s", string(body))
	}
	return parsed.Data, nil
}
