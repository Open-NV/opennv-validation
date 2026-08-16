package store

import (
	"context"

	"github.com/open-nv/opennv-validation/backend/internal/model"
)

type Store interface {
	ListDevices(context.Context) ([]model.Device, error)
	ReplaceDevices(context.Context, []model.Device) error
	SaveSnapshot(context.Context, model.Snapshot, []model.Device) error
	GetSnapshot(context.Context, string) (model.Snapshot, []model.Device, error)
	ListSnapshots(context.Context) ([]model.Snapshot, error)
	SaveRun(context.Context, model.Run) error
	GetRun(context.Context, string) (model.Run, error)
	GetRunByIdempotencyKey(context.Context, string) (model.Run, error)
	ListRuns(context.Context) ([]model.Run, error)
	SaveResults(context.Context, []model.TaskResult) error
	ListResults(context.Context, string) ([]model.TaskResult, error)
	ListResultsForDevices(context.Context, string, []string) ([]model.TaskResult, error)
	ListResultsPage(context.Context, string, int, int) ([]model.TaskResult, int64, error)
	ListRepositories(context.Context) ([]model.Repository, error)
	SaveRepository(context.Context, model.Repository) error
	ListInventorySources(context.Context) ([]model.InventorySource, error)
	GetInventorySource(context.Context, string) (model.InventorySource, error)
	SaveInventorySource(context.Context, model.InventorySource) error
	Close(context.Context) error
}
