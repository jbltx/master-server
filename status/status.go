// Package status serves a small read-only HTTP status page for the master
// server: its counters and the list of registered game servers, as HTML and
// as JSON.
package status

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/jbltx/master-server/server"
	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/valve"
)

// Config configures a status Server.
type Config struct {
	Version    string              // shown on the page
	Store      store.Store         // read with ListServers only; never written, never closed
	Stats      func() server.Stats // usually (*server.Server).Stats; nil shows zero counters
	MaxServers int                 // most servers listed; <= 0 means DefaultMaxServers
	Logger     *slog.Logger        // nil means slog.Default()
}

// DefaultMaxServers is the number of servers listed when Config.MaxServers is not positive.
const DefaultMaxServers = 1000

const (
	defaultPageSize = 250
	storeTimeout    = 5 * time.Second
	shutdownGrace   = 5 * time.Second
)

var securityHeaders = map[string]string{
	"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'",
	"X-Content-Type-Options":  "nosniff",
	"Referrer-Policy":         "no-referrer",
	"Cache-Control":           "no-store",
}

// Server serves the status page.
type Server struct {
	version    string
	st         store.Store
	stats      func() server.Stats
	maxServers int
	log        *slog.Logger
	now        func() time.Time
	started    time.Time
	pageSize   int
}

