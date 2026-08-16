package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Mongo struct {
	client *mongo.Client
	db     *mongo.Database
}

func NewMongo(ctx context.Context, uri, database string) (*Mongo, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}
	if err = client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, err
	}
	m := &Mongo{client: client, db: client.Database(database)}
	_, err = m.db.Collection("devices").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "id", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("runs").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "id", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("runs").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "idempotencyKey", Value: 1}}, Options: options.Index().SetUnique(true).SetSparse(true)})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("results").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "runId", Value: 1}, {Key: "taskId", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("results").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "runId", Value: 1}, {Key: "deviceId", Value: 1}, {Key: "command", Value: 1}}})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("repositories").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "id", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("inventory_sources").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "id", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("snapshots").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "id", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	_, err = m.db.Collection("snapshot_devices").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "snapshotId", Value: 1}, {Key: "device.id", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	return m, nil
}
func (m *Mongo) ListDevices(ctx context.Context) ([]model.Device, error) {
	cur, e := m.db.Collection("devices").Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if e != nil {
		return nil, e
	}
	defer cur.Close(ctx)
	var out []model.Device
	e = cur.All(ctx, &out)
	return out, e
}
func (m *Mongo) ReplaceDevices(ctx context.Context, v []model.Device) error {
	generation := time.Now().UTC().Format("20060102T150405.000000000")
	collection := m.db.Collection("devices")
	if len(v) == 0 {
		_, e := collection.DeleteMany(ctx, bson.D{})
		return e
	}
	operations := make([]mongo.WriteModel, 0, len(v))
	for _, device := range v {
		raw, err := bson.Marshal(device)
		if err != nil {
			return err
		}
		var document bson.M
		if err = bson.Unmarshal(raw, &document); err != nil {
			return err
		}
		document["_syncGeneration"] = generation
		operations = append(operations, mongo.NewReplaceOneModel().SetFilter(bson.M{"id": device.ID}).SetReplacement(document).SetUpsert(true))
	}
	if _, err := collection.BulkWrite(ctx, operations, options.BulkWrite().SetOrdered(false)); err != nil {
		return err
	}
	_, err := collection.DeleteMany(ctx, bson.M{"_syncGeneration": bson.M{"$ne": generation}})
	return err
}
func (m *Mongo) SaveSnapshot(ctx context.Context, snapshot model.Snapshot, devices []model.Device) error {
	var existing model.Snapshot
	err := m.db.Collection("snapshots").FindOne(ctx, bson.M{"id": snapshot.ID}).Decode(&existing)
	if err == nil {
		if existing.Revision != snapshot.Revision || existing.DeviceCount != snapshot.DeviceCount {
			return errors.New("immutable snapshot id already exists with different content")
		}
		return nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return err
	}
	collection := m.db.Collection("snapshot_devices")
	for start := 0; start < len(devices); start += 1000 {
		end := start + 1000
		if end > len(devices) {
			end = len(devices)
		}
		operations := make([]mongo.WriteModel, 0, end-start)
		for _, device := range devices[start:end] {
			document := bson.M{"snapshotId": snapshot.ID, "device": device}
			operations = append(operations, mongo.NewReplaceOneModel().SetFilter(bson.M{"snapshotId": snapshot.ID, "device.id": device.ID}).SetReplacement(document).SetUpsert(true))
		}
		if len(operations) > 0 {
			if _, err = collection.BulkWrite(ctx, operations, options.BulkWrite().SetOrdered(false)); err != nil {
				_, _ = collection.DeleteMany(context.Background(), bson.M{"snapshotId": snapshot.ID})
				return err
			}
		}
	}
	if _, err = m.db.Collection("snapshots").InsertOne(ctx, snapshot); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return m.SaveSnapshot(ctx, snapshot, devices)
		}
		_, _ = collection.DeleteMany(context.Background(), bson.M{"snapshotId": snapshot.ID})
		return err
	}
	return nil
}
func (m *Mongo) GetSnapshot(ctx context.Context, id string) (model.Snapshot, []model.Device, error) {
	var snapshot model.Snapshot
	if err := m.db.Collection("snapshots").FindOne(ctx, bson.M{"id": id}).Decode(&snapshot); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return snapshot, nil, ErrNotFound
		}
		return snapshot, nil, err
	}
	cur, err := m.db.Collection("snapshot_devices").Find(ctx, bson.M{"snapshotId": id}, options.Find().SetSort(bson.D{{Key: "device.name", Value: 1}}))
	if err != nil {
		return snapshot, nil, err
	}
	defer cur.Close(ctx)
	var rows []struct {
		Device model.Device `bson:"device"`
	}
	if err = cur.All(ctx, &rows); err != nil {
		return snapshot, nil, err
	}
	devices := make([]model.Device, len(rows))
	for i := range rows {
		devices[i] = rows[i].Device
	}
	if len(devices) != snapshot.DeviceCount {
		return snapshot, nil, fmt.Errorf("snapshot %s is incomplete: expected %d devices, found %d", id, snapshot.DeviceCount, len(devices))
	}
	return snapshot, devices, nil
}
func (m *Mongo) ListSnapshots(ctx context.Context) ([]model.Snapshot, error) {
	cur, err := m.db.Collection("snapshots").Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(1000))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var snapshots []model.Snapshot
	if err = cur.All(ctx, &snapshots); err != nil {
		return nil, err
	}
	return snapshots, nil
}
func (m *Mongo) SaveRun(ctx context.Context, r model.Run) error {
	_, e := m.db.Collection("runs").ReplaceOne(ctx, bson.M{"id": r.ID}, r, options.Replace().SetUpsert(true))
	return e
}
func (m *Mongo) GetRun(ctx context.Context, id string) (model.Run, error) {
	var r model.Run
	e := m.db.Collection("runs").FindOne(ctx, bson.M{"id": id}).Decode(&r)
	if errors.Is(e, mongo.ErrNoDocuments) {
		e = ErrNotFound
	}
	return r, e
}
func (m *Mongo) GetRunByIdempotencyKey(ctx context.Context, key string) (model.Run, error) {
	var r model.Run
	e := m.db.Collection("runs").FindOne(ctx, bson.M{"idempotencyKey": key}).Decode(&r)
	if errors.Is(e, mongo.ErrNoDocuments) {
		e = ErrNotFound
	}
	return r, e
}
func (m *Mongo) ListRuns(ctx context.Context) ([]model.Run, error) {
	cur, e := m.db.Collection("runs").Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(1000))
	if e != nil {
		return nil, e
	}
	defer cur.Close(ctx)
	var out []model.Run
	e = cur.All(ctx, &out)
	return out, e
}
func (m *Mongo) SaveResults(ctx context.Context, v []model.TaskResult) error {
	if len(v) == 0 {
		return nil
	}
	ops := make([]mongo.WriteModel, len(v))
	for i, r := range v {
		ops[i] = mongo.NewReplaceOneModel().SetFilter(bson.M{"runId": r.RunID, "taskId": r.TaskID}).SetReplacement(r).SetUpsert(true)
	}
	_, e := m.db.Collection("results").BulkWrite(ctx, ops)
	return e
}
func (m *Mongo) ListResults(ctx context.Context, id string) ([]model.TaskResult, error) {
	cur, e := m.db.Collection("results").Find(ctx, bson.M{"runId": id}, options.Find().SetSort(bson.D{{Key: "taskId", Value: 1}}))
	if e != nil {
		return nil, e
	}
	defer cur.Close(ctx)
	var out []model.TaskResult
	e = cur.All(ctx, &out)
	return out, e
}
func (m *Mongo) ListResultsForDevices(ctx context.Context, id string, deviceIDs []string) ([]model.TaskResult, error) {
	if len(deviceIDs) == 0 {
		return nil, nil
	}
	cur, err := m.db.Collection("results").Find(ctx, bson.M{"runId": id, "deviceId": bson.M{"$in": deviceIDs}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []model.TaskResult
	if err = cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
func (m *Mongo) ListResultsPage(ctx context.Context, id string, limit, offset int) ([]model.TaskResult, int64, error) {
	total, err := m.db.Collection("results").CountDocuments(ctx, bson.M{"runId": id})
	if err != nil {
		return nil, 0, err
	}
	cur, err := m.db.Collection("results").Find(ctx, bson.M{"runId": id}, options.Find().SetSort(bson.D{{Key: "taskId", Value: 1}}).SetSkip(int64(offset)).SetLimit(int64(limit)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var out []model.TaskResult
	if err = cur.All(ctx, &out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}
func (m *Mongo) ListRepositories(ctx context.Context) ([]model.Repository, error) {
	cur, e := m.db.Collection("repositories").Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if e != nil {
		return nil, e
	}
	defer cur.Close(ctx)
	var out []model.Repository
	e = cur.All(ctx, &out)
	return out, e
}
func (m *Mongo) SaveRepository(ctx context.Context, r model.Repository) error {
	_, e := m.db.Collection("repositories").ReplaceOne(ctx, bson.M{"id": r.ID}, r, options.Replace().SetUpsert(true))
	return e
}
func (m *Mongo) ListInventorySources(ctx context.Context) ([]model.InventorySource, error) {
	cur, e := m.db.Collection("inventory_sources").Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if e != nil {
		return nil, e
	}
	defer cur.Close(ctx)
	var out []model.InventorySource
	e = cur.All(ctx, &out)
	return out, e
}
func (m *Mongo) GetInventorySource(ctx context.Context, id string) (model.InventorySource, error) {
	var source model.InventorySource
	e := m.db.Collection("inventory_sources").FindOne(ctx, bson.M{"id": id}).Decode(&source)
	if errors.Is(e, mongo.ErrNoDocuments) {
		e = ErrNotFound
	}
	return source, e
}
func (m *Mongo) SaveInventorySource(ctx context.Context, source model.InventorySource) error {
	_, e := m.db.Collection("inventory_sources").ReplaceOne(ctx, bson.M{"id": source.ID}, source, options.Replace().SetUpsert(true))
	return e
}
func (m *Mongo) Close(ctx context.Context) error { return m.client.Disconnect(ctx) }
