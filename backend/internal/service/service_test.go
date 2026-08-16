package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/demo"
	"github.com/open-nv/opennv-validation/backend/internal/execution"
	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/store"
)

type countingBackend struct {
	mu    sync.Mutex
	sizes []int
}

type shortBackend struct{}

func (shortBackend) Execute(context.Context, execution.Request) ([]model.TaskResult, error) {
	return nil, nil
}

type blockingBackend struct{}

type mixedOutcomeBackend struct{}

func (mixedOutcomeBackend) Execute(ctx context.Context, request execution.Request) ([]model.TaskResult, error) {
	results, err := (execution.Demo{}).Execute(ctx, request)
	if err == nil && len(results) > 0 {
		results[0].State = "unsupported"
		results[0].Output = ""
		results[0].Parsed = nil
	}
	return results, err
}

func (blockingBackend) Execute(ctx context.Context, _ execution.Request) ([]model.TaskResult, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (b *countingBackend) Execute(ctx context.Context, r execution.Request) ([]model.TaskResult, error) {
	b.mu.Lock()
	b.sizes = append(b.sizes, len(r.Devices))
	b.mu.Unlock()
	return (execution.Demo{}).Execute(ctx, r)
}

func TestCreateRunAndIdempotency(t *testing.T) {
	m := store.NewMemory(demo.Devices(), demo.Repositories())
	s := &Service{Store: m, Real: execution.Demo{}, Emulated: execution.Demo{}, Suites: demo.Suites(), Snapshots: demo.Snapshots()}
	req := model.RunRequest{Kind: "commands", Mode: "emulated", Selector: model.Selector{Field: "platform", Op: "eq", Value: "cisco_iosxe"}, Commands: []string{"show version"}}
	r, replayed, err := s.CreateRun(context.Background(), "key-1", req)
	if err != nil || replayed {
		t.Fatalf("create: %v replay=%v", err, replayed)
	}
	if r.TargetCount != 4 {
		t.Fatalf("targets=%d", r.TargetCount)
	}
	_, replayed, err = s.CreateRun(context.Background(), "key-1", req)
	if err != nil || !replayed {
		t.Fatalf("replay: %v replay=%v", err, replayed)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := m.GetRun(context.Background(), r.ID)
		if got.State == "completed" {
			results, _ := m.ListResults(context.Background(), r.ID)
			if len(results) != 4 {
				t.Fatalf("results=%d", len(results))
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run did not complete")
}

func TestValidationRun(t *testing.T) {
	m := store.NewMemory(demo.Devices(), nil)
	s := &Service{Store: m, Real: execution.Demo{}, Emulated: execution.Demo{}, Suites: demo.Suites()}
	r, _, err := s.CreateRun(context.Background(), "key-v", model.RunRequest{Kind: "validation", Mode: "emulated", Suite: "platform-health", Selector: model.Selector{Field: "platform", Op: "eq", Value: "f5_tmos"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := m.GetRun(context.Background(), r.ID)
		if got.State == "completed" {
			if got.TaskCount != 16 || got.FailedCount != 0 {
				t.Fatalf("run=%#v", got)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout")
}

func TestLargeRunIsSharded(t *testing.T) {
	m := store.NewMemory(demo.Devices(), nil)
	backend := &countingBackend{}
	s := &Service{Store: m, Real: backend, Emulated: backend, Suites: demo.Suites(), ShardSize: 7, ShardWorkers: 3}
	r, _, err := s.CreateRun(context.Background(), "sharded", model.RunRequest{Kind: "commands", Mode: "emulated", Selector: model.Selector{Field: "status", Op: "eq", Value: "active"}, Commands: []string{"show version"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := m.GetRun(context.Background(), r.ID)
		if got.State == "completed" {
			backend.mu.Lock()
			defer backend.mu.Unlock()
			if len(backend.sizes) != 5 {
				t.Fatalf("shards=%v", backend.sizes)
			}
			total := 0
			for _, size := range backend.sizes {
				if size > 7 {
					t.Fatalf("oversized shard=%d", size)
				}
				total += size
			}
			if total != 32 {
				t.Fatalf("sharded devices=%d", total)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout")
}

func TestValidationSuiteApplicabilityIntersectsSelector(t *testing.T) {
	m := store.NewMemory(demo.Devices(), nil)
	suite := model.Suite{Name: "ios-only", Version: "1", Platforms: []string{"cisco_ios"}, Checks: []model.Check{{ID: "version", Name: "version", Command: "show version", Assert: "not_empty", Path: "version"}}}
	s := &Service{Store: m, Emulated: execution.Demo{}, Suites: []model.Suite{suite}}
	run, _, err := s.CreateRun(context.Background(), "suite-platform-filter", model.RunRequest{Kind: "validation", Mode: "emulated", Suite: "ios-only", Selector: model.Selector{Field: "status", Op: "eq", Value: "active"}})
	if err != nil {
		t.Fatal(err)
	}
	if run.TargetCount != 4 || run.TaskCount != 4 {
		t.Fatalf("targets=%d tasks=%d", run.TargetCount, run.TaskCount)
	}
}

func TestRunUsesPinnedInventorySnapshot(t *testing.T) {
	all := demo.Devices()
	m := store.NewMemory(all, nil)
	pinned := []model.Device{all[0]}
	meta := model.Snapshot{ID: "inv-pinned", Source: "test", Revision: "sha256:pinned", DeviceCount: 1, CreatedAt: time.Now().UTC()}
	if err := m.SaveSnapshot(context.Background(), meta, pinned); err != nil {
		t.Fatal(err)
	}
	if err := m.ReplaceDevices(context.Background(), all[1:]); err != nil {
		t.Fatal(err)
	}
	s := &Service{Store: m, Emulated: execution.Demo{}, Suites: demo.Suites()}
	run, _, err := s.CreateRun(context.Background(), "pinned-run", model.RunRequest{Kind: "commands", Mode: "emulated", InventorySnapshot: "inv-pinned", Selector: model.Selector{Field: "status", Op: "eq", Value: "active"}, Commands: []string{"show version"}})
	if err != nil {
		t.Fatal(err)
	}
	if run.TargetCount != 1 || run.RevisionLock["inventory"] != "sha256:pinned" {
		t.Fatalf("run=%#v", run)
	}
	if _, _, err = s.CreateRun(context.Background(), "missing-snapshot", model.RunRequest{Kind: "commands", Mode: "emulated", InventorySnapshot: "missing", Selector: model.Selector{Field: "status", Op: "eq", Value: "active"}, Commands: []string{"show version"}}); err == nil {
		t.Fatal("expected unknown snapshot rejection")
	}
}

func TestIncompleteBackendResponseFailsClosed(t *testing.T) {
	m := store.NewMemory(demo.Devices(), nil)
	s := &Service{Store: m, Emulated: shortBackend{}, Suites: demo.Suites()}
	run, _, err := s.CreateRun(context.Background(), "short-backend", model.RunRequest{Kind: "commands", Mode: "emulated", Selector: model.Selector{Field: "platform", Op: "eq", Value: "cisco_ios"}, Commands: []string{"show version"}})
	if err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, run.ID, "failed")
	failed, _ := m.GetRun(context.Background(), run.ID)
	if !strings.Contains(failed.Error, "expected") {
		t.Fatalf("error=%q", failed.Error)
	}
}

func TestImmediateCancellationCannotBeLost(t *testing.T) {
	m := store.NewMemory(demo.Devices(), nil)
	s := &Service{Store: m, Emulated: blockingBackend{}, Suites: demo.Suites()}
	run, _, err := s.CreateRun(context.Background(), "cancel-race", model.RunRequest{Kind: "commands", Mode: "emulated", Selector: model.Selector{Field: "platform", Op: "eq", Value: "cisco_ios"}, Commands: []string{"show version"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CancelRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, run.ID, "cancelled")
}

func TestValidationRunProjectsExplicitBaselineEvidence(t *testing.T) {
	m := store.NewMemory(demo.Devices(), nil)
	suite := model.Suite{
		Name:      "diff-health",
		Version:   "1",
		Platforms: []string{"cisco_ios"},
		Checks: []model.Check{{
			ID:      "uptime-change",
			Name:    "uptime change",
			Command: "show version",
			Mode:    "diff",
			Condition: &model.Condition{Diff: &model.Diff{
				Path:     "uptime_seconds",
				Operator: "changed",
			}},
		}},
	}
	s := &Service{Store: m, Emulated: execution.Demo{}, Suites: []model.Suite{suite}}
	selector := model.Selector{Field: "platform", Op: "eq", Value: "cisco_ios"}
	baseline, _, err := s.CreateRun(context.Background(), "baseline-command", model.RunRequest{Kind: "commands", Mode: "emulated", Selector: selector, Commands: []string{"show version"}})
	if err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, baseline.ID, "completed")
	run, _, err := s.CreateRun(context.Background(), "diff-validation", model.RunRequest{Kind: "validation", Mode: "emulated", Suite: suite.Name, BaselineRun: baseline.ID, Selector: selector})
	if err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, run.ID, "completed")
	results, err := m.ListResults(context.Background(), run.ID)
	if err != nil || len(results) == 0 {
		t.Fatalf("results=%d err=%v", len(results), err)
	}
	for _, result := range results {
		if len(result.Baseline) == 0 {
			t.Fatalf("result %s is missing baseline evidence", result.TaskID)
		}
	}
	stored, _ := m.GetRun(context.Background(), run.ID)
	if stored.BaselineRun != baseline.ID || stored.RevisionLock["baselineRun"] != baseline.ID {
		t.Fatalf("baseline lineage was not persisted: %#v", stored)
	}
	if _, _, err = s.CreateRun(context.Background(), "missing-baseline", model.RunRequest{Kind: "validation", Mode: "emulated", Suite: suite.Name, BaselineRun: "missing", Selector: selector}); err == nil {
		t.Fatal("expected missing baseline rejection")
	}
}

func TestCommandRunKeepsUnsupportedSeparateFromFailures(t *testing.T) {
	m := store.NewMemory(demo.Devices(), nil)
	s := &Service{Store: m, Emulated: mixedOutcomeBackend{}, Suites: demo.Suites()}
	run, _, err := s.CreateRun(context.Background(), "mixed-outcomes", model.RunRequest{Kind: "commands", Mode: "emulated", Selector: model.Selector{Field: "platform", Op: "eq", Value: "cisco_ios"}, Commands: []string{"show version"}})
	if err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, run.ID, "completed")
	stored, _ := m.GetRun(context.Background(), run.ID)
	if stored.PassedCount != 3 || stored.UnsupportedCount != 1 || stored.FailedCount != 0 || stored.ErrorCount != 0 {
		t.Fatalf("outcome counts=%#v", stored)
	}
}

func waitForState(t *testing.T, m *store.Memory, id, wanted string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		run, _ := m.GetRun(context.Background(), id)
		if run.State == wanted {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	run, _ := m.GetRun(context.Background(), id)
	t.Fatalf("run state=%s, want %s", run.State, wanted)
}
