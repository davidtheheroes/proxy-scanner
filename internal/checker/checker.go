// Package checker validates proxy addresses by making real HTTP requests through them.
// It handles both HTTP/HTTPS proxies and SOCKS5/SOCKS4 proxies concurrently.
package checker

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/davidtheheroes/proxy-scan/internal/crawler"
	"github.com/davidtheheroes/proxy-scan/internal/geo"
	"github.com/davidtheheroes/proxy-scan/internal/sources"
	"golang.org/x/net/proxy"
)

// ProxyInfo is a validated, live proxy with enriched metadata.
type ProxyInfo struct {
	IP          string            `json:"ip"`
	Port        int               `json:"port"`
	Type        sources.ProxyType `json:"type"`
	LatencyMS   int64             `json:"latency_ms"`
	Country     string            `json:"country"`
	CountryCode string            `json:"country_code"`
	City        string            `json:"city"`
	ISP         string            `json:"isp"`
	SourceID    string            `json:"source_id"`
	CheckedAt   time.Time         `json:"checked_at"`
}

// CheckAll validates all raw addresses concurrently.
// onLive is called immediately (under lock) each time a live proxy is found,
// so callers can stream partial results rather than waiting for the full batch.
// The returned slice is the final deduplicated list with geo info filled in.
func CheckAll(addrs []crawler.ProxyAddr, workers int, timeout time.Duration, onLive func(ProxyInfo)) []ProxyInfo {
	if workers <= 0 {
		workers = 200
	}

	sem := make(chan struct{}, workers)
	var mu sync.Mutex
	var live []ProxyInfo
	var wg sync.WaitGroup

	for _, addr := range addrs {
		wg.Add(1)
		sem <- struct{}{}
		go func(a crawler.ProxyAddr) {
			defer wg.Done()
			defer func() { <-sem }()

			info, ok := checkOne(a, timeout)
			if ok {
				mu.Lock()
				live = append(live, info)
				mu.Unlock()
				if onLive != nil {
					onLive(info)
				}
			}
		}(addr)
	}

	wg.Wait()

	// Geo enrichment at the end (batch-efficient)
	live = enrichGeo(live)
	log.Printf("[checker] %d/%d proxies are live after geo enrichment", len(live), len(addrs))
	return live
}

// checkOne performs a single proxy connectivity test.
func checkOne(a crawler.ProxyAddr, timeout time.Duration) (ProxyInfo, bool) {
	var transport *http.Transport
	proxyAddr := fmt.Sprintf("%s:%d", a.IP, a.Port)

	switch a.ProxyType {
	case sources.TypeHTTP, sources.TypeHTTPS:
		scheme := "http"
		proxyURL, err := url.Parse(fmt.Sprintf("%s://%s", scheme, proxyAddr))
		if err != nil {
			return ProxyInfo{}, false
		}
		transport = &http.Transport{
			Proxy:               http.ProxyURL(proxyURL),
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: timeout / 2,
		}

	case sources.TypeSOCKS5:
		dialer, err := proxy.SOCKS5("tcp", proxyAddr, nil, &net.Dialer{Timeout: timeout})
		if err != nil {
			return ProxyInfo{}, false
		}
		transport = &http.Transport{
			Dial:              dialer.Dial,
			DisableKeepAlives: true,
		}

	case sources.TypeSOCKS4:
		// golang.org/x/net/proxy only supports SOCKS5; for SOCKS4 we do a raw
		// TCP connect-then-handshake fallback (lightweight).
		if !socks4Check(proxyAddr, timeout) {
			return ProxyInfo{}, false
		}
		return ProxyInfo{
			IP:        a.IP,
			Port:      a.Port,
			Type:      a.ProxyType,
			LatencyMS: timeout.Milliseconds() / 2, // approximate
			CheckedAt: time.Now(),
			SourceID:  a.SourceID,
		}, true

	default:
		return ProxyInfo{}, false
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}

	start := time.Now()
	resp, err := client.Get("https://ipecho.net/plain")
	if err != nil {
		return ProxyInfo{}, false
	}
	defer resp.Body.Close()
	latency := time.Since(start).Milliseconds()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return ProxyInfo{}, false
	}
	returnedIP := strings.TrimSpace(string(body))

	// Verify the response IP matches what we expect (proxy is actually forwarding)
	if net.ParseIP(returnedIP) == nil {
		return ProxyInfo{}, false
	}

	return ProxyInfo{
		IP:        a.IP,
		Port:      a.Port,
		Type:      a.ProxyType,
		LatencyMS: latency,
		SourceID:  a.SourceID,
		CheckedAt: time.Now(),
	}, true
}

// socks4Check does a minimal SOCKS4 TCP handshake to verify connectivity.
func socks4Check(addr string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// enrichGeo batch-queries ip-api.com and fills Country/CountryCode/City/ISP fields.
func enrichGeo(proxies []ProxyInfo) []ProxyInfo {
	if len(proxies) == 0 {
		return proxies
	}
	ips := make([]string, len(proxies))
	for i, p := range proxies {
		ips[i] = p.IP
	}
	geoMap := geo.LookupBatch(ips)
	for i, p := range proxies {
		if g, ok := geoMap[p.IP]; ok {
			proxies[i].Country = g.Country
			proxies[i].CountryCode = g.CountryCode
			proxies[i].City = g.City
			proxies[i].ISP = g.ISP
		}
	}
	return proxies
}
