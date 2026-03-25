// Package geo looks up country information for a batch of IP addresses
// using the free ip-api.com batch endpoint (max 100 IPs per request).
// When ip-api.com rate-limits (HTTP 429), it retries via a random HTTP proxy
// supplied by the caller.
package geo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const batchEndpoint = "http://ip-api.com/batch?fields=status,country,countryCode,city,isp,query"

// GeoInfo is the geo data returned for one IP.
type GeoInfo struct {
	Query       string `json:"query"`
	Status      string `json:"status"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
}

// directClient is used for all normal requests.
var directClient = &http.Client{Timeout: 15 * time.Second}

// LookupBatch takes a list of IP strings (up to 100 per call) and returns a
// map from IP → GeoInfo. IPs that can't be resolved are omitted.
// proxyURLs is an optional list of "http://ip:port" proxies to try when the
// direct request gets rate-limited (HTTP 429).
// Chunks are fetched concurrently (max 3 at a time to respect ip-api limits).
func LookupBatch(ips []string, proxyURLs ...string) map[string]GeoInfo {
	const chunkSize = 100
	const maxConcurrent = 3 // ip-api free tier: ~45 req/min

	// Split into chunks.
	var chunks [][]string
	for i := 0; i < len(ips); i += chunkSize {
		end := i + chunkSize
		if end > len(ips) {
			end = len(ips)
		}
		chunks = append(chunks, ips[i:end])
	}

	type item struct {
		geos []GeoInfo
		err  error
	}

	sem := make(chan struct{}, maxConcurrent)
	results := make([]item, len(chunks))
	var wg sync.WaitGroup

	for i, chunk := range chunks {
		i, chunk := i, chunk
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}        // acquire
			defer func() { <-sem }() // release
			geos, err := fetchWithFallback(chunk, proxyURLs)
			results[i] = item{geos, err}
		}()
	}
	wg.Wait()

	result := make(map[string]GeoInfo)
	for _, r := range results {
		if r.err != nil {
			log.Printf("[geo] batch lookup error: %v", r.err)
			continue
		}
		for _, g := range r.geos {
			if g.Status == "success" {
				result[g.Query] = g
			}
		}
	}
	return result
}

// fetchWithFallback tries a direct request first; on 429 it rotates through
// proxyURLs until one succeeds (or all fail).
func fetchWithFallback(ips []string, proxyURLs []string) ([]GeoInfo, error) {
	// 1. Try direct
	geos, rateLimited, err := fetchBatch(directClient, ips)
	if err == nil {
		return geos, nil
	}
	if !rateLimited {
		return nil, err
	}
	log.Printf("[geo] rate-limited by ip-api.com — trying %d proxy(ies)", len(proxyURLs))

	// 2. Rotate through supplied proxies
	for i, pURL := range proxyURLs {
		pu, parseErr := url.Parse(pURL)
		if parseErr != nil {
			continue
		}
		proxyClient := &http.Client{
			Timeout: 20 * time.Second,
			Transport: &http.Transport{
				Proxy: http.ProxyURL(pu),
			},
		}
		geos, _, err = fetchBatch(proxyClient, ips)
		if err == nil {
			log.Printf("[geo] retry via proxy #%d succeeded", i+1)
			return geos, nil
		}
		log.Printf("[geo] proxy #%d failed: %v", i+1, err)
	}
	return nil, fmt.Errorf("all geo attempts failed (rate-limited + %d proxies tried)", len(proxyURLs))
}

// fetchBatch does one HTTP POST to ip-api.com using the given client.
// Returns (result, isRateLimited, error).
func fetchBatch(c *http.Client, ips []string) ([]GeoInfo, bool, error) {
	body, _ := json.Marshal(ips)
	resp, err := c.Post(batchEndpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("http post: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, true, fmt.Errorf("rate limited (429)")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	var out []GeoInfo
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		// ip-api sometimes responds with an error JSON object on rate-limit
		// without a 429 status — treat decode failure as rate-limited.
		return nil, true, fmt.Errorf("decode failed (possible rate-limit): %w", err)
	}
	return out, false, nil
}
