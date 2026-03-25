package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/davidtheheroes/proxy-scan/config"
	"github.com/davidtheheroes/proxy-scan/internal/api"
	"github.com/davidtheheroes/proxy-scan/internal/checker"
	"github.com/davidtheheroes/proxy-scan/internal/crawler"
	"github.com/davidtheheroes/proxy-scan/internal/geo"
	"github.com/davidtheheroes/proxy-scan/internal/store"
	"github.com/redis/go-redis/v9"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	cfg := config.Load()

	// ── Redis (optional) ──────────────────────────────────────────────
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})

	// ── Store ─────────────────────────────────────────────────────────
	st := store.New(rdb, cfg.ProxyTTL)

	// ── Refresh guard (only one cycle at a time) ───────────────────────
	var refreshing sync.Mutex

	// ── Refresh function ──────────────────────────────────────────────
	refresh := func() bool {
		if !refreshing.TryLock() {
			log.Println("[main] refresh already running — skipping")
			return false
		}
		defer refreshing.Unlock()

		log.Println("[main] starting crawl+check cycle…")
		addrs := crawler.CrawlAll()
		if len(addrs) == 0 {
			log.Println("[main] no proxies crawled, skipping update")
			return true
		}

		// geoCh receives batches of live proxies for enrichment.
		// A dedicated goroutine drains it, calls ip-api, then updates store.
		const geoBatch = 100
		geoCh := make(chan []checker.ProxyInfo, 32)

		var storeMu sync.Mutex
		var enriched []checker.ProxyInfo

		// geoWorkers drain geoCh concurrently.
		// 4 workers x 3 chunks each = up to 12 concurrent ip-api requests.
		const geoWorkers = 4
		var geoWg sync.WaitGroup
		for range geoWorkers {
			geoWg.Add(1)
			go func() {
				defer geoWg.Done()
				for batch := range geoCh {
					ips := make([]string, len(batch))
					for i, p := range batch {
						ips[i] = p.IP
					}
					proxyURLs := st.LiveHTTPProxyURLs(5)
					geoMap := geo.LookupBatch(ips, proxyURLs...)
					for i := range batch {
						if g, ok := geoMap[batch[i].IP]; ok {
							batch[i].Country = g.Country
							batch[i].CountryCode = g.CountryCode
							batch[i].City = g.City
							batch[i].ISP = g.ISP
						}
					}
					storeMu.Lock()
					enriched = append(enriched, batch...)
					snapshot := make([]checker.ProxyInfo, len(enriched))
					copy(snapshot, enriched)
					storeMu.Unlock()
					st.Update(snapshot)
					log.Printf("[main] geo batch done - %d enriched, %d total in store", len(batch), len(snapshot))
				}
			}()
		}

		// onLive accumulates live proxies and sends batches to geoWorker.
		var pending []checker.ProxyInfo
		var pendingMu sync.Mutex
		onLive := func(p checker.ProxyInfo) {
			pendingMu.Lock()
			pending = append(pending, p)
			if len(pending) >= geoBatch {
				batch := pending
				pending = nil
				pendingMu.Unlock()
				geoCh <- batch
				return
			}
			pendingMu.Unlock()
		}

		live := checker.CheckAll(addrs, cfg.CheckWorkers, cfg.CheckTimeout, onLive)

		// Flush remaining pending (< geoBatch) and signal geoWorker to finish.
		pendingMu.Lock()
		if len(pending) > 0 {
			geoCh <- pending
			pending = nil
		}
		pendingMu.Unlock()
		close(geoCh)
		geoWg.Wait()

		// Final authoritative update (fully geo-enriched from checker).
		st.Update(live)
		log.Printf("[main] refresh done — %d live proxies", len(live))
		return true
	}

	// triggerRefresh wraps refresh for use in HTTP handler and scheduler.
	// Returns false (409) if a cycle is already in progress.
	triggerRefresh := func() bool { return refresh() }

	// ── Initial crawl at startup ──────────────────────────────────────
	go refresh()

	// ── Auto-refresh scheduler ────────────────────────────────────────
	// Sleep AFTER each cycle finishes — no overlap even if a cycle takes
	// longer than the interval.
	go func() {
		for {
			time.Sleep(cfg.RefreshInterval)
			refresh()
		}
	}()

	// ── HTTP server ───────────────────────────────────────────────────
	router := api.New(st, triggerRefresh)
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("[main] server listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[main] listen: %v", err)
		}
	}()

	// ── Graceful shutdown ─────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("[main] shutting down…")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("[main] shutdown error: %v", err)
	}
	log.Println("[main] bye")
}
