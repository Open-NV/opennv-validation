package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/execution"
	"github.com/open-nv/opennv-validation/backend/internal/inventory"
	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/repository"
	"github.com/open-nv/opennv-validation/backend/internal/selector"
	"github.com/open-nv/opennv-validation/backend/internal/service"
	"github.com/open-nv/opennv-validation/backend/internal/store"
)

type Server struct {
	Service       *service.Service
	Catalog       map[string][]string
	Version       string
	AllowedOrigin string
	Web           http.Handler
	Inventory     *inventory.Service
	Repositories  *repository.Service
	DemoMode      bool
	ViewerToken   string
	OperatorToken string
	AdminToken    string
	catalogMu     sync.RWMutex
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)
	mux.HandleFunc("GET /metrics", s.metrics)
	mux.HandleFunc("GET /v1/dashboard", s.dashboard)
	mux.HandleFunc("GET /v1/platforms", s.platforms)
	mux.HandleFunc("GET /v1/devices", s.devices)
	mux.HandleFunc("POST /v1/devices/preview", s.preview)
	mux.HandleFunc("GET /v1/inventory-snapshots", s.snapshots)
	mux.HandleFunc("GET /v1/inventory-sources", s.inventorySources)
	mux.HandleFunc("POST /v1/inventory-sources", s.createInventorySource)
	mux.HandleFunc("POST /v1/inventory-sources/{sourceID}/sync", s.syncInventorySource)
	mux.HandleFunc("GET /v1/commands", s.commands)
	mux.HandleFunc("GET /v1/validation-suites", s.suites)
	mux.HandleFunc("GET /v1/runs", s.runs)
	mux.HandleFunc("POST /v1/runs", s.createRun)
	mux.HandleFunc("GET /v1/runs/{runID}", s.run)
	mux.HandleFunc("GET /v1/runs/{runID}/results", s.results)
	mux.HandleFunc("GET /v1/runs/{runID}/events", s.events)
	mux.HandleFunc("POST /v1/runs/{runID}/cancel", s.cancelRun)
	mux.HandleFunc("GET /v1/repositories", s.repositories)
	mux.HandleFunc("POST /v1/repositories", s.createRepository)
	mux.HandleFunc("POST /v1/repositories/{repoID}/sync", s.syncRepository)
	mux.HandleFunc("GET /v1/emulator/definitions", s.emulatorDefinitions)
	mux.HandleFunc("POST /v1/emulator/render", s.renderEmulator)
	if s.Web != nil {
		mux.Handle("/", s.Web)
	}
	return s.middleware(mux)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := s.AllowedOrigin
		if origin == "" {
			origin = "*"
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; script-src 'self'; connect-src 'self' http://localhost:* https:")
		w.Header().Set("X-OpenNV-Version", s.Version)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/") && !s.authorized(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

const (
	roleViewer = iota + 1
	roleOperator
	roleAdmin
)

// authorized applies a deliberately small RBAC model at the HTTP boundary.
// Public demo mode permits read-only access and emulated operator actions, but
// never inventory-source or repository administration. Production mode fails
// closed unless a configured bearer token has the required role.
func (s *Server) authorized(w http.ResponseWriter, r *http.Request) bool {
	required := roleViewer
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		required = roleOperator
	}
	if r.Method != http.MethodGet && (strings.HasPrefix(r.URL.Path, "/v1/inventory-sources") || strings.HasPrefix(r.URL.Path, "/v1/repositories")) {
		required = roleAdmin
	}
	if s.DemoMode {
		if required == roleAdmin {
			problem(w, http.StatusForbidden, "demo_admin_disabled", "administrative integrations are disabled in public demo mode")
			return false
		}
		return true
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(token) == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="OpenNV"`)
		problem(w, http.StatusUnauthorized, "authentication_required", "a bearer token is required")
		return false
	}
	granted := 0
	for _, candidate := range []struct {
		value string
		role  int
	}{{s.ViewerToken, roleViewer}, {s.OperatorToken, roleOperator}, {s.AdminToken, roleAdmin}} {
		if candidate.value != "" && len(token) == len(candidate.value) && subtle.ConstantTimeCompare([]byte(token), []byte(candidate.value)) == 1 && candidate.role > granted {
			granted = candidate.role
		}
	}
	if granted == 0 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="OpenNV", error="invalid_token"`)
		problem(w, http.StatusUnauthorized, "invalid_token", "the bearer token is invalid")
		return false
	}
	if granted < required {
		problem(w, http.StatusForbidden, "insufficient_role", "the bearer token does not have the required role")
		return false
	}
	return true
}
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{"status": "ok", "service": "opennv-validation", "version": s.Version, "demoMode": s.DemoMode, "time": time.Now().UTC()})
}
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Service.Store.ListDevices(r.Context()); err != nil {
		problem(w, http.StatusServiceUnavailable, "not_ready", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"status": "ready"})
}
func (s *Server) metrics(w http.ResponseWriter, _ *http.Request) {
	a, c := s.Service.Metrics()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "# HELP opennv_runs_admitted_total Runs admitted.\n# TYPE opennv_runs_admitted_total counter\nopennv_runs_admitted_total %d\n# HELP opennv_runs_completed_total Runs completed.\n# TYPE opennv_runs_completed_total counter\nopennv_runs_completed_total %d\n", a, c)
}
func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	devices, err := s.Service.Store.ListDevices(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	runs, err := s.Service.Store.ListRuns(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	counts := map[string]int{}
	activeRuns := 0
	queuedTasks := 0
	validationFailures := 0
	now := time.Now().UTC()
	type dayCounts struct{ pass, fail, error, unknown int }
	days := map[string]*dayCounts{}
	for _, run := range runs {
		counts[run.State]++
		if run.State == "queued" || run.State == "running" || run.State == "cancelling" {
			activeRuns++
			queuedTasks += max(run.TaskCount-run.CompletedCount, 0)
		}
		if run.Kind == "validation" && now.Sub(run.CreatedAt) <= 24*time.Hour {
			validationFailures += run.FailedCount
		}
		if run.Kind == "validation" && now.Sub(run.CreatedAt) <= 14*24*time.Hour {
			key := run.CreatedAt.Format("2006-01-02")
			day := days[key]
			if day == nil {
				day = &dayCounts{}
				days[key] = day
			}
			day.pass += run.PassedCount
			day.fail += run.FailedCount
			day.error += run.ErrorCount
			day.unknown += run.UnknownCount
		}
	}
	daily := []map[string]any{}
	for i := 13; i >= 0; i-- {
		date := now.AddDate(0, 0, -i)
		day := days[date.Format("2006-01-02")]
		if day == nil {
			continue
		}
		total := day.pass + day.fail + day.error + day.unknown
		if total == 0 {
			continue
		}
		daily = append(daily, map[string]any{"date": date.Format("Jan 02"), "pass": 100 * day.pass / total, "fail": 100 * day.fail / total, "error": 100 * day.error / total, "unknown": 100 * day.unknown / total})
	}
	snapshots, err := s.Service.Store.ListSnapshots(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	ageHours := 0
	if len(snapshots) > 0 && !snapshots[0].CreatedAt.IsZero() {
		ageHours = max(int(now.Sub(snapshots[0].CreatedAt).Hours()), 0)
	}
	catalog := s.catalogSnapshot()
	commandCount := countCatalog(catalog)
	coverage := float64(commandCount) / float64(len(model.SupportedPlatforms)*20) * 100
	if coverage > 100 {
		coverage = 100
	}
	suites, _ := s.Service.ValidationSuites()
	write(w, http.StatusOK, map[string]any{"deviceCount": len(devices), "runCount": len(runs), "runsByState": counts, "platformCount": len(model.SupportedPlatforms), "commandDefinitionCount": commandCount, "validationSuiteCount": len(suites), "inventoryFreshness": fmt.Sprintf("%dh", ageHours), "inventoryAgeHours": ageHours, "activeRuns": activeRuns, "queuedTasks": queuedTasks, "validationFailures": validationFailures, "parserCoverage": coverage, "cellUtilization": nil, "dailyOutcomes": daily, "synthetic": s.DemoMode})
}
func (s *Server) platforms(w http.ResponseWriter, _ *http.Request) {
	catalog := s.catalogSnapshot()
	items := make([]map[string]any, 0, len(model.SupportedPlatforms))
	for _, p := range model.SupportedPlatforms {
		items = append(items, map[string]any{"id": p, "commandCount": len(catalog[p]), "supported": true})
	}
	write(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	items, err := s.Service.Store.ListDevices(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	platform := r.URL.Query().Get("platform")
	role := r.URL.Query().Get("role")
	site := r.URL.Query().Get("site")
	filtered := items[:0]
	for _, d := range items {
		if platform != "" && d.Platform != platform {
			continue
		}
		if role != "" && d.Role != role {
			continue
		}
		if site != "" && d.Site != site {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(d.Name+" "+d.ManagementAddress+" "+d.Serial), q) {
			continue
		}
		filtered = append(filtered, d)
	}
	limit := queryInt(r, "limit", 100, 1, 1000)
	offset := cursorOffset(r.URL.Query().Get("cursor"))
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	next := ""
	if end < len(filtered) {
		next = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(end)))
	}
	write(w, http.StatusOK, map[string]any{"items": filtered[offset:end], "total": len(filtered), "nextCursor": next})
}
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Selector          model.Selector `json:"selector"`
		InventorySnapshot string         `json:"inventorySnapshot,omitempty"`
	}
	if err := decode(r, &input); err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := selector.Validate(input.Selector); err != nil {
		problem(w, http.StatusBadRequest, "invalid_selector", err.Error())
		return
	}
	snapshotID := strings.TrimSpace(input.InventorySnapshot)
	if snapshotID == "" {
		snapshots, err := s.Service.Store.ListSnapshots(r.Context())
		if err != nil {
			internal(w, err)
			return
		}
		if len(snapshots) == 0 {
			problem(w, http.StatusConflict, "inventory_unavailable", "no inventory snapshot is available")
			return
		}
		snapshotID = snapshots[0].ID
	}
	snapshot, devices, err := s.Service.Store.GetSnapshot(r.Context(), snapshotID)
	if errors.Is(err, store.ErrNotFound) {
		problem(w, http.StatusNotFound, "snapshot_not_found", "inventory snapshot not found")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	matches := []model.Device{}
	byPlatform := map[string]int{}
	for _, d := range devices {
		ok, _ := selector.Match(input.Selector, d)
		if ok {
			byPlatform[d.Platform]++
			if len(matches) < 100 {
				matches = append(matches, d)
			}
		}
	}
	total := 0
	for _, n := range byPlatform {
		total += n
	}
	write(w, http.StatusOK, map[string]any{"total": total, "byPlatform": byPlatform, "sample": matches, "truncated": total > len(matches), "inventorySnapshot": snapshot.ID, "inventoryRevision": snapshot.Revision})
}
func (s *Server) snapshots(w http.ResponseWriter, r *http.Request) {
	items, err := s.Service.Store.ListSnapshots(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) inventorySources(w http.ResponseWriter, r *http.Request) {
	items, err := s.Service.Store.ListInventorySources(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) createInventorySource(w http.ResponseWriter, r *http.Request) {
	if s.Inventory == nil {
		problem(w, http.StatusServiceUnavailable, "inventory_unavailable", "inventory sync is unavailable")
		return
	}
	var source model.InventorySource
	if err := decode(r, &source); err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := s.Inventory.SaveSource(r.Context(), source); err != nil {
		problem(w, http.StatusBadRequest, "invalid_inventory_source", err.Error())
		return
	}
	items, _ := s.Service.Store.ListInventorySources(r.Context())
	for _, saved := range items {
		if saved.Name == source.Name && saved.Endpoint == source.Endpoint {
			write(w, http.StatusCreated, saved)
			return
		}
	}
	internal(w, fmt.Errorf("saved source not found"))
}
func (s *Server) syncInventorySource(w http.ResponseWriter, r *http.Request) {
	if s.Inventory == nil {
		problem(w, http.StatusServiceUnavailable, "inventory_unavailable", "inventory sync is unavailable")
		return
	}
	report, err := s.Inventory.Sync(r.Context(), r.PathValue("sourceID"))
	if errors.Is(err, store.ErrNotFound) {
		problem(w, http.StatusNotFound, "inventory_source_not_found", "inventory source not found")
		return
	}
	if err != nil {
		problem(w, http.StatusBadGateway, "inventory_sync_failed", err.Error())
		return
	}
	write(w, http.StatusOK, report)
}
func (s *Server) commands(w http.ResponseWriter, r *http.Request) {
	catalog := s.catalogSnapshot()
	platform := r.URL.Query().Get("platform")
	if platform != "" {
		commands, ok := catalog[platform]
		if !ok {
			problem(w, http.StatusNotFound, "platform_not_found", "unknown platform")
			return
		}
		write(w, http.StatusOK, map[string]any{"platform": platform, "items": commands, "total": len(commands)})
		return
	}
	write(w, http.StatusOK, map[string]any{"items": catalog, "total": countCatalog(catalog)})
}
func (s *Server) suites(w http.ResponseWriter, _ *http.Request) {
	items, revision := s.Service.ValidationSuites()
	write(w, http.StatusOK, map[string]any{"items": items, "total": len(items), "revision": revision})
}
func (s *Server) runs(w http.ResponseWriter, r *http.Request) {
	items, err := s.Service.Store.ListRuns(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) createRun(w http.ResponseWriter, r *http.Request) {
	var req model.RunRequest
	if err := decode(r, &req); err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	run, replayed, err := s.Service.CreateRun(r.Context(), r.Header.Get("Idempotency-Key"), req)
	if err != nil {
		problem(w, http.StatusBadRequest, "run_rejected", err.Error())
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replay", "true")
	}
	write(w, http.StatusAccepted, run)
}
func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	run, err := s.Service.Store.GetRun(r.Context(), r.PathValue("runID"))
	if errors.Is(err, store.ErrNotFound) {
		problem(w, http.StatusNotFound, "run_not_found", "run not found")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, http.StatusOK, run)
}
func (s *Server) results(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 100, 1, 1000)
	offset := cursorOffset(r.URL.Query().Get("cursor"))
	items, total, err := s.Service.Store.ListResultsPage(r.Context(), r.PathValue("runID"), limit, offset)
	if err != nil {
		internal(w, err)
		return
	}
	next := ""
	if int64(offset+len(items)) < total {
		next = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset + len(items))))
	}
	write(w, http.StatusOK, map[string]any{"items": items, "total": total, "nextCursor": next})
}
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		run, err := s.Service.Store.GetRun(r.Context(), r.PathValue("runID"))
		if errors.Is(err, store.ErrNotFound) {
			problem(w, http.StatusNotFound, "run_not_found", "run not found")
			return
		}
		if err != nil {
			internal(w, err)
			return
		}
		events := []map[string]any{{"at": run.CreatedAt, "kind": "run.created", "message": "Run admitted with pinned revisions", "severity": "info"}}
		if run.StartedAt != nil {
			events = append(events, map[string]any{"at": run.StartedAt, "kind": "run.started", "message": "Execution started", "severity": "info"})
		}
		if run.FinishedAt != nil {
			severity := "success"
			if run.State != "completed" {
				severity = "error"
			}
			events = append(events, map[string]any{"at": run.FinishedAt, "kind": "run." + run.State, "message": "Run " + run.State, "severity": severity})
		}
		write(w, http.StatusOK, map[string]any{"items": events, "total": len(events)})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		problem(w, http.StatusNotImplemented, "streaming_unavailable", "streaming unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	last := ""
	for {
		run, err := s.Service.Store.GetRun(r.Context(), r.PathValue("runID"))
		if err != nil {
			return
		}
		raw, _ := json.Marshal(run)
		if string(raw) != last {
			fmt.Fprintf(w, "event: run\ndata: %s\n\n", raw)
			flusher.Flush()
			last = string(raw)
		}
		if run.State == "completed" || run.State == "failed" {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			return
		case <-ticker.C:
		}
	}
}
func (s *Server) cancelRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.Service.CancelRun(r.Context(), r.PathValue("runID"))
	if errors.Is(err, store.ErrNotFound) {
		problem(w, http.StatusNotFound, "run_not_found", "run not found")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, http.StatusOK, run)
}

