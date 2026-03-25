// Package api wires together the Gin HTTP router with all endpoints.
package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/davidtheheroes/proxy-scan/internal/sources"
	"github.com/davidtheheroes/proxy-scan/internal/store"
	"github.com/gin-gonic/gin"
)

// Server holds shared dependencies.
type Server struct {
	store     *store.Store
	refreshFn func() bool
}

// New creates a Gin engine with all routes registered.
func New(st *store.Store, refreshFn func() bool) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(loggerMiddleware())

	s := &Server{store: st, refreshFn: refreshFn}

	r.GET("/health", s.health)
	r.GET("/proxies", s.listProxies)
	r.POST("/refresh", s.triggerRefresh)
	r.GET("/stats", s.getStats)

	return r
}

// GET /health
func (s *Server) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// GET /proxies?country=VN&type=http&max_ms=2000&limit=100&format=txt
func (s *Server) listProxies(c *gin.Context) {
	country := strings.ToUpper(c.Query("country"))           // e.g. "VN"
	proxyType := sources.ProxyType(c.Query("type"))          // "http","https","socks5","socks4"
	maxMSStr := c.DefaultQuery("max_ms", "0")
	limitStr := c.DefaultQuery("limit", "0")
	format := c.DefaultQuery("format", "json")               // "json" | "txt"

	maxMS, _ := strconv.ParseInt(maxMSStr, 10, 64)
	limit, _ := strconv.Atoi(limitStr)

	proxies := s.store.Filter(country, proxyType, maxMS, limit)

	if format == "txt" {
		sb := &strings.Builder{}
		for _, p := range proxies {
			sb.WriteString(fmt.Sprintf("%s:%d\n", p.IP, p.Port))
		}
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(sb.String()))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"total":   len(proxies),
		"proxies": proxies,
	})
}

// POST /refresh — always 202; TryLock inside refresh() skips if already running.
func (s *Server) triggerRefresh(c *gin.Context) {
	go s.refreshFn()
	c.JSON(http.StatusAccepted, gin.H{"message": "refresh triggered (skipped if already running)"})
}

// GET /stats
func (s *Server) getStats(c *gin.Context) {
	c.JSON(http.StatusOK, s.store.GetStats())
}

// loggerMiddleware is a minimal request logger.
func loggerMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
	}
}
