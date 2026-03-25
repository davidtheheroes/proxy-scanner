// Package crawler fetches raw proxy lists from all configured sources.
package crawler

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/davidtheheroes/proxy-scan/internal/sources"
)

// ProxyAddr is a raw, un-checked proxy address.
type ProxyAddr struct {
	IP        string
	Port      int
	ProxyType sources.ProxyType
	SourceID  string
}

var httpClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		DisableKeepAlives: true,
	},
}

// CrawlAll crawls every source concurrently and returns a deduplicated slice
// of proxy addresses.
func CrawlAll() []ProxyAddr {
	type result struct {
		id    string
		addrs []ProxyAddr
		err   error
	}

	srcs := sources.All()
	ch := make(chan result, len(srcs))

	for _, src := range srcs {
		src := src // capture
		go func() {
			var addrs []ProxyAddr
			var err error
			if src.Parser == sources.ParserGeonode {
				addrs, err = crawlGeonode(src)
			} else {
				addrs, err = crawlSource(src)
			}
			ch <- result{src.ID, addrs, err}
		}()
	}

	seen := make(map[string]struct{})
	var merged []ProxyAddr

	for range srcs {
		r := <-ch
		if r.err != nil {
			log.Printf("[crawler] %s FAILED: %v", r.id, r.err)
			continue
		}
		log.Printf("[crawler] %s OK — %d proxies", r.id, len(r.addrs))
		for _, a := range r.addrs {
			key := fmt.Sprintf("%s:%d:%s", a.IP, a.Port, a.ProxyType)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			merged = append(merged, a)
		}
	}

	log.Printf("[crawler] total unique proxies: %d", len(merged))
	return merged
}

func crawlSource(src sources.Source) ([]ProxyAddr, error) {
	req, err := http.NewRequest(http.MethodGet, src.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; proxy-scan/1.0)")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024)) // 10 MB cap
	if err != nil {
		return nil, err
	}

	switch src.Parser {
	case sources.ParserTxt, sources.ParserAPI:
		return parseTxt(string(body), src), nil
	case sources.ParserGeonode:
		// Geonode uses pagination — handled separately (body already read but unused).
		return nil, fmt.Errorf("geonode should use crawlGeonode, not crawlSource")
	default:
		return nil, fmt.Errorf("unknown parser type %q", src.Parser)
	}
}

// parseTxt handles plain-text lists: one "ip:port" per line.
func parseTxt(body string, src sources.Source) []ProxyAddr {
	var result []ProxyAddr
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Strip protocol prefixes like "socks5://ip:port"
		if idx := strings.Index(line, "://"); idx != -1 {
			line = line[idx+3:]
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		ip := strings.TrimSpace(parts[0])
		portStr := strings.TrimSpace(parts[1])
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			continue
		}
		if ip == "" {
			continue
		}
		result = append(result, ProxyAddr{
			IP:        ip,
			Port:      port,
			ProxyType: src.ProxyType,
			SourceID:  src.ID,
		})
	}
	return result
}

// geonodeResponse is the outermost JSON envelope returned by geonode.
type geonodeResponse struct {
	Data  []geonodeProxy `json:"data"`
	Total int            `json:"total"`
	Page  int            `json:"page"`
	Limit int            `json:"limit"`
}

// geonodeProxy is one entry in the geonode data array.
type geonodeProxy struct {
	IP        string   `json:"ip"`
	Port      string   `json:"port"`
	Protocols []string `json:"protocols"`
}

// crawlGeonode paginates through the geonode API (500 entries/page) and
// returns a ProxyAddr for each (ip, port, protocol) combination.
func crawlGeonode(src sources.Source) ([]ProxyAddr, error) {
	const pageSize = 500

	protoMap := map[string]sources.ProxyType{
		"http":   sources.TypeHTTP,
		"https":  sources.TypeHTTPS,
		"socks5": sources.TypeSOCKS5,
		"socks4": sources.TypeSOCKS4,
	}

	var result []ProxyAddr
	page := 1

	for {
		u, err := url.Parse(src.GeonodeBaseURL)
		if err != nil {
			return result, err
		}
		q := u.Query()
		q.Set("limit", strconv.Itoa(pageSize))
		q.Set("page", strconv.Itoa(page))
		q.Set("sort_by", "lastChecked")
		q.Set("sort_type", "desc")
		u.RawQuery = q.Encode()

		req, err := http.NewRequest(http.MethodGet, u.String(), nil)
		if err != nil {
			return result, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; proxy-scan/1.0)")

		resp, err := httpClient.Do(req)
		if err != nil {
			return result, fmt.Errorf("page %d: %w", page, err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
		resp.Body.Close()
		if err != nil {
			return result, fmt.Errorf("page %d read: %w", page, err)
		}

		var gr geonodeResponse
		if err := json.Unmarshal(body, &gr); err != nil {
			return result, fmt.Errorf("page %d parse: %w", page, err)
		}

		for _, p := range gr.Data {
			port, err := strconv.Atoi(p.Port)
			if err != nil || port < 1 || port > 65535 || p.IP == "" {
				continue
			}
			for _, proto := range p.Protocols {
				pt, ok := protoMap[strings.ToLower(proto)]
				if !ok {
					continue
				}
				result = append(result, ProxyAddr{
					IP:        p.IP,
					Port:      port,
					ProxyType: pt,
					SourceID:  src.ID,
				})
			}
		}

		// Stop when we've consumed all pages.
		fetched := (page-1)*pageSize + len(gr.Data)
		if fetched >= gr.Total || len(gr.Data) == 0 {
			break
		}
		page++
	}

	return result, nil
}

