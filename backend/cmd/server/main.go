package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/demo"
	"github.com/open-nv/opennv-validation/backend/internal/execution"
	"github.com/open-nv/opennv-validation/backend/internal/httpapi"
	"github.com/open-nv/opennv-validation/backend/internal/inventory"
	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/packs"
	"github.com/open-nv/opennv-validation/backend/internal/repository"
	"github.com/open-nv/opennv-validation/backend/internal/service"
	"github.com/open-nv/opennv-validation/backend/internal/store"
)

var version = "dev"

func main() {
	ctx := context.Background()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	var data store.Store
	if uri := os.Getenv("MONGODB_URI"); uri != "" {
		db := env("MONGODB_DATABASE", "opennv")
		mongoStore, err := store.NewMongo(ctx, uri, db)
		if err != nil {
			logger.Error("mongo connection failed", "error", err)
			os.Exit(1)
		}
		data = mongoStore
		devices, err := data.ListDevices(ctx)
		if err != nil {
			logger.Error("mongo device query failed", "error", err)
			os.Exit(1)
		}
		if len(devices) == 0 {
			devices = demo.Devices()
			if err = data.ReplaceDevices(ctx, devices); err != nil {
				logger.Error("demo inventory seed failed", "error", err)
				os.Exit(1)
			}
		}
		snapshots, err := data.ListSnapshots(ctx)
		if err != nil {
			logger.Error("inventory snapshot query failed", "error", err)
			os.Exit(1)
		}
		if len(snapshots) == 0 {
			snapshot := snapshotOf("Bootstrap inventory", devices)
			if err = data.SaveSnapshot(ctx, snapshot, devices); err != nil {
				logger.Error("bootstrap inventory snapshot failed", "error", err)
				os.Exit(1)
			}
		}
	} else {
		logger.Warn("MONGODB_URI not set; using non-persistent in-memory demo store")
		data = store.NewMemory(demo.Devices(), demo.Repositories())
	}
	var realBackend execution.Backend
	if u := os.Getenv("NORNIR_EXECUTOR_URL"); u != "" {
		realBackend = &execution.HTTP{URL: u, Token: os.Getenv("EXECUTOR_TOKEN")}
	}
	emulatedBackend := execution.Backend(execution.Demo{})
	if u := os.Getenv("CLISYNTH_URL"); u != "" {
		emulatedBackend = &execution.HTTP{URL: u, Token: os.Getenv("CLISYNTH_TOKEN")}
	}
	suites := demo.Suites()
	validationRoot := os.Getenv("VALIDATION_PACK_ROOT")
	if validationRoot == "" {
		validationRoot = filepath.Clean("../../validation-packs")
	}
	if _, err := os.Stat(filepath.Join(validationRoot, "validations")); err == nil {
		loaded, loadErr := packs.LoadValidationSuites(validationRoot)
		if loadErr != nil {
			logger.Error("validation pack load failed", "error", loadErr)
			os.Exit(1)
		}
		suites = loaded
		logger.Info("validation packs loaded", "suites", len(suites), "root", validationRoot)
	} else if os.Getenv("VALIDATION_PACK_ROOT") != "" {
		logger.Error("configured validation pack root is unavailable", "root", validationRoot)
		os.Exit(1)
	}
	catalog := demo.CommandCatalog()
	outputRoot := os.Getenv("OUTPUTFSM_PACK_ROOT")
	if outputRoot == "" {
		outputRoot = filepath.Clean("../../outputfsm-packs")
	}
	if _, err := os.Stat(filepath.Join(outputRoot, "catalog", "index.yaml")); err == nil {
		loaded, loadErr := packs.LoadCommandCatalog(outputRoot)
		if loadErr != nil {
			logger.Error("OutputFSM catalog load failed", "error", loadErr)
			os.Exit(1)
		}
		catalog = loaded
		logger.Info("OutputFSM catalog loaded", "commands", catalogCount(catalog), "root", outputRoot)
	} else if os.Getenv("OUTPUTFSM_PACK_ROOT") != "" {
		logger.Error("configured OutputFSM pack root is unavailable", "root", outputRoot)
		os.Exit(1)
	}
	svc := &service.Service{Store: data, Real: realBackend, Emulated: emulatedBackend, Suites: suites, Snapshots: demo.Snapshots()}
	svc.ReplaceValidationSuites(suites, treeRevision(validationRoot))
	svc.SetOutputFSMRevision(treeRevision(outputRoot))
	var web http.Handler
	if dir := os.Getenv("WEB_DIR"); dir != "" {
		index := filepath.Join(dir, "index.html")
		web = spa(dir, index)
	}
	demoMode := envBool("OPENNV_DEMO_MODE")
	adminToken := os.Getenv("OPENNV_ADMIN_TOKEN")
	if !demoMode && len(adminToken) < 32 {
		logger.Error("OPENNV_ADMIN_TOKEN must contain at least 32 characters unless OPENNV_DEMO_MODE=true")
		os.Exit(1)
	}
	viewerToken := os.Getenv("OPENNV_VIEWER_TOKEN")
	if viewerToken == "" {
		viewerToken = adminToken
	}
	operatorToken := os.Getenv("OPENNV_OPERATOR_TOKEN")
	if operatorToken == "" {
		operatorToken = adminToken
	}
	allowedOrigin := os.Getenv("ALLOWED_ORIGIN")
	if allowedOrigin == "" && !demoMode {
		logger.Error("ALLOWED_ORIGIN is required outside demo mode")
		os.Exit(1)
	}
	inventoryService := &inventory.Service{
		Store:        data,
		AllowedHosts: splitCSV(os.Getenv("OPENNV_INVENTORY_ALLOWED_HOSTS")),
	}
	apiServer := &httpapi.Server{
		Service:       svc,
		Inventory:     inventoryService,
		Catalog:       catalog,
		Version:       version,
		AllowedOrigin: allowedOrigin,
		Web:           web,
		DemoMode:      demoMode,
		ViewerToken:   viewerToken,
		OperatorToken: operatorToken,
		AdminToken:    adminToken,
	}
	clisynthReloader := reloader("CliSynth", os.Getenv("CLISYNTH_URL"), os.Getenv("CLISYNTH_RELOAD_TOKEN"))
	executorReloadURL := os.Getenv("EXECUTOR_RELOAD_URL")
	if executorReloadURL == "" {
		executorReloadURL = os.Getenv("NORNIR_EXECUTOR_URL")
	}
	executorReloader := reloader("Nornir executor", executorReloadURL, os.Getenv("EXECUTOR_RELOAD_TOKEN"))
	activeDocuments := []packs.OutputFSMDocument(nil)
	if _, documents, loadErr := packs.LoadOutputFSM(outputRoot); loadErr == nil {
		activeDocuments = documents
	}
	activeOutputRevision := treeRevision(outputRoot)
	var activationMu sync.Mutex
	apiServer.Repositories = &repository.Service{
		Store:        data,
		CacheRoot:    os.Getenv("REPOSITORY_CACHE_ROOT"),
		AllowedHosts: append([]string{"github.com"}, splitCSV(os.Getenv("OPENNV_REPOSITORY_ALLOWED_HOSTS"))...),
		Activate: func(activateCtx context.Context, repo model.Repository, root, revision string) error {
			activationMu.Lock()
			defer activationMu.Unlock()
			switch repo.Kind {
			case "validation":
				loaded, err := packs.LoadValidationSuites(root)
				if err != nil {
					return err
				}
				svc.ReplaceValidationSuites(loaded, revision)
				return nil
			case "outputfsm":
				loadedCatalog, documents, err := packs.LoadOutputFSM(root)
				if err != nil {
					return err
				}
				reloaders := []*repository.ReloadClient{executorReloader, clisynthReloader}
				published := []*repository.ReloadClient{}
				for _, client := range reloaders {
					if client == nil {
						continue
					}
					if err = client.Push(activateCtx, revision, documents); err != nil {
						rollbackErrs := []string{}
						for index := len(published) - 1; index >= 0; index-- {
							if len(activeDocuments) == 0 {
								rollbackErrs = append(rollbackErrs, published[index].Name+": no previous snapshot available")
								continue
							}
							if rollbackErr := published[index].Push(activateCtx, activeOutputRevision, activeDocuments); rollbackErr != nil {
								rollbackErrs = append(rollbackErrs, rollbackErr.Error())
							}
						}
						if len(rollbackErrs) > 0 {
							return fmt.Errorf("%w; rollback failures: %s", err, strings.Join(rollbackErrs, "; "))
						}
						return err
					}
					published = append(published, client)
				}
				apiServer.ReplaceCatalog(loadedCatalog)
				svc.SetOutputFSMRevision(revision)
				activeDocuments = append([]packs.OutputFSMDocument(nil), documents...)
				activeOutputRevision = revision
				return nil
			case "inventory":
				source, err := packs.LoadInventorySource(root)
				if err != nil {
					return err
				}
				if err = inventoryService.SaveSource(activateCtx, source); err != nil {
					return err
				}
				return nil
			default:
				return fmt.Errorf("unsupported repository kind %q", repo.Kind)
			}
		},
	}
	api := apiServer.Handler()
	port := env("PORT", "8080")
	server := &http.Server{Addr: ":" + port, Handler: api, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 10 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 1 << 20}
	go func() {
		logger.Info("OpenNV Validation listening", "port", port, "version", version)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdown)
	_ = data.Close(shutdown)
}

