// Package store provides in-memory storage for checked proxy results.
// Redis is used as primary storage when available; falls back to RAM.
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/davidtheheroes/proxy-scan/internal/checker"
	"github.com/davidtheheroes/proxy-scan/internal/sources"
	"github.com/redis/go-redis/v9"
)

const (
	redisKeyProxies = "proxy:live"
	redisKeyStats   = "proxy:stats"
)

// Stats holds crawl statistics.
type Stats struct {
	Total       int            `json:"total"`
	ByType      map[string]int `json:"by_type"`
	ByCountry   map[string]int `json:"by_country"`
	LastUpdated time.Time      `json:"last_updated"`
}

// Store is a thread-safe proxy store backed by Redis with in-memory fallback.
type Store struct {
	mu          sync.RWMutex
	proxies     []checker.ProxyInfo
	stats       Stats
	rdb         *redis.Client
	proxyTTL    time.Duration
	redisOK     bool
}

// New creates a Store.  If rdb is nil, only in-memory mode is used.
func New(rdb *redis.Client, proxyTTL time.Duration) *Store {
	s := &Store{
		rdb:      rdb,
		proxyTTL: proxyTTL,
	}
	if rdb != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := rdb.Ping(ctx).Err(); err != nil {
			log.Printf("[store] Redis not available (%v) — using in-memory fallback", err)
		} else {
			log.Printf("[store] Redis connected, loading cached proxies…")
			s.redisOK = true
			s.loadFromRedis()
		}
	}
	return s
}

// Update replaces the stored proxy list and persists to Redis if available.
func (s *Store) Update(proxies []checker.ProxyInfo) {
	stats := buildStats(proxies)

	s.mu.Lock()
	s.proxies = proxies
	s.stats = stats
	s.mu.Unlock()

	if s.redisOK {
		s.saveToRedis(proxies, stats)
	}
}

// Filter returns proxies matching the given criteria.
// country: ISO 2-letter code (empty = all)
// proxyType: "http","https","socks5","socks4" (empty = all)
// maxMS: max latency in ms (0 = no limit)
// limit: max results (0 = all)
func (s *Store) Filter(country string, proxyType sources.ProxyType, maxMS int64, limit int) []checker.ProxyInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []checker.ProxyInfo
	for _, p := range s.proxies {
		if country != "" && p.CountryCode != country {
			continue
		}
		if proxyType != "" && p.Type != proxyType {
			continue
		}
		if maxMS > 0 && p.LatencyMS > maxMS {
			continue
		}
		out = append(out, p)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// GetStats returns current statistics.
func (s *Store) GetStats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.stats
}

// LiveHTTPProxyURLs returns up to n live HTTP proxy addresses formatted as
// "http://ip:port". Used by the geo package to retry rate-limited requests.
func (s *Store) LiveHTTPProxyURLs(n int) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []string
	for _, p := range s.proxies {
		if p.Type != sources.TypeHTTP {
			continue
		}
		out = append(out, fmt.Sprintf("http://%s:%d", p.IP, p.Port))
		if len(out) >= n {
			break
		}
	}
	return out
}

// ── Redis helpers ─────────────────────────────────────────────────────────────

func (s *Store) saveToRedis(proxies []checker.ProxyInfo, stats Stats) {
	ctx := context.Background()

	data, err := json.Marshal(proxies)
	if err != nil {
		log.Printf("[store] marshal proxies: %v", err)
		return
	}
	if err := s.rdb.Set(ctx, redisKeyProxies, data, s.proxyTTL).Err(); err != nil {
		log.Printf("[store] redis set proxies: %v", err)
	}

	sd, _ := json.Marshal(stats)
	s.rdb.Set(ctx, redisKeyStats, sd, s.proxyTTL)
	log.Printf("[store] saved %d proxies to Redis (TTL %s)", len(proxies), s.proxyTTL)
}

func (s *Store) loadFromRedis() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	val, err := s.rdb.Get(ctx, redisKeyProxies).Bytes()
	if err != nil {
		if err != redis.Nil {
			log.Printf("[store] redis get proxies: %v", err)
		}
		return
	}

	var proxies []checker.ProxyInfo
	if err := json.Unmarshal(val, &proxies); err != nil {
		log.Printf("[store] unmarshal proxies from redis: %v", err)
		return
	}

	stats := buildStats(proxies)
	s.mu.Lock()
	s.proxies = proxies
	s.stats = stats
	s.mu.Unlock()
	log.Printf("[store] loaded %d proxies from Redis cache", len(proxies))
}

// ── Internal helpers ──────────────────────────────────────────────────────────

func buildStats(proxies []checker.ProxyInfo) Stats {
	byType := make(map[string]int)
	byCountry := make(map[string]int)
	for _, p := range proxies {
		byType[string(p.Type)]++
		cc := p.CountryCode
		if cc == "" {
			cc = "unknown"
		}
		byCountry[cc]++
	}
	return Stats{
		Total:       len(proxies),
		ByType:      byType,
		ByCountry:   byCountry,
		LastUpdated: time.Now(),
	}
}
