// Package httpapi serves the local web app and its HTTP API.
package httpapi

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"postpock/internal/access"
	"postpock/internal/browser"
	"postpock/internal/events"
	"postpock/internal/host"
	"postpock/internal/models"
	"postpock/internal/search"
	"postpock/internal/tasks"
)

func Listen(port int, lan bool) (net.Listener, error) {
	ip := "127.0.0.1"
	if lan {
		ip = ""
	}
	last := min(port+9, 65535)
	var err error
	for n := port; n <= last; n++ {
		var ln net.Listener
		ln, err = net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(n)))
		if err == nil {
			return ln, nil
		}
	}
	return nil, fmt.Errorf("no available TCP port in %d–%d (%d attempts): %w", port, last, last-port+1, err)
}

type Options struct {
	Version, ProgramDir, ModelDir string
	Databases                     Databases
	Port                          int
	Access                        *access.Service
	Events                        *events.Bus
	Tasks                         *tasks.Scheduler
	Models                        *models.Manager
	Logger                        *slog.Logger
}

type API struct {
	Options
	vectors  search.Cache
	mux      http.ServeMux
	network  atomic.Pointer[network]
	webDir   string
	stopping chan struct{}
}

func New(opts Options) *API {
	a := &API{Options: opts, webDir: filepath.Join(opts.ProgramDir, "frontend"), stopping: make(chan struct{})}
	a.RefreshNetwork()
	a.mux.HandleFunc("GET /api/access", a.endpoint(a.getAccess))
	a.mux.HandleFunc("POST /api/session", a.endpoint(a.login))
	a.mux.HandleFunc("DELETE /api/session", a.endpoint(a.lock))
	a.mux.HandleFunc("PUT /api/access/password", a.endpoint(a.password))
	a.mux.HandleFunc("PUT /api/access/server", a.endpoint(a.toggle(a.Access.SetServer)))
	a.mux.HandleFunc("PUT /api/access/mcp", a.endpoint(a.toggle(a.Access.SetMCP)))
	a.mux.HandleFunc("POST /api/setup", a.endpoint(a.setup))
	a.mux.HandleFunc("GET /api/info", a.endpoint(a.info))
	a.mux.HandleFunc("GET /api/events", a.stream)
	a.mux.HandleFunc("GET /api/host/places", a.endpoint(places))
	a.mux.HandleFunc("GET /api/host/folders", a.endpoint(folders))
	a.mux.HandleFunc("POST /api/host/folders", a.endpoint(createFolder))
	a.databaseRoutes()
	a.storageRoutes()
	a.favoriteRoutes()
	a.mcpRoutes()
	a.connectionRoutes()
	a.syncRoutes()
	a.fileRoutes()
	a.mediaRoutes()
	a.mux.HandleFunc("POST /api/search", a.search(false))
	a.exportRoutes()
	a.taskRoutes()
	a.indexRoutes()
	a.gpuRoutes()
	a.snapshotRoutes()
	a.statsRoutes()
	a.mux.HandleFunc("/", a.static)
	return a
}

func (a *API) Server() *http.Server {
	s := &http.Server{
		Handler:           a,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       90 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.Logger.Handler(), slog.LevelError),
	}
	s.RegisterOnShutdown(sync.OnceFunc(func() { close(a.stopping) }))
	return s
}

type Address struct {
	host.Address
	URL string `json:"url"`
}

type network struct {
	allowed   map[string]bool
	ips       map[netip.Addr]bool
	addresses []Address
}

// RefreshNetwork publishes a complete snapshot so HTTP and the terminal agree
// on the addresses even when a device switches networks.
func (a *API) RefreshNetwork() {
	n := &network{allowed: map[string]bool{}, ips: map[netip.Addr]bool{}, addresses: []Address{}}
	port := strconv.Itoa(a.Port)
	allow := func(name string) {
		n.allowed[net.JoinHostPort(name, port)] = true
		if a.Port == 80 {
			n.allowed[strings.TrimSuffix(net.JoinHostPort(name, port), ":80")] = true
		}
	}
	allow("localhost")
	if name, err := os.Hostname(); err == nil {
		allow(strings.ToLower(name))
	} else {
		a.Logger.Warn("Cannot read hostname", "error", err)
	}
	ips, err := host.LocalIPs()
	if err != nil {
		a.Logger.Warn("Cannot read local IP addresses", "error", err)
	}
	for _, ip := range append(ips, netip.MustParseAddr("127.0.0.1"), netip.IPv6Loopback()) {
		allow(ip.String())
		n.ips[ip] = true
	}
	addresses, err := host.Addresses()
	if err != nil {
		a.Logger.Warn("Cannot list LAN addresses", "error", err)
	}
	for _, ad := range addresses {
		n.addresses = append(n.addresses, Address{ad, "http://" + net.JoinHostPort(ad.IP, port)})
	}
	old := a.network.Swap(n)
	if old != nil && !slices.Equal(old.addresses, n.addresses) {
		a.Events.Publish(events.Change{Topic: events.Access})
	}
}

func (a *API) Addresses() []Address {
	return slices.Clone(a.network.Load().addresses)
}

func (a *API) info(w http.ResponseWriter, r *http.Request) (any, error) {
	free, err := host.FreeSpace(a.ProgramDir)
	if err != nil {
		return nil, err
	}
	deps := filepath.Join(a.ProgramDir, "dependence")
	exists := func(name string) bool {
		info, err := os.Stat(filepath.Join(deps, name))
		return err == nil && info.Mode().IsRegular()
	}
	path, generation, problem := a.Databases.Status()
	var reason *string
	if problem != nil {
		reason = new(DatabaseReason(problem))
	}
	info := map[string]any{
		"version": a.Version, "port": a.Port,
		"programDir": a.ProgramDir, "databaseDir": path, "modelDir": a.ModelDir,
		"databaseGeneration": generation, "databaseProblem": reason,
		"freeBytes": free, "web": a.Web(),
		"dependencies": map[string]bool{
			"playwright":  browser.DriverInstalled(a.ProgramDir),
			"onnxRuntime": exists("onnxruntime.dll"),
			"ffmpeg":      exists("ffmpeg/ffmpeg.exe"), "ffprobe": exists("ffmpeg/ffprobe.exe"),
		},
	}
	if reason != nil && *reason == "databaseVersion" {
		info["databaseMessage"] = problem.Error()
	}
	return info, nil
}
