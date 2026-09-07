package packs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/open-nv/opennv-validation/backend/internal/model"
	validationengine "github.com/open-nv/opennv-validation/backend/internal/validation"
)

func TestLaunchPacks(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "validation-packs")
	if _, err := os.Stat(root); os.IsNotExist(err) {
		t.Skip("sibling validation-packs checkout unavailable")
	}
	suites, err := LoadValidationSuites(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(suites) != 8 {
		t.Fatalf("suites=%d", len(suites))
	}
	total := 0
	for _, suite := range suites {
		if len(suite.Checks) != 20 {
			t.Errorf("%s checks=%d", suite.Name, len(suite.Checks))
		}
		total += len(suite.Checks)
	}
	if total != 160 {
		t.Fatalf("checks=%d", total)
	}
	catalog, documents, err := LoadOutputFSM(filepath.Join("..", "..", "..", "..", "outputfsm-packs"))
	if err != nil {
		t.Fatal(err)
	}
	if len(documents) != 160 {
		t.Fatalf("definitions=%d", len(documents))
	}
	if len(catalog) != 8 {
		t.Fatalf("platforms=%d", len(catalog))
	}
	for platform, commands := range catalog {
		if len(commands) != 20 {
			t.Errorf("%s commands=%d", platform, len(commands))
		}
	}
}

func TestAdvancedValidationModesReachEngine(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "validation-packs")
	if _, err := os.Stat(root); os.IsNotExist(err) {
		t.Skip("sibling validation-packs checkout unavailable")
	}
	suites, err := LoadValidationSuites(root)
	if err != nil {
		t.Fatal(err)
	}
	modes := map[string]int{}
	var diffCheck *model.Check
	for suiteIndex := range suites {
		for checkIndex := range suites[suiteIndex].Checks {
			check := &suites[suiteIndex].Checks[checkIndex]
			modes[check.Mode]++
			if check.ID == "cisco_ios_show_ip_bgp_summary_health" {
				diffCheck = check
			}
		}
	}
	want := map[string]int{"current": 150, "exact": 2, "diff": 2, "deviation": 2, "custom": 2, "composite": 2}
	for mode, count := range want {
		if modes[mode] != count {
			t.Errorf("mode %s checks=%d want=%d", mode, modes[mode], count)
		}
	}
	if diffCheck == nil || diffCheck.Condition == nil || diffCheck.Condition.Diff == nil {
		t.Fatal("repository diff condition was not loaded into the engine model")
	}
	outcome := validationengine.Evaluate(*diffCheck, model.TaskResult{
		State:    "succeeded",
		Parsed:   map[string]any{"routing": map[string]any{"established_ratio_pct": 100.0}},
		Baseline: map[string]any{"routing": map[string]any{"established_ratio_pct": 95.0}},
	})
	if outcome.State != "passed" {
		t.Fatalf("loaded diff outcome=%#v", outcome)
	}
}

func TestInventoryRepositoryExampleLoads(t *testing.T) {
	examples := []struct {
		name              string
		path              []string
		id                string
		kind              string
		authRef           string
		platformMapping   string
		managementMapping string
	}{
		{name: "netbox", id: "netbox-lab", kind: "netbox", authRef: "env://NETBOX", platformMapping: "platform.slug", managementMapping: "primary_ip4.address"},
		{name: "nautobot", path: []string{"nautobot"}, id: "nautobot-lab", kind: "nautobot", authRef: "env://NAUTOBOT", platformMapping: "platform.network_driver", managementMapping: "primary_ip4.address"},
	}
	for _, example := range examples {
		t.Run(example.name, func(t *testing.T) {
			parts := append([]string{"..", "..", "..", "examples", "inventory-repository"}, example.path...)
			source, err := LoadInventorySource(filepath.Join(parts...))
			if err != nil {
				t.Fatal(err)
			}
			if source.ID != example.id || source.Kind != example.kind || source.AuthRef != example.authRef || source.AuthScheme != "token" {
				t.Fatalf("unexpected source: %#v", source)
			}
			if source.FieldMappings["platform"] != example.platformMapping || source.FieldMappings["managementAddress"] != example.managementMapping {
				t.Fatalf("unexpected field mappings: %#v", source.FieldMappings)
			}
		})
	}
}
