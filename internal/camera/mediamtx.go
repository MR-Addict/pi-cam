package camera

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// PathStatus is the subset of MediaMTX path state used by the dashboard.
type PathStatus struct {
	Ready         bool
	Tracks        []string
	Readers       int
	BytesReceived uint64
}

// Client reads runtime state from the MediaMTX control API on localhost.
type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 1500 * time.Millisecond},
	}
}

type pathsList struct {
	Items []struct {
		Name          string            `json:"name"`
		Ready         bool              `json:"ready"`
		Tracks        []string          `json:"tracks"`
		Readers       []json.RawMessage `json:"readers"`
		BytesReceived uint64            `json:"bytesReceived"`
	} `json:"items"`
}

// PathStatus fetches the current state of a path. A missing path is not an error.
func (c *Client) PathStatus(ctx context.Context, name string) (PathStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v3/paths/list", nil)
	if err != nil {
		return PathStatus{}, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return PathStatus{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return PathStatus{}, fmt.Errorf("mediamtx api status %d", resp.StatusCode)
	}
	var list pathsList
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return PathStatus{}, fmt.Errorf("decode mediamtx api: %w", err)
	}
	for _, item := range list.Items {
		if item.Name != name {
			continue
		}
		tracks := item.Tracks
		if tracks == nil {
			tracks = []string{}
		}
		return PathStatus{
			Ready:         item.Ready,
			Tracks:        tracks,
			Readers:       len(item.Readers),
			BytesReceived: item.BytesReceived,
		}, nil
	}
	return PathStatus{Tracks: []string{}}, nil
}
