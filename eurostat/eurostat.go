// Package eurostat is the library behind the eurostat command line:
// the HTTP client, request shaping, and the typed data models for the
// Eurostat data API at ec.europa.eu/eurostat.
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
package eurostat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Host is the Eurostat dissemination API host.
const Host = "ec.europa.eu"

// Config holds all tunables for the Client.
type Config struct {
	BaseURL   string
	UserAgent string
	Rate      time.Duration
	Timeout   time.Duration
	Retries   int
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() Config {
	return Config{
		BaseURL:   "https://ec.europa.eu/eurostat/api/dissemination",
		UserAgent: "eurostat-cli/0.1.0 (github.com/tamnd/eurostat-cli)",
		Rate:      300 * time.Millisecond,
		Timeout:   30 * time.Second,
		Retries:   3,
	}
}

// Client talks to the Eurostat API over HTTP.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	last time.Time
}

// NewClient returns a Client configured via cfg.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// --- Data models ---

// DataRecord is one row extracted from a JSON-stat dataset.
type DataRecord struct {
	Dataset   string   `json:"dataset"`
	Geo       string   `json:"geo,omitempty"`
	Time      string   `json:"time,omitempty"`
	Indicator string   `json:"indicator,omitempty"`
	Value     *float64 `json:"value"`
	Unit      string   `json:"unit,omitempty"`
}

// DatasetInfo describes one Eurostat dataset/dataflow.
type DatasetInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Updated string `json:"updated,omitempty"`
}

// Metadata describes dimensions of a dataset.
type Metadata struct {
	Dataset    string          `json:"dataset"`
	Label      string          `json:"label"`
	Source     string          `json:"source"`
	Updated    string          `json:"updated"`
	Dimensions []DimensionInfo `json:"dimensions"`
}

// DimensionInfo describes one dimension in a dataset.
type DimensionInfo struct {
	ID     string            `json:"id"`
	Label  string            `json:"label"`
	Values map[string]string `json:"values"` // code -> label
}

// --- JSON-stat response types ---

type jsonStatResponse struct {
	Version string            `json:"version"`
	Class   string            `json:"class"`
	Label   string            `json:"label"`
	Source  string            `json:"source"`
	Updated string            `json:"updated"`
	ID      []string          `json:"id"`
	Size    []int             `json:"size"`
	Dimension map[string]struct {
		Label    string `json:"label"`
		Category struct {
			Index map[string]int    `json:"index"`
			Label map[string]string `json:"label"`
		} `json:"category"`
	} `json:"dimension"`
	Value map[string]interface{} `json:"value"`
}

// dataflowsResponse is the response shape for the SDMX dataflows endpoint.
type dataflowsResponse struct {
	Data struct {
		Dataflows []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			// timestamps are sometimes present
		} `json:"dataflows"`
	} `json:"data"`
}

// --- API methods ---

// DataOptions holds optional query parameters for GetData.
type DataOptions struct {
	Geo   string
	Time  string
	Limit int
}

// GetData fetches a dataset and returns flattened records.
func (c *Client) GetData(ctx context.Context, dataset string, opts DataOptions) ([]*DataRecord, error) {
	u := c.cfg.BaseURL + "/statistics/1.0/data/" + dataset + "?format=JSON&lang=EN"
	if opts.Geo != "" {
		u += "&geo=" + opts.Geo
	}
	if opts.Time != "" {
		u += "&time=" + opts.Time
	}

	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}

	var stat jsonStatResponse
	if err := json.Unmarshal(body, &stat); err != nil {
		return nil, fmt.Errorf("decode dataset %s: %w", dataset, err)
	}

	return flattenJSONStat(dataset, &stat, opts.Limit), nil
}

