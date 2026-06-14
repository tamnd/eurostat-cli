package eurostat_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tamnd/eurostat-cli/eurostat"
)

// minimalJSONStat returns a minimal JSON-stat response with 2 dimensions (geo x time),
// 2x2 = 4 values.
func minimalJSONStat() []byte {
	b, _ := json.Marshal(map[string]interface{}{
		"version": "2.0",
		"class":   "dataset",
		"label":   "Test dataset",
		"source":  "Eurostat",
		"updated": "2024-01-01",
		"id":      []string{"geo", "time"},
		"size":    []int{2, 2},
		"dimension": map[string]interface{}{
			"geo": map[string]interface{}{
				"label": "Geo",
				"category": map[string]interface{}{
					"index": map[string]interface{}{"DE": 0, "FR": 1},
					"label": map[string]interface{}{"DE": "Germany", "FR": "France"},
				},
			},
			"time": map[string]interface{}{
				"label": "Time",
				"category": map[string]interface{}{
					"index": map[string]interface{}{"2022": 0, "2023": 1},
					"label": map[string]interface{}{"2022": "2022", "2023": "2023"},
				},
			},
		},
		"value": map[string]interface{}{
			"0": 84.0,
			"1": 85.0,
			"2": 67.0,
			"3": nil,
		},
	})
	return b
}

func minimalDataflows() []byte {
	b, _ := json.Marshal(map[string]interface{}{
		"data": map[string]interface{}{
			"dataflows": []map[string]interface{}{
				{"id": "demo_gind", "name": "Population change - Demographic balance"},
				{"id": "nama_10_gdp", "name": "GDP and main components"},
			},
		},
	})
	return b
}

func newTestClient(baseURL string) *eurostat.Client {
	cfg := eurostat.DefaultConfig()
	cfg.BaseURL = baseURL
	cfg.Rate = 0
	return eurostat.NewClient(cfg)
}

func TestGetData(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(minimalJSONStat())
	}))
	defer ts.Close()

	c := newTestClient(ts.URL)
	records, err := c.GetData(context.Background(), "test_ds", eurostat.DataOptions{})
	if err != nil {
		t.Fatalf("GetData: %v", err)
	}
	if len(records) == 0 {
		t.Fatal("expected records, got none")
	}
	// At least one record should have geo and time
	found := false
	for _, r := range records {
		if r.Dataset != "test_ds" {
			t.Errorf("dataset = %q, want test_ds", r.Dataset)
		}
		if r.Geo != "" && r.Time != "" {
			found = true
		}
	}
	if !found {
		t.Error("expected at least one record with geo and time set")
	}
}

func TestGetDataWithLimit(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(minimalJSONStat())
	}))
	defer ts.Close()

	c := newTestClient(ts.URL)
	records, err := c.GetData(context.Background(), "test_ds", eurostat.DataOptions{Limit: 2})
	if err != nil {
		t.Fatalf("GetData: %v", err)
	}
	if len(records) > 2 {
		t.Errorf("expected at most 2 records with limit, got %d", len(records))
	}
}

func TestGetDataNilValue(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(minimalJSONStat())
	}))
	defer ts.Close()

	c := newTestClient(ts.URL)
	records, err := c.GetData(context.Background(), "test_ds", eurostat.DataOptions{})
	if err != nil {
		t.Fatalf("GetData: %v", err)
	}
	var nilCount int
	for _, r := range records {
		if r.Value == nil {
			nilCount++
		}
	}
	if nilCount == 0 {
		t.Error("expected at least one record with nil value")
	}
}

func TestListDatasets(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(minimalDataflows())
	}))
	defer ts.Close()

	c := newTestClient(ts.URL)
	datasets, err := c.ListDatasets(context.Background(), 0)
	if err != nil {
		t.Fatalf("ListDatasets: %v", err)
	}
	if len(datasets) != 2 {
		t.Fatalf("expected 2 datasets, got %d", len(datasets))
	}
	if datasets[0].ID != "demo_gind" {
		t.Errorf("datasets[0].ID = %q, want demo_gind", datasets[0].ID)
	}
	if datasets[1].Name == "" {
		t.Error("expected non-empty name for second dataset")
	}
}

func TestGetMetadata(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(minimalJSONStat())
	}))
	defer ts.Close()

	c := newTestClient(ts.URL)
	meta, err := c.GetMetadata(context.Background(), "test_ds")
	if err != nil {
		t.Fatalf("GetMetadata: %v", err)
	}
	if meta.Dataset != "test_ds" {
		t.Errorf("Dataset = %q, want test_ds", meta.Dataset)
	}
	if meta.Label != "Test dataset" {
		t.Errorf("Label = %q, want Test dataset", meta.Label)
	}
	if meta.Source != "Eurostat" {
		t.Errorf("Source = %q, want Eurostat", meta.Source)
	}
	if len(meta.Dimensions) == 0 {
		t.Error("expected at least one dimension")
	}
	found := false
	for _, d := range meta.Dimensions {
		if d.ID == "geo" {
			found = true
			if d.Values["DE"] != "Germany" {
				t.Errorf("geo DE label = %q, want Germany", d.Values["DE"])
			}
		}
	}
	if !found {
		t.Error("expected geo dimension in metadata")
	}
}

func TestRetryOn503(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(minimalDataflows())
	}))
	defer ts.Close()

	cfg := eurostat.DefaultConfig()
	cfg.BaseURL = ts.URL
	cfg.Rate = 0
	cfg.Retries = 4
	c := eurostat.NewClient(cfg)

	datasets, err := c.ListDatasets(context.Background(), 0)
	if err != nil {
		t.Fatalf("expected success after retries, got: %v", err)
	}
	if len(datasets) != 2 {
		t.Errorf("expected 2 datasets, got %d", len(datasets))
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
}