func reloader(name, baseURL, token string) *repository.ReloadClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil
	}
	return &repository.ReloadClient{Name: name, URL: baseURL + "/v1/admin/definitions", Token: token}
}
func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
func envBool(k string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}
func splitCSV(value string) []string {
	seen := map[string]bool{}
	values := []string{}
	for _, raw := range strings.Split(value, ",") {
		item := strings.ToLower(strings.TrimSpace(raw))
		if item != "" && !seen[item] {
			seen[item] = true
			values = append(values, item)
		}
	}
	return values
}
func snapshotOf(source string, devices []model.Device) model.Snapshot {
	raw, _ := json.Marshal(devices)
	sum := sha256.Sum256(raw)
	return model.Snapshot{ID: "inv_" + hex.EncodeToString(sum[:12]), Source: source, Revision: "sha256:" + hex.EncodeToString(sum[:]), DeviceCount: len(devices), Quality: "reconciled", CreatedAt: time.Now().UTC()}
}

func treeRevision(root string) string {
	paths := []string{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && (strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml") || strings.HasSuffix(path, ".json")) {
			paths = append(paths, path)
		}
		return nil
	})
	sort.Strings(paths)
	hash := sha256.New()
	for _, path := range paths {
		relative, _ := filepath.Rel(root, path)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		_, _ = hash.Write([]byte(relative))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write(raw)
		_, _ = hash.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}
func catalogCount(catalog map[string][]string) int {
	total := 0
	for _, commands := range catalog {
		total += len(commands)
	}
	return total
}
func spa(dir, index string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := filepath.Join(dir, filepath.Clean(r.URL.Path))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, index)
	})
}