// flattenJSONStat converts a JSON-stat response into DataRecord rows.
func flattenJSONStat(dataset string, stat *jsonStatResponse, limit int) []*DataRecord {
	ids := stat.ID
	sizes := stat.Size

	if len(ids) == 0 || len(sizes) == 0 {
		return nil
	}

	// Build strides: strides[i] = product of sizes[i+1...]
	strides := make([]int, len(ids))
	strides[len(ids)-1] = 1
	for i := len(ids) - 2; i >= 0; i-- {
		strides[i] = strides[i+1] * sizes[i+1]
	}

	// Invert each dimension's index map: numeric position -> code
	invertedIndex := make([]map[int]string, len(ids))
	for i, dimID := range ids {
		dim, ok := stat.Dimension[dimID]
		if !ok {
			continue
		}
		inv := make(map[int]string, len(dim.Category.Index))
		for code, pos := range dim.Category.Index {
			inv[pos] = code
		}
		invertedIndex[i] = inv
	}

	// Determine helper maps for known dimensions
	geoIdx := -1
	timeIdx := -1
	indicIdx := -1
	for i, id := range ids {
		switch id {
		case "geo":
			geoIdx = i
		case "time":
			timeIdx = i
		case "indic_de", "na_item", "unit", "indicator":
			indicIdx = i
		}
	}

	var records []*DataRecord
	for posStr, rawVal := range stat.Value {
		pos, err := strconv.Atoi(posStr)
		if err != nil {
			continue
		}

		// Decode position back to per-dimension codes
		codes := make([]string, len(ids))
		remaining := pos
		for i := range ids {
			dimPos := remaining / strides[i]
			remaining = remaining % strides[i]
			if invertedIndex[i] != nil {
				codes[i] = invertedIndex[i][dimPos]
			}
		}

		var val *float64
		switch v := rawVal.(type) {
		case float64:
			val = &v
		case int:
			f := float64(v)
			val = &f
		}

		rec := &DataRecord{Dataset: dataset, Value: val}
		if geoIdx >= 0 {
			rec.Geo = codes[geoIdx]
		}
		if timeIdx >= 0 {
			rec.Time = codes[timeIdx]
		}
		if indicIdx >= 0 {
			rec.Indicator = codes[indicIdx]
		}

		records = append(records, rec)
		if limit > 0 && len(records) >= limit {
			break
		}
	}
	return records
}

// ListDatasets returns a list of available Eurostat datasets/dataflows.
func (c *Client) ListDatasets(ctx context.Context, limit int) ([]*DatasetInfo, error) {
	u := c.cfg.BaseURL + "/sdmx/2.1/dataflow/ESTAT/all?format=json&lang=en"
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}

	var resp dataflowsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode dataflows: %w", err)
	}

	var out []*DatasetInfo
	for _, df := range resp.Data.Dataflows {
		out = append(out, &DatasetInfo{
			ID:   df.ID,
			Name: df.Name,
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// GetMetadata returns dimension metadata for a dataset.
func (c *Client) GetMetadata(ctx context.Context, dataset string) (*Metadata, error) {
	u := c.cfg.BaseURL + "/statistics/1.0/data/" + dataset + "?format=JSON&lang=EN"
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}

	var stat jsonStatResponse
	if err := json.Unmarshal(body, &stat); err != nil {
		return nil, fmt.Errorf("decode dataset %s: %w", dataset, err)
	}

	meta := &Metadata{
		Dataset: dataset,
		Label:   stat.Label,
		Source:  stat.Source,
		Updated: stat.Updated,
	}

	for _, dimID := range stat.ID {
		dim, ok := stat.Dimension[dimID]
		if !ok {
			continue
		}
		di := DimensionInfo{
			ID:     dimID,
			Label:  dim.Label,
			Values: make(map[string]string, len(dim.Category.Label)),
		}
		for code, label := range dim.Category.Label {
			di.Values[code] = label
		}
		meta.Dimensions = append(meta.Dimensions, di)
	}

	return meta, nil
}

// --- HTTP internals ---

func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.cfg.Rate <= 0 {
		return
	}
	c.mu.Lock()
	wait := c.cfg.Rate - time.Since(c.last)
	c.last = time.Now().Add(max0(wait))
	c.mu.Unlock()
	if wait > 0 {
		time.Sleep(wait)
	}
}

func max0(d time.Duration) time.Duration {
	if d < 0 {
		return 0
	}
	return d
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
