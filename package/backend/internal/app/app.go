// Package app owns the lifetime of a PostPock process.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"postpock/internal/access"
	"postpock/internal/config"
	"postpock/internal/events"
	"postpock/internal/host"
	"postpock/internal/httpapi"
	"postpock/internal/logging"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/tui"
	"postpock/internal/workspace"
)

type App struct {
	log     *logging.Log
	access  *access.Service
	bus     events.Bus
	changed chan struct{}
	quit    chan struct{}

	mu           sync.RWMutex
	service      tui.Service
	api          *httpapi.API
	web          httpapi.Web
	library      tui.Library
	libraryPaths []string
	language     string
	platforms    []tui.Platform
}

var _ tui.App = (*App)(nil)

func Run(dir, version string, noTUI bool) (err error) {
	configStore, err := config.Open(dir)
	if err != nil {
		return err
	}
	cfg := configStore.Snapshot()
	a := &App{
		changed: make(chan struct{}, 1), quit: make(chan struct{}, 2),
		service: tui.Service{Version: version, Started: time.Now(), Phase: tui.Starting, Step: tui.StepLibrary},
	}
	var console io.Writer
	if noTUI || !host.IsTerminal(os.Stdin) || !host.IsTerminal(os.Stdout) {
		console = os.Stdout
	}
	a.log, err = logging.Open(filepath.Join(dir, "logs"), cfg.Log.Level, cfg.Log.KeepDays, console, a.notify)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			a.log.Logger().Error("PostPock stopped", "error", err)
		}
		err = errors.Join(err, a.log.Close())
	}()
	a.log.Logger().Info("Starting PostPock", "version", version, "no_tui", noTUI, "logMode", console != nil)
	refreshLibrary := make(chan struct{}, 1)
	refreshSize := make(chan struct{}, 1)
	checkRules := make(chan struct{}, 1)
	a.bus.OnChange(func(c events.Change) {
		switch c.Topic {
		case events.Library, events.Index, events.Models:
			if !c.Progress {
				wake(checkRules)
			}
		}
		switch c.Topic {
		case events.Library, events.Settings, events.Reset, events.Databases, events.Connections:
			if !c.Progress {
				wake(refreshLibrary)
			}
		default:
			a.notify()
		}
	})
	a.access, err = access.New(configStore, func() { a.bus.Publish(events.Change{Topic: events.Access}) })
	if err != nil {
		return err
	}
	defer a.access.Close()

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var terminal <-chan error
	if console == nil {
		done := make(chan error, 1)
		terminal = done
		go func() { done <- tui.Run(ctx, a) }()
		defer func() {
			stop()
			if terminal != nil {
				err = errors.Join(err, <-terminal)
			}
		}()
	}

	if err = store.CheckExtensions(); err != nil {
		return err
	}
	queue := tasks.New(cfg.Parallelism(), &a.bus, a.log.Logger().With("module", "tasks"))
	dbs := &databases{gate: workspace.NewGate(), config: configStore, bus: &a.bus, log: a.log.Logger().With("module", "workspace"), tasks: queue, programDir: dir}
	forced := false
	defer func() {
		// A forced process exit must not wait a second time or release
		// the directory lock from under a worker that is still committing.
		if forced {
			return
		}
		a.step(tui.StepEngines)
		err = errors.Join(err, dbs.close(func() { a.step(tui.StepClose) }))
	}()
	path, err := filepath.Abs(resolve(dir, cfg.Database.Path))
	if err != nil {
		return err
	}
	if openErr := dbs.start(ctx, path); openErr != nil {
		var owner *workspace.Owner
		if errors.As(openErr, &owner) && len(cfg.Database.Attachments) == 0 {
			a.log.Logger().Warn("PostPock is already running", "pid", owner.PID, "url", owner.Address)
			if owner.Address != "" && cfg.Server.OpenBrowser {
				return host.OpenBrowser(owner.Address)
			}
			return nil
		}
		a.log.Logger().Error("Cannot open library, select another directory", "error", openErr)
	}
	a.step(tui.StepModules)
	a.refreshLibrary(ctx, dbs)
	sizing, cancelSize := context.WithCancel(ctx)
	var sizes sync.WaitGroup
	sizes.Go(func() { a.measureSize(sizing, refreshSize) })
	defer func() { cancelSize(); sizes.Wait() }()
	a.step(tui.StepListen)
	ln, err := httpapi.Listen(cfg.Server.Port, cfg.Server.LAN)
	if err != nil {
		return err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err = dbs.listen(port); err != nil {
		ln.Close()
		return fmt.Errorf("publish local address: %w", err)
	}
	api := httpapi.New(httpapi.Options{
		Version: version, ProgramDir: dir, Port: port, Access: a.access, Events: &a.bus,
		Databases: dbs, ModelDir: resolve(dir, cfg.Models.Directory), Tasks: queue, Models: dbs.models,
		Logger: a.log.Logger().With("module", "httpapi"),
	})
	srv := api.Server()
	serving := make(chan error, 1)
	go func() { serving <- srv.Serve(ln) }()
	a.running(api, cfg.Server.Port)
	if console != nil {
		go a.readCommands(ctx, os.Stdin, console)
	}
	if cfg.Server.OpenBrowser && api.Web().Served {
		go a.OpenBrowser()
	}

	refresh := time.NewTicker(30 * time.Second)
	defer refresh.Stop()
	purge := time.NewTicker(5 * time.Second)
	defer purge.Stop()
	for {
		select {
		case <-purge.C:
			dbs.maintain(ctx)
			continue
		case <-checkRules:
			dbs.checkRules(ctx)
			continue
		case <-refreshLibrary:
			a.refreshLibrary(ctx, dbs)
			wake(refreshSize)
			continue
		case <-refresh.C:
			api.RefreshNetwork()
			a.refreshWeb()
			wake(refreshSize)
			continue
		case <-a.quit:
		case <-signals:
		case err = <-terminal:
			terminal = nil
		case err = <-serving:
			serving = nil
		}
		break
	}

	a.mu.Lock()
	a.service.Phase = tui.Stopping
	a.service.Step = tui.StepRequests
	a.mu.Unlock()
	a.notify()
	a.log.Logger().Info("Stopping PostPock")
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Shutdown(deadline) }()
	select {
	case shutdownErr := <-stopped:
		if shutdownErr != nil {
			a.log.Logger().Warn("Closing unfinished requests", "error", shutdownErr)
			err = errors.Join(err, srv.Close())
		}
	case <-a.quit:
		forced = true
		err = errors.Join(err, srv.Close())
	case <-signals:
		forced = true
		err = errors.Join(err, srv.Close())
	}
	if serving != nil {
		if serveErr := <-serving; !errors.Is(serveErr, http.ErrServerClosed) {
			err = errors.Join(err, serveErr)
		}
	}
	a.step(tui.StepTasks)
	drain, abort := context.WithTimeout(ctx, 10*time.Second)
	defer abort()
	if forced {
		abort()
	}
	go func() {
		select {
		case <-a.quit:
			abort()
		case <-signals:
			abort()
		case <-drain.Done():
		}
	}()
	if taskErr := queue.Shutdown(drain); taskErr != nil {
		forced = true
		a.log.Logger().Warn("Task shutdown interrupted", "error", taskErr)
	}
	return err
}

// wake asks the main loop for something. Requests that pile up before it gets
// to them count as one.
func wake(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func resolve(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

func (a *App) running(api *httpapi.API, wanted int) {
	a.mu.Lock()
	a.api = api
	a.service.Phase = tui.Running
	a.service.Port = api.Port
	a.service.URL = fmt.Sprintf("http://127.0.0.1:%d", api.Port)
	if wanted != api.Port {
		a.service.Wanted = wanted
	}
	url := a.service.URL
	a.mu.Unlock()
	if wanted != api.Port {
		a.log.Logger().Warn("Configured port unavailable", "wanted", wanted, "port", api.Port)
	}
	a.refreshWeb()
	a.log.Logger().Info("Listening", "url", url, "lan", a.access.State("").ServerActive)
	a.notify()
}

func (a *App) refreshWeb() {
	web := a.api.Web()
	a.mu.Lock()
	changed := a.web != web
	a.web = web
	a.mu.Unlock()
	if !changed {
		return
	}
	if web.Served {
		a.log.Logger().Info("Serving the web app")
	} else {
		a.log.Logger().Warn("API only", "reason", web.Reason, "detail", web.Detail)
	}
	a.notify()
}
