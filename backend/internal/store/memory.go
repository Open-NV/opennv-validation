package store

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/model"
)

var ErrNotFound = errors.New("not found")

type Memory struct {
	mu           sync.RWMutex
	devices      []model.Device
	runs         map[string]model.Run
	results      map[string][]model.TaskResult
	repositories map[string]model.Repository
	sources      map[string]model.InventorySource
	snapshots    map[string]model.Snapshot
	snapshotData map[string][]model.Device
}

func NewMemory(devices []model.Device, repositories []model.Repository) *Memory {
	r := map[string]model.Repository{}
	for _, repo := range repositories {
		r[repo.ID] = repo
	}
	m := &Memory{devices: append([]model.Device(nil), devices...), runs: map[string]model.Run{}, results: map[string][]model.TaskResult{}, repositories: r, sources: map[string]model.InventorySource{}, snapshots: map[string]model.Snapshot{}, snapshotData: map[string][]model.Device{}}
	if len(devices) > 0 {
		snapshot := model.Snapshot{ID: "demo-v1", Source: "Built-in demo inventory", Revision: "sha256:synthetic-demo-v1", DeviceCount: len(devices), Quality: "reconciled", CreatedAt: time.Now().UTC().Add(-18 * time.Hour)}
		m.snapshots[snapshot.ID] = snapshot
		m.snapshotData[snapshot.ID] = append([]model.Device(nil), devices...)
	}
	return m
}
func (m *Memory) ListDevices(context.Context) ([]model.Device, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.Device(nil), m.devices...), nil
}
func (m *Memory) ReplaceDevices(_ context.Context, v []model.Device) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices = append([]model.Device(nil), v...)
	return nil
}
func (m *Memory) SaveSnapshot(_ context.Context, snapshot model.Snapshot, devices []model.Device) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.snapshots[snapshot.ID]; ok {
		if existing.Revision != snapshot.Revision || existing.DeviceCount != snapshot.DeviceCount {
			return errors.New("immutable snapshot id already exists with different content")
		}
		return nil
	}
	m.snapshots[snapshot.ID] = snapshot
	m.snapshotData[snapshot.ID] = append([]model.Device(nil), devices...)
	return nil
}
func (m *Memory) GetSnapshot(_ context.Context, id string) (model.Snapshot, []model.Device, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snapshot, ok := m.snapshots[id]
	if !ok {
		return model.Snapshot{}, nil, ErrNotFound
	}
	return snapshot, append([]model.Device(nil), m.snapshotData[id]...), nil
}
func (m *Memory) ListSnapshots(context.Context) ([]model.Snapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Snapshot, 0, len(m.snapshots))
	for _, snapshot := range m.snapshots {
		out = append(out, snapshot)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (m *Memory) SaveRun(_ context.Context, r model.Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[r.ID] = r
	return nil
}
func (m *Memory) GetRun(_ context.Context, id string) (model.Run, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.runs[id]
	if !ok {
		return r, ErrNotFound
	}
	return r, nil
}
func (m *Memory) GetRunByIdempotencyKey(_ context.Context, key string) (model.Run, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.runs {
		if r.IdempotencyKey == key {
			return r, nil
		}
	}
	return model.Run{}, ErrNotFound
}
func (m *Memory) ListRuns(context.Context) ([]model.Run, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Run, 0, len(m.runs))
	for _, r := range m.runs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (m *Memory) SaveResults(_ context.Context, rs []model.TaskResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rs {
		m.results[r.RunID] = append(m.results[r.RunID], r)
	}
	return nil
}
func (m *Memory) ListResults(_ context.Context, id string) ([]model.TaskResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]model.TaskResult(nil), m.results[id]...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].DeviceName == out[j].DeviceName {
			if out[i].Command == out[j].Command {
				return out[i].TaskID < out[j].TaskID
			}
			return out[i].Command < out[j].Command
		}
		return out[i].DeviceName < out[j].DeviceName
	})
	return out, nil
}
func (m *Memory) ListResultsForDevices(_ context.Context, id string, deviceIDs []string) ([]model.TaskResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	wanted := make(map[string]bool, len(deviceIDs))
	for _, deviceID := range deviceIDs {
		wanted[deviceID] = true
	}
	out := []model.TaskResult{}
	for _, result := range m.results[id] {
		if wanted[result.DeviceID] {
			out = append(out, result)
		}
	}
	return out, nil
}
func (m *Memory) ListResultsPage(ctx context.Context, id string, limit, offset int) ([]model.TaskResult, int64, error) {
	all, err := m.ListResults(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if offset > len(all) {
		offset = len(all)
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], int64(len(all)), nil
}
func (m *Memory) ListRepositories(context.Context) ([]model.Repository, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Repository, 0, len(m.repositories))
	for _, r := range m.repositories {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (m *Memory) SaveRepository(_ context.Context, r model.Repository) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.repositories[r.ID] = r
	return nil
}
func (m *Memory) ListInventorySources(context.Context) ([]model.InventorySource, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.InventorySource, 0, len(m.sources))
	for _, source := range m.sources {
		out = append(out, source)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (m *Memory) GetInventorySource(_ context.Context, id string) (model.InventorySource, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	source, ok := m.sources[id]
	if !ok {
		return source, ErrNotFound
	}
	return source, nil
}
func (m *Memory) SaveInventorySource(_ context.Context, source model.InventorySource) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sources[source.ID] = source
	return nil
}
func (m *Memory) Close(context.Context) error { return nil }
