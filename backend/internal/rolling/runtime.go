// Package rolling provides opt-in overlap safeguards for a single-host rollout.
// The external deployment coordinator owns routing and predecessor retirement.
package rolling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Config struct {
	Enabled        bool
	Instance       string
	ActivationFile string
	ControlSocket  string
	OverlapOpen    int
	PeerOpen       int
	OtherOpen      int
}

type task struct {
	name    string
	start   func()
	started bool
}

type Runtime struct {
	cfg      Config
	mu       sync.Mutex
	startMu  sync.Mutex
	tasks    []*task
	active   bool
	stopping bool
	inflight atomic.Int64
}

var current = New(Config{})

func New(cfg Config) *Runtime { return &Runtime{cfg: cfg, active: !cfg.Enabled} }

// Configure must run once, before dependency construction or goroutine startup.
func Configure() error {
	cfg, err := ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	current = New(cfg)
	return nil
}

func ConfigFromEnv(get func(string) string) (Config, error) {
	var cfg Config
	mode := get("HONGAI_ROLLING_MODE")
	if mode == "" || mode == "0" {
		return cfg, nil
	}
	if mode != "1" {
		return cfg, errors.New("HONGAI_ROLLING_MODE must be 0 or 1")
	}
	cfg.Enabled = true
	cfg.Instance = get("HONGAI_ROLLING_INSTANCE")
	cfg.ActivationFile = get("HONGAI_ROLLING_ACTIVATION_FILE")
	cfg.ControlSocket = get("HONGAI_ROLLING_CONTROL_SOCKET")
	if cfg.Instance == "" || len(cfg.Instance) > 128 || strings.ContainsAny(cfg.Instance, "\r\n\t ") {
		return cfg, errors.New("rolling instance identifier is required")
	}
	for _, path := range []string{cfg.ActivationFile, cfg.ControlSocket} {
		if !filepath.IsAbs(path) || path == string(filepath.Separator) {
			return cfg, errors.New("rolling control paths must be absolute, private instance paths")
		}
	}
	if cfg.ActivationFile == cfg.ControlSocket {
		return cfg, errors.New("activation file and control socket must differ")
	}
	for key, dest := range map[string]*int{
		"HONGAI_ROLLING_MAX_OPEN": &cfg.OverlapOpen,
		"HONGAI_ROLLING_PEER_MAX_OPEN": &cfg.PeerOpen,
		"HONGAI_ROLLING_OTHER_CONNECTIONS": &cfg.OtherOpen,
	} {
		n, err := strconv.Atoi(get(key))
		if err != nil || n < 0 || n > 100000 {
			return cfg, fmt.Errorf("%s must be an explicit nonnegative connection budget", key)
		}
		*dest = n
	}
	if cfg.OverlapOpen < 1 || cfg.OtherOpen < 1 {
		return cfg, errors.New("rolling mode requires positive candidate and other-service budgets")
	}
	return cfg, nil
}

func Enabled() bool { return current.cfg.Enabled }

// StartBackground preserves ordinary startup unless rolling mode is enabled.
// During overlap it defers periodic jobs, not request-local queues/cache readers.
func StartBackground(name string, start func()) { current.Register(name, start) }

func (r *Runtime) Register(name string, start func()) {
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		return
	}
	t := &task{name: name, start: start}
	r.tasks = append(r.tasks, t)
	active := r.active
	r.mu.Unlock()
	if active {
		start()
		r.mu.Lock()
		t.started = true
		r.mu.Unlock()
	}
}

// StopActivation serializes against all deferred Start calls before cleanup.
func StopActivation() { current.StopActivation() }

func (r *Runtime) StopActivation() {
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.mu.Lock()
	r.stopping = true
	r.mu.Unlock()
}

// CleanupAllowed avoids Stop implementations waiting for a never-started job.
func CleanupAllowed(name string) bool { return current.CleanupAllowed(name) }

func (r *Runtime) CleanupAllowed(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.tasks {
		if t.name == name {
			return t.started
		}
	}
	return true // Request-local workers were never deferred.
}

type activation struct {
	Instance               string `json:"instance"`
	PreviousInstance       string `json:"previous_instance"`
	PreviousInstanceStopped bool   `json:"previous_instance_stopped"`
}

