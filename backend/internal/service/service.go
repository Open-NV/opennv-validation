package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/execution"
	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/selector"
	"github.com/open-nv/opennv-validation/backend/internal/store"
	validationengine "github.com/open-nv/opennv-validation/backend/internal/validation"
)

type Service struct {
	Store              store.Store
	Real               execution.Backend
	Emulated           execution.Backend
	Suites             []model.Suite
	Snapshots          []model.Snapshot
	ShardSize          int
	ShardWorkers       int
	configMu           sync.RWMutex
	validationRevision string
	outputFSMRevision  string
	admitted           atomic.Uint64
	completed          atomic.Uint64
	cancels            sync.Map
}
type runControl struct {
	cancel context.CancelFunc
	user   atomic.Bool
}

func (s *Service) CreateRun(ctx context.Context, key string, req model.RunRequest) (model.Run, bool, error) {
	if strings.TrimSpace(key) == "" {
		return model.Run{}, false, fmt.Errorf("Idempotency-Key is required")
	}
	if existing, err := s.Store.GetRunByIdempotencyKey(ctx, key); err == nil {
		return existing, true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return model.Run{}, false, err
	}
	if req.Kind != "commands" && req.Kind != "validation" {
		return model.Run{}, false, fmt.Errorf("kind must be commands or validation")
	}
	if req.Mode != "real" && req.Mode != "emulated" {
		return model.Run{}, false, fmt.Errorf("mode must be real or emulated")
	}
	if req.Mode == "real" && s.Real == nil {
		return model.Run{}, false, fmt.Errorf("real-device execution backend is not configured")
	}
	if req.Mode == "real" && strings.TrimSpace(req.CredentialRef) == "" {
		return model.Run{}, false, fmt.Errorf("credentialRef is required for real-device execution")
	}
	if err := selector.Validate(req.Selector); err != nil {
		return model.Run{}, false, fmt.Errorf("selector: %w", err)
	}
	commands := unique(req.Commands)
	var suite *model.Suite
	suites, validationRevision := s.ValidationSuites()
	if req.Kind == "commands" && len(commands) == 0 {
		return model.Run{}, false, fmt.Errorf("at least one command is required")
	}
	if req.Kind == "validation" {
		for i := range suites {
			if suites[i].Name == req.Suite {
				suite = &suites[i]
				break
			}
		}
		if suite == nil {
			return model.Run{}, false, fmt.Errorf("validation suite %q not found", req.Suite)
		}
		for _, c := range suite.Checks {
			commands = append(commands, c.Command)
		}
		commands = unique(commands)
	}
	if len(commands) > 100 {
		return model.Run{}, false, fmt.Errorf("a run is limited to 100 commands")
	}
	baselineRunID := strings.TrimSpace(req.BaselineRun)
	if baselineRunID != "" {
		if req.Kind != "validation" {
			return model.Run{}, false, fmt.Errorf("baselineRun is supported only for validation runs")
		}
		baselineRun, baselineErr := s.Store.GetRun(ctx, baselineRunID)
		if errors.Is(baselineErr, store.ErrNotFound) {
			return model.Run{}, false, fmt.Errorf("baseline run %q not found", baselineRunID)
		}
		if baselineErr != nil {
			return model.Run{}, false, baselineErr
		}
		if baselineRun.State != "completed" {
			return model.Run{}, false, fmt.Errorf("baseline run %q must be completed", baselineRunID)
		}
	}
	snapshotID := strings.TrimSpace(req.InventorySnapshot)
	if snapshotID == "" {
		snapshots, err := s.Store.ListSnapshots(ctx)
		if err != nil {
			return model.Run{}, false, err
		}
		if len(snapshots) == 0 {
			return model.Run{}, false, fmt.Errorf("no inventory snapshot is available")
		}
		snapshotID = snapshots[0].ID
	}
	snapshotMeta, devices, err := s.Store.GetSnapshot(ctx, snapshotID)
	if errors.Is(err, store.ErrNotFound) {
		return model.Run{}, false, fmt.Errorf("inventory snapshot %q not found", snapshotID)
	}
	if err != nil {
		return model.Run{}, false, err
	}
	targets, err := selector.Filter(req.Selector, devices)
	if err != nil {
		return model.Run{}, false, err
	}
	if suite != nil {
		applicable := make(map[string]bool, len(suite.Platforms))
		for _, platform := range suite.Platforms {
			applicable[platform] = true
		}
		filtered := targets[:0]
		for _, device := range targets {
			if applicable[device.Platform] {
				filtered = append(filtered, device)
			}
		}
		targets = filtered
	}
	if len(targets) == 0 {
		if suite != nil {
			return model.Run{}, false, fmt.Errorf("selector and validation suite applicability match no devices")
		}
		return model.Run{}, false, fmt.Errorf("selector matches no devices")
	}
	if len(targets) > 100000 {
		return model.Run{}, false, fmt.Errorf("target count exceeds admission limit")
	}
	now := time.Now().UTC()
	name := req.Name
	if name == "" {
		name = strings.Title(req.Kind) + " run"
	}
	taskCount := len(targets) * len(commands)
	if suite != nil {
		taskCount = len(targets) * len(suite.Checks)
	}
	_, outputFSMRevision := s.OutputFSMState()
	revisionLock := map[string]string{"contracts": "v1", "inventory": snapshotMeta.Revision, "validation": validationRevision, "outputfsm": outputFSMRevision}
	if baselineRunID != "" {
		revisionLock["baselineRun"] = baselineRunID
	}
	run := model.Run{ID: id("run"), IdempotencyKey: key, Kind: req.Kind, Mode: req.Mode, Name: name, State: "queued", Selector: req.Selector, Commands: commands, Suite: req.Suite, BaselineRun: baselineRunID, InventorySnapshot: snapshotID, RevisionLock: revisionLock, Labels: req.Labels, CredentialRef: req.CredentialRef, TargetCount: len(targets), TaskCount: taskCount, CreatedAt: now}
	if err = s.Store.SaveRun(ctx, run); err != nil {
		return model.Run{}, false, err
	}
	executionCtx, cancel := context.WithCancel(context.Background())
	control := &runControl{cancel: cancel}
	s.cancels.Store(run.ID, control)
	s.admitted.Add(1)
	go s.execute(executionCtx, control, run, targets, commands, suite, req.CredentialRef, req.Concurrency, req.TimeoutSeconds)
	return run, false, nil
}

