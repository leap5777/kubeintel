package prometheus

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// AuthType mirrors the values stored in prometheus_sources.auth_type.
type AuthType string

const (
	AuthNone   AuthType = "none"
	AuthBearer AuthType = "bearer"
	AuthBasic  AuthType = "basic"
)

// Auth holds the credentials for a Prometheus endpoint.
// Populate only the fields that match AuthType.
type Auth struct {
	Type        AuthType
	BearerToken string // AuthBearer
	Username    string // AuthBasic
	Password    string // AuthBasic
}

// Client queries a single Prometheus endpoint.
type Client struct {
	baseURL string
	auth    Auth
	http    *http.Client
}

// NewClient creates a client with no authentication.
func NewClient(baseURL string) *Client {
	return newClient(baseURL, Auth{Type: AuthNone})
}

// NewClientBearer creates a client that sends a Bearer token.
func NewClientBearer(baseURL, token string) *Client {
	return newClient(baseURL, Auth{Type: AuthBearer, BearerToken: token})
}

// NewClientBasic creates a client that uses HTTP Basic auth.
func NewClientBasic(baseURL, username, password string) *Client {
	return newClient(baseURL, Auth{Type: AuthBasic, Username: username, Password: password})
}

// NewClientFromAuth creates a client from a pre-built Auth struct.
// Used by the ingestion pipeline after loading sources from the DB.
func NewClientFromAuth(baseURL string, auth Auth) *Client {
	return newClient(baseURL, auth)
}

func newClient(baseURL string, auth Auth) *Client {
	return &Client{
		baseURL: baseURL,
		auth:    auth,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// BaseURL returns the endpoint this client targets.
func (c *Client) BaseURL() string { return c.baseURL }

// addAuth attaches the correct Authorization header based on auth type.
func (c *Client) addAuth(req *http.Request) {
	switch c.auth.Type {
	case AuthBearer:
		if c.auth.BearerToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.auth.BearerToken)
		}
	case AuthBasic:
		creds := base64.StdEncoding.EncodeToString(
			[]byte(c.auth.Username + ":" + c.auth.Password),
		)
		req.Header.Set("Authorization", "Basic "+creds)
	}
}

type QueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string   `json:"resultType"`
		Result     []Result `json:"result"`
	} `json:"data"`
}

// Result is a single time-series from an instant query.
type Result struct {
	Metric map[string]string `json:"metric"`
	Value  []interface{}     `json:"value"`
}

// RangeResult is a single time-series from a range query.
// Values is a list of [timestamp, value_string] pairs.
type RangeResult struct {
	Metric map[string]string `json:"metric"`
	Values [][]interface{}   `json:"values"`
}

type rangeQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string        `json:"resultType"`
		Result     []RangeResult `json:"result"`
	} `json:"data"`
}

func (c *Client) Query(ctx context.Context, query string) ([]Result, error) {
	endpoint := fmt.Sprintf(
		"%s/api/v1/query?query=%s",
		c.baseURL,
		url.QueryEscape(query),
	)

	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}

	c.addAuth(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus returned %d for %s", resp.StatusCode, endpoint)
	}

	var parsed QueryResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	if parsed.Status != "success" {
		return nil, fmt.Errorf("prometheus query failed: status=%s", parsed.Status)
	}

	return parsed.Data.Result, nil
}

// DetectEndpointInfo queries Prometheus once to derive the region and cloud
// provider for the cluster. Both come from kube_node_labels:
//   - region        ← label_topology_kubernetes_io_region
//   - cloudProvider ← inferred from provider_id prefix in kube_node_info
//                     aws:///...  → "aws"
//                     gce://...   → "gcp"
//                     azure:///...→ "azure"
//
// Returns empty strings when the labels are absent.
func (c *Client) DetectEndpointInfo(ctx context.Context) (region, cloudProvider string, err error) {
	// region from topology label
	nodeLabels, err := c.Query(ctx, `kube_node_labels`)
	if err != nil {
		return "", "", err
	}
	for _, r := range nodeLabels {
		if v := r.Metric["label_topology_kubernetes_io_region"]; v != "" {
			region = v
			break
		}
	}

	// cloud provider from provider_id prefix in kube_node_info
	nodeInfo, err := c.Query(ctx, `kube_node_info`)
	if err != nil {
		return region, "", err
	}
	for _, r := range nodeInfo {
		pid := r.Metric["provider_id"]
		switch {
		case len(pid) >= 4 && pid[:4] == "aws:":
			cloudProvider = "aws"
		case len(pid) >= 4 && pid[:4] == "gce:":
			cloudProvider = "gcp"
		case len(pid) >= 6 && pid[:6] == "azure:":
			cloudProvider = "azure"
		default:
			cloudProvider = "unknown"
		}
		if cloudProvider != "unknown" {
			break
		}
	}
	if cloudProvider == "" {
		cloudProvider = "unknown"
	}
	return region, cloudProvider, nil
}

// QueryRange issues a range query to /api/v1/query_range.
// start/end define the UTC window; step is the resolution (e.g. "5m", "1h").
// Returns one RangeResult per matching time-series.
func (c *Client) QueryRange(ctx context.Context, query string, start, end time.Time, step string) ([]RangeResult, error) {
	endpoint := fmt.Sprintf(
		"%s/api/v1/query_range?query=%s&start=%d&end=%d&step=%s",
		c.baseURL,
		url.QueryEscape(query),
		start.Unix(),
		end.Unix(),
		url.QueryEscape(step),
	)

	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}

	c.addAuth(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus returned %d for %s", resp.StatusCode, endpoint)
	}

	var parsed rangeQueryResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	if parsed.Status != "success" {
		return nil, fmt.Errorf("prometheus range query failed: status=%s", parsed.Status)
	}

	return parsed.Data.Result, nil
}
