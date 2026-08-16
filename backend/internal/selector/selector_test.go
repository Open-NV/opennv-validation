package selector

import (
	"testing"

	"github.com/open-nv/opennv-validation/backend/internal/model"
)

func TestNestedSelector(t *testing.T) {
	d := model.Device{Name: "chi-core-01", Platform: "cisco_iosxe", Role: "core", Site: "chi-dc1", Status: "active", Tags: []string{"critical"}, CustomFields: map[string]any{"region": "us-central"}}
	s := model.Selector{All: []model.Selector{
		{Field: "status", Op: "eq", Value: "active"},
		{Any: []model.Selector{{Field: "role", Op: "eq", Value: "edge"}, {Field: "tags", Op: "contains", Value: "critical"}}},
		{Not: &model.Selector{Field: "site", Op: "starts_with", Value: "lab-"}},
		{Field: "customFields.region", Op: "eq", Value: "us-central"},
	}}
	got, err := Match(s, d)
	if err != nil || !got {
		t.Fatalf("Match() = %v, %v", got, err)
	}
}

func TestSelectorRejectsAmbiguousAndDeep(t *testing.T) {
	if err := Validate(model.Selector{Field: "role", Op: "eq", Value: "core", All: []model.Selector{{Field: "site", Op: "eq", Value: "x"}}}); err == nil {
		t.Fatal("expected ambiguous selector error")
	}
	leaf := model.Selector{Field: "role", Op: "eq", Value: "core"}
	for i := 0; i < 25; i++ {
		leaf = model.Selector{Not: &leaf}
	}
	if err := Validate(leaf); err == nil {
		t.Fatal("expected depth error")
	}
}

func BenchmarkFilter100K(b *testing.B) {
	devices := make([]model.Device, 100000)
	for i := range devices {
		devices[i] = model.Device{ID: "device", Name: "edge", Platform: "cisco_iosxe", Role: []string{"core", "edge"}[i%2], Site: "dfw", Status: "active", CustomFields: map[string]any{"region": "us-central"}}
	}
	query := model.Selector{All: []model.Selector{{Field: "status", Op: "eq", Value: "active"}, {Field: "role", Op: "eq", Value: "core"}, {Field: "customFields.region", Op: "eq", Value: "us-central"}}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		matched, err := Filter(query, devices)
		if err != nil || len(matched) != 50000 {
			b.Fatal(err, len(matched))
		}
	}
}