// New returns a Server for cfg. The start time shown on the page is the time New is called.
func New(cfg Config) *Server {
	s := &Server{
		version:    cfg.Version,
		st:         cfg.Store,
		stats:      cfg.Stats,
		maxServers: cfg.MaxServers,
		log:        cfg.Logger,
		now:        time.Now,
		pageSize:   defaultPageSize,
	}
	if s.maxServers <= 0 {
		s.maxServers = DefaultMaxServers
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	s.started = s.now()
	return s
}

// Handler returns the HTTP handler, for tests and embedding.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.serveHTML)
	mux.HandleFunc("/api/status", s.serveJSON)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range securityHeaders {
			w.Header().Set(k, v)
		}
		if r.URL.Path != "/" && r.URL.Path != "/api/status" {
			plain(w, http.StatusNotFound, "404 page not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			plain(w, http.StatusMethodNotAllowed, "405 method not allowed")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func plain(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(msg + "\n"))
}

// ListenAndServe serves on addr (for example "127.0.0.1:3000") until ctx is
// done, then shuts down gracefully. It returns nil when stopped by ctx. An
// IPv4 host listens on IPv4 only and an IPv6 host on IPv6 only, so
// "0.0.0.0:3000" does not also accept IPv6 connections.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	ln, err := net.Listen(listenNetwork(addr), addr)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
	}
	s.log.Info("status page listening", slog.String("addr", ln.Addr().String()))
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil {
		_ = hs.Close()
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Snapshot types, decoupled from server.Stats and valve.ServerInfo so the
// JSON shape stays stable.

type statsJSON struct {
	Received      uint64 `json:"received"`
	RateLimited   uint64 `json:"rate_limited"`
	GlobalLimited uint64 `json:"global_limited"`
	QueueFull     uint64 `json:"queue_full"`
	NotIPv4       uint64 `json:"not_ipv4"`
	Malformed     uint64 `json:"malformed"`
	StoreErrors   uint64 `json:"store_errors"`
	ListRequests  uint64 `json:"list_requests"`
	Challenges    uint64 `json:"challenges"`
	Registrations uint64 `json:"registrations"`
	Refreshes     uint64 `json:"refreshes"`
	BadChallenges uint64 `json:"bad_challenges"`
	Quits         uint64 `json:"quits"`
	Replies       uint64 `json:"replies"`
}

type serverJSON struct {
	Endpoint      string `json:"endpoint"`
	Name          string `json:"name"`
	GameDir       string `json:"gamedir"`
	Map           string `json:"map"`
	Players       int32  `json:"players"`
	Max           int32  `json:"max"`
	Bots          int32  `json:"bots"`
	Type          string `json:"type"`
	OS            string `json:"os"`
	Secure        bool   `json:"secure"`
	Password      bool   `json:"password"`
	Region        uint8  `json:"region"`
	Version       string `json:"version"`
	Product       string `json:"product"`
	Tags          string `json:"tags"`
	AppID         int32  `json:"app_id"`
	LastHeartbeat string `json:"last_heartbeat"`
}

type serversJSON struct {
	Count     int          `json:"count"`
	Truncated bool         `json:"truncated"`
	List      []serverJSON `json:"list"`
}

type statusJSON struct {
	Version       string      `json:"version"`
	StartedAt     string      `json:"started_at"`
	UptimeSeconds int64       `json:"uptime_seconds"`
	Stats         statsJSON   `json:"stats"`
	Servers       serversJSON `json:"servers"`
}

type counter struct {
	Label string
	Value uint64
}

// counters lists the stats in display order for the HTML page.
func (st statsJSON) counters() []counter {
	return []counter{
		{"Datagrams received", st.Received},
		{"Rate limited (per address)", st.RateLimited},
		{"Rate limited (global)", st.GlobalLimited},
		{"Dropped, queue full", st.QueueFull},
		{"Dropped, not IPv4", st.NotIPv4},
		{"Malformed", st.Malformed},
		{"Store errors", st.StoreErrors},
		{"List requests", st.ListRequests},
		{"Challenges issued", st.Challenges},
		{"Registrations", st.Registrations},
		{"Refreshes", st.Refreshes},
		{"Bad challenges", st.BadChallenges},
		{"Quits", st.Quits},
		{"Datagrams sent", st.Replies},
	}
}

func toStatsJSON(st server.Stats) statsJSON {
	return statsJSON{
		Received:      st.Received,
		RateLimited:   st.RateLimited,
		GlobalLimited: st.GlobalLimited,
		QueueFull:     st.QueueFull,
		NotIPv4:       st.NotIPv4,
		Malformed:     st.Malformed,
		StoreErrors:   st.StoreErrors,
		ListRequests:  st.ListRequests,
		Challenges:    st.Challenges,
		Registrations: st.Registrations,
		Refreshes:     st.Refreshes,
		BadChallenges: st.BadChallenges,
		Quits:         st.Quits,
		Replies:       st.Replies,
	}
}

func toServerJSON(sv store.Server) serverJSON {
	i := sv.Info
	return serverJSON{
		Endpoint:      sv.Endpoint.String(),
		Name:          i.Name,
		GameDir:       i.GameDir,
		Map:           i.Map,
		Players:       i.Players,
		Max:           i.Max,
		Bots:          i.Bots,
		Type:          i.Type,
		OS:            string(i.OS),
		Secure:        i.Secure,
		Password:      i.Password,
		Region:        uint8(i.Region),
		Version:       i.Version,
		Product:       i.Product,
		Tags:          i.Tags,
		AppID:         i.AppID,
		LastHeartbeat: sv.LastHeartbeat.UTC().Format(time.RFC3339),
	}
}

// snapshot reads the stats and up to maxServers servers from the store.
func (s *Server) snapshot(ctx context.Context) (statusJSON, error) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	list := make([]serverJSON, 0)
	truncated := false
	var after valve.Endpoint
	for {
		want := s.maxServers + 1 - len(list) // one extra to detect truncation
		limit := min(want, s.pageSize)
		page, err := s.st.ListServers(ctx, after, limit, nil)
		if err != nil {
			return statusJSON{}, err
		}
		for _, sv := range page {
			if len(list) == s.maxServers {
				truncated = true
				break
			}
			list = append(list, toServerJSON(sv))
		}
		if truncated || len(page) < limit {
			break
		}
		after = page[len(page)-1].Endpoint
	}
	var st server.Stats
	if s.stats != nil {
		st = s.stats()
	}
	now := s.now()
	return statusJSON{
		Version:       s.version,
		StartedAt:     s.started.UTC().Format(time.RFC3339),
		UptimeSeconds: int64(now.Sub(s.started) / time.Second),
		Stats:         toStatsJSON(st),
		Servers:       serversJSON{Count: len(list), Truncated: truncated, List: list},
	}, nil
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("status: read store", slog.String("path", r.URL.Path), slog.Any("err", err))
	plain(w, http.StatusInternalServerError, "500 internal server error")
}

func (s *Server) serveJSON(w http.ResponseWriter, r *http.Request) {
	snap, err := s.snapshot(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	body, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(append(body, '\n'))
}

type pageData struct {
	statusJSON
	Uptime   string
	Counters []counter
}

func (s *Server) serveHTML(w http.ResponseWriter, r *http.Request) {
	snap, err := s.snapshot(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var buf bytes.Buffer
	data := pageData{
		statusJSON: snap,
		Uptime:     (time.Duration(snap.UptimeSeconds) * time.Second).String(),
		Counters:   snap.Stats.counters(),
	}
	if err := page.Execute(&buf, data); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(buf.Bytes())
}

var page = template.Must(template.New("page").Parse(pageHTML))

const pageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Master server status</title>
<style>
body { font-family: system-ui, sans-serif; margin: 1rem; color: #111; background: #fff; }
h1 { font-size: 1.3rem; margin: 0 0 .25rem; }
h2 { font-size: 1.1rem; margin: 1.5rem 0 .5rem; }
p { margin: .25rem 0; }
dl { display: grid; grid-template-columns: max-content auto; gap: .2rem 1rem; margin: 0; }
dt { color: #444; }
dd { margin: 0; font-variant-numeric: tabular-nums; }
.wrap { overflow-x: auto; }
table { border-collapse: collapse; font-size: .9rem; }
th, td { text-align: left; padding: .25rem .5rem; border-bottom: 1px solid #ddd; white-space: nowrap; }
th { background: #f3f3f3; }
</style>
</head>
<body>
<h1>Master server status</h1>
<p>Version {{.Version}}</p>
<p>Started {{.StartedAt}}, up {{.Uptime}}</p>
<h2>Counters</h2>
<dl>
{{range .Counters}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>
{{end}}</dl>
<h2>Servers ({{.Servers.Count}}{{if .Servers.Truncated}}, list truncated{{end}})</h2>
{{if .Servers.List}}<div class="wrap">
<table>
<thead><tr><th>Endpoint</th><th>Name</th><th>Game</th><th>Map</th><th>Players</th><th>Bots</th><th>Type</th><th>OS</th><th>Secure</th><th>Password</th><th>Region</th><th>Version</th><th>Tags</th><th>Last heartbeat</th></tr></thead>
<tbody>
{{range .Servers.List}}<tr><td>{{.Endpoint}}</td><td>{{.Name}}</td><td>{{.GameDir}}</td><td>{{.Map}}</td><td>{{.Players}}/{{.Max}}</td><td>{{.Bots}}</td><td>{{.Type}}</td><td>{{.OS}}</td><td>{{if .Secure}}yes{{else}}no{{end}}</td><td>{{if .Password}}yes{{else}}no{{end}}</td><td>{{.Region}}</td><td>{{.Version}}</td><td>{{.Tags}}</td><td>{{.LastHeartbeat}}</td></tr>
{{end}}</tbody>
</table>
</div>{{else}}<p>No servers registered.</p>{{end}}
</body>
</html>
`

// listenNetwork returns "tcp4" for an IPv4 host in addr, "tcp6" for an IPv6
// host and "tcp" when the host is not an IP address literal.
func listenNetwork(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return "tcp"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return "tcp"
	}
	if ip.Unmap().Is4() {
		return "tcp4"
	}
	return "tcp6"
}