type emulatorDefinition struct {
	ID        string              `json:"id"`
	Platform  string              `json:"platform"`
	Command   string              `json:"command"`
	Revision  string              `json:"revision"`
	Template  string              `json:"template"`
	YAML      string              `json:"yaml"`
	Processor string              `json:"processor"`
	Fixtures  []map[string]string `json:"fixtures"`
}

func (s *Server) emulatorDefinitions(w http.ResponseWriter, _ *http.Request) {
	catalog := s.catalogSnapshot()
	items := make([]emulatorDefinition, 0, countCatalog(catalog))
	for _, platform := range model.SupportedPlatforms {
		for _, command := range catalog[platform] {
			id := platform + "--" + slug(command)
			items = append(items, emulatorDefinition{ID: id, Platform: platform, Command: command, Revision: "outputfsm-local", Template: "Loaded from the pinned OutputFSM pack at render time.", YAML: "apiVersion: opennv.io/v1alpha1\nkind: OutputFSM\nspec:\n  platform: " + platform + "\n  command: " + command, Processor: "# Optional bounded Starlark processor", Fixtures: []map[string]string{{"name": "healthy", "state": "pass", "note": "Synthetic deterministic fixture"}}})
		}
	}
	write(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) renderEmulator(w http.ResponseWriter, r *http.Request) {
	var input struct {
		DefinitionID string `json:"definitionId"`
		DeviceID     string `json:"deviceId"`
	}
	if err := decode(r, &input); err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	platform, command, ok := findDefinition(s.catalogSnapshot(), input.DefinitionID)
	if !ok {
		problem(w, http.StatusNotFound, "definition_not_found", "OutputFSM definition not found")
		return
	}
	devices, err := s.Service.Store.ListDevices(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	var device *model.Device
	for i := range devices {
		if devices[i].ID == input.DeviceID {
			device = &devices[i]
			break
		}
	}
	if device == nil {
		problem(w, http.StatusNotFound, "device_not_found", "device not found")
		return
	}
	if device.Platform != platform {
		problem(w, http.StatusBadRequest, "platform_mismatch", "definition and device platforms differ")
		return
	}
	if s.Service.Emulated == nil {
		problem(w, http.StatusServiceUnavailable, "emulator_unavailable", "emulation backend unavailable")
		return
	}
	results, err := s.Service.Emulated.Execute(r.Context(), execution.Request{APIVersion: "v1", RequestID: "preview-" + strconv.FormatInt(time.Now().UnixNano(), 36), RunID: "preview", Mode: "emulated", InventoryRevision: "preview", PackRevision: "local", Devices: []model.Device{*device}, Commands: []string{command}, Concurrency: 1, TimeoutSeconds: 30})
	if err != nil {
		problem(w, http.StatusBadGateway, "render_failed", err.Error())
		return
	}
	if len(results) != 1 || results[0].State != "succeeded" {
		problem(w, http.StatusUnprocessableEntity, "render_failed", "definition did not produce output")
		return
	}
	bindings := map[string]string{}
	for key, value := range results[0].Parsed {
		bindings[key] = fmt.Sprint(value)
	}
	write(w, http.StatusOK, map[string]any{"output": results[0].Output, "bytes": len([]byte(results[0].Output)), "bindings": bindings, "synthetic": results[0].Synthetic})
}
func findDefinition(catalog map[string][]string, id string) (string, string, bool) {
	for platform, commands := range catalog {
		for _, command := range commands {
			if platform+"--"+slug(command) == id {
				return platform, command, true
			}
		}
	}
	return "", "", false
}
func slug(value string) string {
	replacer := strings.NewReplacer(" ", "-", "|", "-", "/", "-", "_", "-")
	return strings.Trim(replacer.Replace(strings.ToLower(value)), "-")
}
func (s *Server) repositories(w http.ResponseWriter, r *http.Request) {
	items, err := s.Service.Store.ListRepositories(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) createRepository(w http.ResponseWriter, r *http.Request) {
	if s.Repositories == nil {
		problem(w, http.StatusServiceUnavailable, "repository_unavailable", "repository sync is unavailable")
		return
	}
	var repo model.Repository
	if err := decode(r, &repo); err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := s.Repositories.Save(r.Context(), repo); err != nil {
		problem(w, http.StatusBadRequest, "invalid_repository", err.Error())
		return
	}
	items, err := s.Service.Store.ListRepositories(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	for _, saved := range items {
		if saved.Name == repo.Name && saved.URL == repo.URL {
			write(w, http.StatusCreated, saved)
			return
		}
	}
	internal(w, fmt.Errorf("saved repository not found"))
}
func (s *Server) syncRepository(w http.ResponseWriter, r *http.Request) {
	if s.Repositories == nil {
		problem(w, http.StatusServiceUnavailable, "repository_unavailable", "repository sync is unavailable")
		return
	}
	repo, err := s.Repositories.Sync(r.Context(), r.PathValue("repoID"))
	if errors.Is(err, store.ErrNotFound) {
		problem(w, http.StatusNotFound, "repository_not_found", "repository not found")
		return
	}
	if err != nil {
		problem(w, http.StatusBadGateway, "repository_sync_failed", err.Error())
		return
	}
	write(w, http.StatusOK, repo)
}

func decode(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return fmt.Errorf("request must contain one JSON object")
	}
	return nil
}
func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func problem(w http.ResponseWriter, status int, code, detail string) {
	write(w, status, map[string]any{"type": "https://docs.opennv.dev/problems/" + code, "title": strings.ReplaceAll(code, "_", " "), "status": status, "detail": detail, "code": code})
}
func internal(w http.ResponseWriter, _ error) {
	problem(w, http.StatusInternalServerError, "internal_error", "the request could not be completed")
}
func queryInt(r *http.Request, key string, def, min, max int) int {
	n, e := strconv.Atoi(r.URL.Query().Get(key))
	if e != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}
func cursorOffset(v string) int {
	raw, e := base64.RawURLEncoding.DecodeString(v)
	if e != nil {
		return 0
	}
	n, e := strconv.Atoi(string(raw))
	if e != nil || n < 0 {
		return 0
	}
	return n
}
func countCatalog(c map[string][]string) int {
	n := 0
	for _, v := range c {
		n += len(v)
	}
	return n
}

func (s *Server) ReplaceCatalog(catalog map[string][]string) {
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()
	s.Catalog = cloneCatalog(catalog)
}

func (s *Server) catalogSnapshot() map[string][]string {
	s.catalogMu.RLock()
	defer s.catalogMu.RUnlock()
	return cloneCatalog(s.Catalog)
}

func cloneCatalog(catalog map[string][]string) map[string][]string {
	out := make(map[string][]string, len(catalog))
	for platform, commands := range catalog {
		out[platform] = append([]string(nil), commands...)
	}
	return out
}

var _ = context.Background