func (s *Service) execute(parent context.Context, control *runControl, run model.Run, devices []model.Device, commands []string, suite *model.Suite, credentialRef string, concurrency, timeoutSeconds int) {
	defer control.cancel()
	if timeoutSeconds <= 0 {
		timeoutSeconds = 300
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()
	defer s.cancels.Delete(run.ID)
	if ctx.Err() != nil && control.user.Load() {
		run.State = "cancelled"
		finished := time.Now().UTC()
		run.FinishedAt = &finished
		_ = s.Store.SaveRun(context.Background(), run)
		return
	}
	now := time.Now().UTC()
	run.State = "running"
	run.StartedAt = &now
	_ = s.Store.SaveRun(ctx, run)
	if concurrency <= 0 {
		concurrency = 100
	}
	backend := s.Emulated
	if run.Mode == "real" {
		backend = s.Real
	}
	if backend == nil {
		run.State = "failed"
		run.Error = "execution backend is not configured"
		finished := time.Now().UTC()
		run.FinishedAt = &finished
		_ = s.Store.SaveRun(context.Background(), run)
		return
	}
	shardSize := s.ShardSize
	if shardSize <= 0 {
		shardSize = 1000
	}
	workers := s.ShardWorkers
	if workers <= 0 {
		workers = 8
	}
	shardCount := (len(devices) + shardSize - 1) / shardSize
	if workers > shardCount {
		workers = shardCount
	}
	type shardJob struct {
		index   int
		devices []model.Device
	}
	type shardResult struct {
		index   int
		results []model.TaskResult
		err     error
	}
	jobs := make(chan shardJob)
	done := make(chan shardResult, workers)
	var wg sync.WaitGroup
	worker := func() {
		defer wg.Done()
		for shard := range jobs {
			results, err := backend.Execute(ctx, execution.Request{APIVersion: "v1", RequestID: id("req"), RunID: run.ID, Mode: run.Mode, InventoryRevision: run.InventorySnapshot, PackRevision: run.RevisionLock["outputfsm"], Devices: shard.devices, Commands: commands, Concurrency: concurrency, TimeoutSeconds: timeoutSeconds, CredentialRef: credentialRef})
			done <- shardResult{index: shard.index, results: results, err: err}
		}
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go worker()
	}
	go func() {
		defer close(jobs)
		for start := 0; start < len(devices); start += shardSize {
			end := start + shardSize
			if end > len(devices) {
				end = len(devices)
			}
			select {
			case jobs <- shardJob{index: start / shardSize, devices: devices[start:end]}:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(done) }()
	var executionErr error
	for shard := range done {
		_ = shard.index
		if shard.err != nil {
			if executionErr == nil {
				executionErr = shard.err
				cancel()
			}
			continue
		}
		results := shard.results
		shardDevices := devicesForShard(devices, shard.index, shardSize)
		expected := len(shardDevices) * len(commands)
		if len(results) != expected {
			if executionErr == nil {
				executionErr = fmt.Errorf("execution backend returned %d results for shard %d; expected %d", len(results), shard.index, expected)
				cancel()
			}
			continue
		}
		if suite != nil {
			baseline := map[string]model.TaskResult{}
			if run.BaselineRun != "" {
				deviceIDs := make([]string, 0, len(shardDevices))
				for _, device := range shardDevices {
					deviceIDs = append(deviceIDs, device.ID)
				}
				baselineResults, baselineErr := s.Store.ListResultsForDevices(ctx, run.BaselineRun, deviceIDs)
				if baselineErr != nil {
					if executionErr == nil {
						executionErr = fmt.Errorf("load baseline results: %w", baselineErr)
						cancel()
					}
					continue
				}
				for _, result := range baselineResults {
					key := result.DeviceID + "\x00" + result.Command
					if previous, exists := baseline[key]; !exists || (len(previous.Parsed) == 0 && len(result.Parsed) > 0) {
						baseline[key] = result
					}
				}
			}
			results = applySuite(*suite, results, baseline)
		}
		if err := s.Store.SaveResults(context.Background(), results); err != nil && executionErr == nil {
			executionErr = err
			cancel()
		}
		for _, r := range results {
			switch {
			case r.Validation != nil && r.Validation.State == "passed":
				run.PassedCount++
			case r.Validation != nil && r.Validation.State == "failed":
				run.FailedCount++
			case r.Validation != nil && r.Validation.State == "error":
				run.ErrorCount++
			case r.Validation != nil:
				run.UnknownCount++
			case r.State == "succeeded":
				run.PassedCount++
			case r.State == "unsupported":
				run.UnsupportedCount++
			case r.State == "cancelled" || r.State == "skipped":
				run.SkippedCount++
			default:
				run.ErrorCount++
			}
		}
		run.CompletedCount += len(results)
		_ = s.Store.SaveRun(context.Background(), run)
	}
	if control.user.Load() {
		run.State = "cancelled"
		run.Error = ""
	} else if executionErr != nil {
		run.State = "failed"
		run.Error = executionErr.Error()
	} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		run.State = "failed"
		run.Error = "run deadline exceeded"
	} else {
		run.State = "completed"
	}
	finished := time.Now().UTC()
	run.FinishedAt = &finished
	_ = s.Store.SaveRun(context.Background(), run)
	s.completed.Add(1)
}

func devicesForShard(devices []model.Device, index, shardSize int) []model.Device {
	start := index * shardSize
	if start >= len(devices) {
		return nil
	}
	end := start + shardSize
	if end > len(devices) {
		end = len(devices)
	}
	return devices[start:end]
}

func applySuite(suite model.Suite, results []model.TaskResult, baseline map[string]model.TaskResult) []model.TaskResult {
	byKey := map[string]model.TaskResult{}
	for _, r := range results {
		byKey[r.DeviceID+"\x00"+r.Command] = r
	}
	devices := map[string]model.TaskResult{}
	for _, r := range results {
		devices[r.DeviceID] = r
	}
	out := make([]model.TaskResult, 0, len(devices)*len(suite.Checks))
	for deviceID, seed := range devices {
		for _, check := range suite.Checks {
			r, ok := byKey[deviceID+"\x00"+check.Command]
			if !ok {
				r = seed
				r.Command = check.Command
				r.State = "unsupported"
				r.Output = ""
				r.Parsed = nil
			}
			if previous, exists := baseline[deviceID+"\x00"+check.Command]; exists {
				r.Baseline = previous.Parsed
			}
			o := validationengine.Evaluate(check, r)
			r.TaskID = r.TaskID + "-" + check.ID
			r.Validation = &o
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DeviceName == out[j].DeviceName {
			return out[i].Validation.CheckID < out[j].Validation.CheckID
		}
		return out[i].DeviceName < out[j].DeviceName
	})
	return out
}
func unique(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
func id(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
func (s *Service) Metrics() (uint64, uint64) { return s.admitted.Load(), s.completed.Load() }

func (s *Service) ReplaceValidationSuites(suites []model.Suite, revision string) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.Suites = append([]model.Suite(nil), suites...)
	s.validationRevision = revision
}

func (s *Service) ValidationSuites() ([]model.Suite, string) {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	revision := s.validationRevision
	if revision == "" {
		revision = "built-in"
	}
	return append([]model.Suite(nil), s.Suites...), revision
}

func (s *Service) SetOutputFSMRevision(revision string) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.outputFSMRevision = revision
}

func (s *Service) OutputFSMState() (bool, string) {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	revision := s.outputFSMRevision
	if revision == "" {
		revision = "built-in"
	}
	return revision != "built-in", revision
}

func (s *Service) CancelRun(ctx context.Context, id string) (model.Run, error) {
	run, err := s.Store.GetRun(ctx, id)
	if err != nil {
		return run, err
	}
	if run.State == "completed" || run.State == "failed" || run.State == "cancelled" {
		return run, nil
	}
	if value, ok := s.cancels.Load(id); ok {
		control := value.(*runControl)
		control.user.Store(true)
		control.cancel()
	}
	run.State = "cancelling"
	if err = s.Store.SaveRun(ctx, run); err != nil {
		return run, err
	}
	return run, nil
}
