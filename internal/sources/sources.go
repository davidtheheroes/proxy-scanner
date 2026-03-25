// Package sources defines all proxy list sources to crawl.
package sources

// ParserType identifies how to extract proxy records from a response.
type ParserType string

const (
	ParserTxt     ParserType = "txt"     // one "ip:port" per line
	ParserAPI     ParserType = "api"     // already plain text from API (same as txt)
	ParserGeonode ParserType = "geonode" // paginated JSON from proxylist.geonode.com
)

// ProxyType is the proxy protocol.
type ProxyType string

const (
	TypeHTTP   ProxyType = "http"
	TypeHTTPS  ProxyType = "https"
	TypeSOCKS5 ProxyType = "socks5"
	TypeSOCKS4 ProxyType = "socks4"
)

// Source describes one upstream proxy list.
type Source struct {
	ID             string
	URL            string // used for txt/api parsers
	GeonodeBaseURL string // used only for ParserGeonode
	Parser         ParserType
	ProxyType      ProxyType // ignored for geonode (multi-protocol per entry)
}

// All returns the full list of sources.
func All() []Source {
	return []Source{
		// ── HTTP / HTTPS ──────────────────────────────────────────────
		{
			ID:        "proxyscrape-http",
			URL:       "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=http&timeout=10000&country=all&ssl=all&anonymity=all",
			Parser:    ParserAPI,
			ProxyType: TypeHTTP,
		},
		{
			ID:        "proxyscrape-https",
			URL:       "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=https&timeout=10000&country=all&ssl=all&anonymity=all",
			Parser:    ParserAPI,
			ProxyType: TypeHTTPS,
		},
		{
			ID:        "monosans-http",
			URL:       "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/http.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTP,
		},
		{
			ID:        "TheSpeedX-http",
			URL:       "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/http.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTP,
		},
		{
			ID:        "roosterkid-https",
			URL:       "https://raw.githubusercontent.com/roosterkid/openproxylist/main/HTTPS_RAW.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTPS,
		},
		{
			ID:        "jetkai-all",
			URL:       "https://raw.githubusercontent.com/jetkai/proxy-list/main/online-proxies/txt/proxies.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTP,
		},
		{
			ID:        "sunny9577-http",
			URL:       "https://raw.githubusercontent.com/sunny9577/proxy-scraper/master/proxies.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTP,
		},
		{
			ID:        "rdavydov-http",
			URL:       "https://raw.githubusercontent.com/rdavydov/proxy-list/main/proxies/http.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTP,
		},
		{
			ID:        "mmpx12-https",
			URL:       "https://raw.githubusercontent.com/mmpx12/proxy-list/master/https.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTPS,
		},
		{
			ID:        "hendrikbgr-http",
			URL:       "https://raw.githubusercontent.com/hendrikbgr/Free-Proxy-Repo/master/proxy_list.txt",
			Parser:    ParserTxt,
			ProxyType: TypeHTTP,
		},

		// ── SOCKS5 ────────────────────────────────────────────────────
		{
			ID:        "proxyscrape-socks5",
			URL:       "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks5&timeout=10000&country=all",
			Parser:    ParserAPI,
			ProxyType: TypeSOCKS5,
		},
		{
			ID:        "monosans-socks5",
			URL:       "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks5.txt",
			Parser:    ParserTxt,
			ProxyType: TypeSOCKS5,
		},
		{
			ID:        "TheSpeedX-socks5",
			URL:       "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks5.txt",
			Parser:    ParserTxt,
			ProxyType: TypeSOCKS5,
		},
		{
			ID:        "hookzof-socks5",
			URL:       "https://raw.githubusercontent.com/hookzof/socks5_list/master/proxy.txt",
			Parser:    ParserTxt,
			ProxyType: TypeSOCKS5,
		},
		{
			ID:        "mmpx12-socks5",
			URL:       "https://raw.githubusercontent.com/mmpx12/proxy-list/master/socks5.txt",
			Parser:    ParserTxt,
			ProxyType: TypeSOCKS5,
		},

		// ── SOCKS4 ────────────────────────────────────────────────────
		{
			ID:        "proxyscrape-socks4",
			URL:       "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks4&timeout=10000&country=all",
			Parser:    ParserAPI,
			ProxyType: TypeSOCKS4,
		},
		{
			ID:        "monosans-socks4",
			URL:       "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks4.txt",
			Parser:    ParserTxt,
			ProxyType: TypeSOCKS4,
		},
		{
			ID:        "TheSpeedX-socks4",
			URL:       "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks4.txt",
			Parser:    ParserTxt,
			ProxyType: TypeSOCKS4,
		},

		// ── Geonode (paginated JSON API, multi-protocol) ──────────────
		{
			ID:             "geonode-all",
			GeonodeBaseURL: "https://proxylist.geonode.com/api/proxy-list",
			Parser:         ParserGeonode,
		},
	}
}
