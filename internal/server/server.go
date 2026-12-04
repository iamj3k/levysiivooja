package server

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"spacesweeper/internal/apps"
	"spacesweeper/internal/launchers"
	"spacesweeper/internal/model"
	"spacesweeper/internal/scanner"
	"spacesweeper/internal/sysops"
)

//go:embed web/*
var webFS embed.FS

// Server manages scanning state, caches, SSE events, and HTTP API handlers.
type Server struct {
	demoMode     bool
	allowedHost  string
	onShutdown   func()
	autoExit     bool

	mu             sync.RWMutex
	scanResult     *scanner.ScanResult
	scanProgress   model.ScanProgress
	scanCancel     context.CancelFunc

	appsCache      []model.InstalledApp
	appsLoaded     bool
	appsLoading    bool

	launchersCache model.LauncherScanResult
	launchersReady bool
	launchersBusy  bool

	sseMu          sync.Mutex
	sseClients     map[chan []byte]struct{}
	hadClient      atomic.Bool
	activeClients  atomic.Int32
	shutdownTimer  *time.Timer
}

// New creates a configured Server instance.
func New(demoMode bool, autoExit bool, allowedHost string, onShutdown func()) *Server {
	s := &Server{
		demoMode:    demoMode,
		autoExit:    autoExit,
		allowedHost: allowedHost,
		onShutdown:  onShutdown,
		sseClients:  make(map[chan []byte]struct{}),
	}
	if demoMode {
		s.scanResult = demoScanResult(`C:\`)
		s.scanProgress = model.ScanProgress{
			Done:         true,
			RootPath:     `C:\`,
			FilesScanned: s.scanResult.Summary.FileCount,
			DirsScanned:  s.scanResult.Summary.DirCount,
			BytesScanned: s.scanResult.Summary.TotalBytes,
			ElapsedMs:    420,
		}
		s.appsCache = demoApps()
		s.appsLoaded = true
		s.launchersCache = demoLaunchers()
		s.launchersReady = true
	}
	return s
}

// Handler builds the HTTP router for API endpoints and embedded static assets.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/info", s.handleInfo)
	mux.HandleFunc("/api/drives", s.handleDrives)
	mux.HandleFunc("/api/scan", s.withPostGuard(s.handleStartScan))
	mux.HandleFunc("/api/scan/cancel", s.withPostGuard(s.handleCancelScan))
	mux.HandleFunc("/api/scan/status", s.handleScanStatus)
	mux.HandleFunc("/api/treemap", s.handleTreemap)
	mux.HandleFunc("/api/tree", s.handleTree)
	mux.HandleFunc("/api/largest-files", s.handleLargestFiles)
	mux.HandleFunc("/api/apps", s.handleApps)
	mux.HandleFunc("/api/launchers", s.handleLaunchers)
	mux.HandleFunc("/api/action/open", s.withPostGuard(s.handleOpen))
	mux.HandleFunc("/api/action/delete", s.withPostGuard(s.handleDelete))
	mux.HandleFunc("/api/action/uninstall", s.withPostGuard(s.handleUninstall))
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/shutdown", s.withPostGuard(s.handleShutdown))

	subFS, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(subFS))
	mux.Handle("/", fileServer)

	return mux
}

func (s *Server) withPostGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "vain POST sallittu")
			return
		}
		// Reject cross-origin POST requests from other websites
		if origin := r.Header.Get("Origin"); origin != "" && s.allowedHost != "" {
			expected := "http://" + s.allowedHost
			if origin != expected && origin != "http://localhost"+strings.TrimPrefix(s.allowedHost, "127.0.0.1") {
				writeError(w, http.StatusForbidden, "kielletty lähde (Origin)")
				return
			}
		}
		next(w, r)
	}
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":     "Levysiivooja",
		"version":  "1.0.0",
		"os":       runtime.GOOS,
		"arch":     runtime.GOARCH,
		"demoMode": s.demoMode,
	})
}

func (s *Server) handleDrives(w http.ResponseWriter, r *http.Request) {
	if s.demoMode {
		writeJSON(w, http.StatusOK, demoDrives())
		return
	}
	drives, err := sysops.ListDrives()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, drives)
}

func (s *Server) handleStartScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "virheellinen pyyntö")
		return
	}
	target := strings.TrimSpace(req.Path)
	if target == "" {
		writeError(w, http.StatusBadRequest, "polku puuttuu")
		return
	}

	if s.demoMode {
		res := demoScanResult(target)
		s.mu.Lock()
		s.scanResult = res
		s.scanProgress = model.ScanProgress{
			Done:         true,
			RootPath:     target,
			FilesScanned: res.Summary.FileCount,
			DirsScanned:  res.Summary.DirCount,
			BytesScanned: res.Summary.TotalBytes,
			ElapsedMs:    320,
		}
		s.mu.Unlock()
		s.broadcast("progress", s.scanProgress)
		writeJSON(w, http.StatusOK, map[string]any{"started": true, "path": target})
		return
	}

	s.mu.Lock()
	if s.scanCancel != nil {
		s.scanCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.scanCancel = cancel
	s.scanProgress = model.ScanProgress{
		Scanning: true,
		RootPath: target,
	}
	s.mu.Unlock()

	s.broadcast("progress", s.scanProgress)

	go func() {
		res, err := scanner.Scan(ctx, target, func(p model.ScanProgress) {
			s.mu.Lock()
			s.scanProgress = p
			s.mu.Unlock()
			s.broadcast("progress", p)
		})

		s.mu.Lock()
		if err != nil {
			s.scanProgress.Scanning = false
			s.scanProgress.Error = err.Error()
		} else {
			s.scanResult = res
		}
		finalProg := s.scanProgress
		s.mu.Unlock()

		s.broadcast("progress", finalProg)
	}()

	writeJSON(w, http.StatusOK, map[string]any{"started": true, "path": target})
}

func (s *Server) handleCancelScan(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.scanCancel != nil {
		s.scanCancel()
		s.scanCancel = nil
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"canceled": true})
}

func (s *Server) handleScanStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	prog := s.scanProgress
	var summary *model.ScanSummary
	if s.scanResult != nil {
		sm := s.scanResult.GetSummary()
		summary = &sm
	}
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"progress": prog,
		"summary":  summary,
	})
}

func (s *Server) handleTreemap(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	res := s.scanResult
	s.mu.RUnlock()
	if res == nil {
		writeJSON(w, http.StatusOK, map[string]any{"node": nil})
		return
	}
	path := r.URL.Query().Get("path")
	depth, _ := strconv.Atoi(r.URL.Query().Get("depth"))
	if depth <= 0 || depth > 4 {
		depth = 3
	}
	node := res.GetTreemap(path, depth, 48)
	writeJSON(w, http.StatusOK, map[string]any{"node": node})
}

func (s *Server) handleTree(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	res := s.scanResult
	s.mu.RUnlock()
	if res == nil {
		writeJSON(w, http.StatusOK, map[string]any{"node": nil, "children": []any{}})
		return
	}
	path := r.URL.Query().Get("path")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 250
	}
	node, children := res.GetChildren(path, limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"node":     node,
		"children": children,
	})
}

func (s *Server) handleLargestFiles(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	res := s.scanResult
	s.mu.RUnlock()
	if res == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	cat := r.URL.Query().Get("category")
	q := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	files := res.GetTopFiles(cat, q, limit)
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1"

	s.mu.RLock()
	if s.appsLoaded && !refresh {
		cached := s.appsCache
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}
	s.mu.RUnlock()

	if s.demoMode {
		s.mu.Lock()
		s.appsCache = demoApps()
		s.appsLoaded = true
		cached := s.appsCache
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	list, err := apps.ListInstalledApps(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.mu.Lock()
	s.appsCache = list
	s.appsLoaded = true
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleLaunchers(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1"

	s.mu.RLock()
	if s.launchersReady && !refresh {
		cached := s.launchersCache
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}
	s.mu.RUnlock()

	if s.demoMode {
		s.mu.Lock()
		s.launchersCache = demoLaunchers()
		s.launchersReady = true
		cached := s.launchersCache
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}

	drives, _ := sysops.ListDrives()
	roots := make([]string, 0, len(drives))
	for _, d := range drives {
		roots = append(roots, d.Path)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res := launchers.ScanAll(ctx, roots)

	s.mu.Lock()
	s.launchersCache = res
	s.launchersReady = true
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "virheellinen pyyntö")
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Demo-tila: Explorer avattaisiin polkuun " + req.Path})
		return
	}
	if err := sysops.OpenInExplorer(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path      string `json:"path"`
		Permanent bool   `json:"permanent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "virheellinen pyyntö")
		return
	}
	if err := sysops.ValidateDeletePath(req.Path); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}

	if !s.demoMode {
		var err error
		if req.Permanent {
			err = sysops.DeletePermanently(req.Path)
		} else {
			err = sysops.MoveToRecycleBin(req.Path)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	// Update in-memory scan tree & launcher cache immediately
	s.mu.Lock()
	if s.scanResult != nil {
		s.scanResult.RemovePath(req.Path)
	}
	if s.launchersReady {
		s.removeLauncherItemLocked(req.Path)
	}
	s.mu.Unlock()

	msg := "Siirretty roskakoriin"
	if req.Permanent {
		msg = "Poistettu pysyvästi"
	}
	if s.demoMode {
		msg = "Demo-tila: " + msg
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (s *Server) removeLauncherItemLocked(targetPath string) {
	lowerTarget := strings.ToLower(strings.TrimRight(targetPath, `\/`))
	filtered := make([]model.LauncherItem, 0, len(s.launchersCache.Items))
	sums := make(map[string]int64)
	var total, cleanable int64

	for _, it := range s.launchersCache.Items {
		lp := strings.ToLower(strings.TrimRight(it.Path, `\/`))
		if lp == lowerTarget {
			continue
		}
		filtered = append(filtered, it)
		total += it.SizeBytes
		sums[it.Launcher] += it.SizeBytes
		if it.SafeToClean {
			cleanable += it.SizeBytes
		}
	}
	s.launchersCache.Items = filtered
	s.launchersCache.TotalBytes = total
	s.launchersCache.Cleanable = cleanable
	s.launchersCache.LauncherSums = sums
}

func (s *Server) handleUninstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UninstallString string `json:"uninstallString"`
		Name            string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "virheellinen pyyntö")
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Demo-tila: poisto-ohjelma käynnistettäisiin kohteelle " + req.Name})
		return
	}
	if err := sysops.RunUninstaller(req.UninstallString); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Poisto-ohjelma käynnistetty"})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if s.onShutdown != nil {
		go func() {
			time.Sleep(200 * time.Millisecond)
			s.onShutdown()
		}()
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 32)
	s.sseMu.Lock()
	s.sseClients[ch] = struct{}{}
	if s.shutdownTimer != nil {
		s.shutdownTimer.Stop()
		s.shutdownTimer = nil
	}
	s.sseMu.Unlock()

	s.hadClient.Store(true)
	s.activeClients.Add(1)

	defer func() {
		s.sseMu.Lock()
		delete(s.sseClients, ch)
		remaining := s.activeClients.Add(-1)
		if s.autoExit && s.hadClient.Load() && remaining <= 0 && s.onShutdown != nil {
			s.shutdownTimer = time.AfterFunc(12*time.Second, func() {
				if s.activeClients.Load() <= 0 {
					s.onShutdown()
				}
			})
		}
		s.sseMu.Unlock()
	}()

	// Send initial current progress snapshot
	s.mu.RLock()
	prog := s.scanProgress
	s.mu.RUnlock()
	if payload, err := json.Marshal(prog); err == nil {
		fmt.Fprintf(w, "event: progress\ndata: %s\n\n", payload)
		flusher.Flush()
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			w.Write(msg)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) broadcast(eventName string, data any) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	frame := []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", eventName, payload))

	s.sseMu.Lock()
	defer s.sseMu.Unlock()
	for ch := range s.sseClients {
		select {
		case ch <- frame:
		default:
			// Drop frame for slow client
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