// ActivateFromFile accepts only the operator's per-instance retirement proof.
// The coordinator must write it AFTER the predecessor exits, not at route switch.
func (r *Runtime) ActivateFromFile() error {
	if !r.cfg.Enabled {
		return nil
	}
	info, err := os.Lstat(r.cfg.ActivationFile)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > 4096 {
		return errors.New("activation proof must be a small, non-writable-by-others regular file")
	}
	raw, err := os.ReadFile(r.cfg.ActivationFile)
	if err != nil {
		return err
	}
	var proof activation
	if err := json.Unmarshal(raw, &proof); err != nil {
		return err
	}
	if proof.Instance != r.cfg.Instance || !proof.PreviousInstanceStopped || proof.PreviousInstance == "" || proof.PreviousInstance == proof.Instance {
		return errors.New("activation proof does not retire this instance's predecessor")
	}
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		return errors.New("instance is shutting down")
	}
	if r.active {
		r.mu.Unlock()
		return nil
	}
	tasks := append([]*task(nil), r.tasks...)
	r.mu.Unlock()
	for _, t := range tasks {
		t.start()
		r.mu.Lock()
		t.started = true
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.active = true
	r.mu.Unlock()
	return nil
}

func PoolLimits(open, idle int) (int, int) { return current.PoolLimits(open, idle) }

func (r *Runtime) PoolLimits(open, idle int) (int, int) {
	if !r.cfg.Enabled {
		return open, idle
	}
	r.mu.Lock()
	active := r.active
	r.mu.Unlock()
	if !active && (open <= 0 || open > r.cfg.OverlapOpen) {
		open = r.cfg.OverlapOpen
	}
	if open > 0 && idle > open {
		idle = open
	}
	return open, idle
}

func ValidateBudget(maxConnections, reserved, configuredOpen int) error {
	return current.ValidateBudget(maxConnections, reserved, configuredOpen)
}

func (r *Runtime) ValidateBudget(maxConnections, reserved, configuredOpen int) error {
	if !r.cfg.Enabled {
		return nil
	}
	usable := maxConnections - reserved
	if configuredOpen < 1 || usable < 1 {
		return errors.New("rolling mode requires a finite application pool and database capacity")
	}
	if r.cfg.PeerOpen+r.cfg.OverlapOpen+r.cfg.OtherOpen > usable {
		return fmt.Errorf("rolling overlap connection budget exceeds available PostgreSQL capacity (%d)", usable)
	}
	if configuredOpen+r.cfg.OtherOpen > usable {
		return errors.New("post-handoff application pool exceeds PostgreSQL capacity")
	}
	return nil
}

func TrackHTTP(next http.Handler) http.Handler { return current.TrackHTTP(next) }

// WaitForRequests includes handlers serving hijacked WebSockets, which
// net/http.Server.Shutdown does not itself wait for.
func WaitForRequests(ctx context.Context) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for current.inflight.Load() != 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

func (r *Runtime) TrackHTTP(next http.Handler) http.Handler {
	if !r.cfg.Enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.inflight.Add(1)
		defer r.inflight.Add(-1)
		// Keep the original writer: Flusher/Hijacker and streaming stay intact.
		next.ServeHTTP(w, req)
	})
}

// StartControl exposes read-only status over a private Unix socket, never HTTP ingress.
// No remove-on-start: an occupied path is an error, not permission to unlink another instance.
func StartControl(ctx context.Context, extra func() any) (func(), error) {
	return current.StartControl(ctx, extra)
}

func (r *Runtime) StartControl(ctx context.Context, extra func() any) (func(), error) {
	if !r.cfg.Enabled {
		return func() {}, nil
	}
	l, err := net.Listen("unix", r.cfg.ControlSocket)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(r.cfg.ControlSocket, 0600); err != nil {
		l.Close()
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		r.mu.Lock()
		active, stopping := r.active, r.stopping
		pending := 0
		for _, t := range r.tasks {
			if !t.started {
				pending++
			}
		}
		r.mu.Unlock()
		var usage any
		if extra != nil {
			usage = extra()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"instance": r.cfg.Instance, "background_active": active,
			"stopping": stopping, "pending_background_jobs": pending, "active_requests": r.inflight.Load(), "usage": usage})
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 10 * time.Second}
	go server.Serve(l)
	watchCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			_ = r.ActivateFromFile() // Missing/invalid proof keeps standby; never fail open.
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		wg.Wait()
		r.StopActivation()
		_ = server.Close()
	}, nil
}
