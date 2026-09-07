package packs

import (
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/open-nv/opennv-validation/backend/internal/model"
	validationengine "github.com/open-nv/opennv-validation/backend/internal/validation"
	"gopkg.in/yaml.v3"
)

const maxDefinitionBytes = 1 << 20

type validationDefinition struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		ID          string   `yaml:"id"`
		Title       string   `yaml:"title"`
		Description string   `yaml:"description"`
		License     string   `yaml:"license"`
		Severity    string   `yaml:"severity"`
		Tags        []string `yaml:"tags"`
	} `yaml:"metadata"`
	Spec struct {
		Platform        string           `yaml:"platform"`
		PlatformAliases []string         `yaml:"platform_aliases"`
		CommandID       string           `yaml:"command_id"`
		Command         string           `yaml:"command"`
		Mode            string           `yaml:"mode"`
		Selector        map[string]any   `yaml:"selector"`
		Condition       model.Condition  `yaml:"condition"`
		Fixtures        []map[string]any `yaml:"fixtures"`
	} `yaml:"spec"`
}

func LoadValidationSuites(root string) ([]model.Suite, error) {
	files, err := filepath.Glob(filepath.Join(root, "validations", "*", "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no validation definitions found below %s", root)
	}
	groups := map[string]*model.Suite{}
	for _, file := range files {
		var d validationDefinition
		if err = decodeFile(file, &d); err != nil {
			return nil, err
		}
		if d.APIVersion != "opennv.io/v1alpha1" || d.Kind != "Validation" {
			return nil, fmt.Errorf("%s: unsupported apiVersion or kind", file)
		}
		if d.Metadata.ID == "" || d.Spec.Platform == "" || d.Spec.Command == "" {
			return nil, fmt.Errorf("%s: id, platform, and command are required", file)
		}
		mode := d.Spec.Mode
		if mode == "" {
			mode = "current"
		}
		leafKinds := map[string]bool{}
		nodes := 0
		if err = validatePackCondition(d.Spec.Condition, 0, &nodes, leafKinds); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if err = validateMode(mode, leafKinds); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		suite := groups[d.Spec.Platform]
		if suite == nil {
			suite = &model.Suite{Name: d.Spec.Platform + "-health", Version: "1.0.0", Description: "Repository-driven launch health checks for " + d.Spec.Platform, Platforms: []string{d.Spec.Platform}}
			groups[d.Spec.Platform] = suite
		}
		suite.Checks = append(suite.Checks, model.Check{ID: d.Metadata.ID, Name: d.Metadata.Title, Command: d.Spec.Command, Mode: mode, Severity: d.Metadata.Severity, EmptyPolicy: "fail", Condition: &d.Spec.Condition})
	}
	out := make([]model.Suite, 0, len(groups))
	for _, suite := range groups {
		sort.Slice(suite.Checks, func(i, j int) bool { return suite.Checks[i].ID < suite.Checks[j].ID })
		out = append(out, *suite)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func validateMode(mode string, leafKinds map[string]bool) error {
	allowed := map[string]string{
		"current":   "assertion",
		"exact":     "exact",
		"diff":      "diff",
		"deviation": "deviation",
		"custom":    "custom",
	}
	if mode == "composite" {
		return nil
	}
	expected, ok := allowed[mode]
	if !ok {
		return fmt.Errorf("unsupported validation mode %q", mode)
	}
	if len(leafKinds) != 1 || !leafKinds[expected] {
		return fmt.Errorf("mode %q requires only %s condition leaves", mode, expected)
	}
	return nil
}

func validatePackCondition(condition model.Condition, depth int, nodes *int, leafKinds map[string]bool) error {
	(*nodes)++
	if depth > 20 || *nodes > 1000 {
		return fmt.Errorf("condition exceeds depth or node limit")
	}
	kinds := 0
	if len(condition.All) > 0 {
		kinds++
	}
	if len(condition.Any) > 0 {
		kinds++
	}
	if condition.Not != nil {
		kinds++
	}
	if condition.Assertion != nil {
		kinds++
		leafKinds["assertion"] = true
	}
	if condition.Exact != nil {
		kinds++
		leafKinds["exact"] = true
	}
	if condition.Diff != nil {
		kinds++
		leafKinds["diff"] = true
	}
	if condition.Deviation != nil {
		kinds++
		leafKinds["deviation"] = true
	}
	if condition.Custom != nil {
		kinds++
		leafKinds["custom"] = true
	}
	if kinds != 1 {
		return fmt.Errorf("condition node must contain exactly one condition kind")
	}
	for _, child := range condition.All {
		if err := validatePackCondition(child, depth+1, nodes, leafKinds); err != nil {
			return err
		}
	}
	for _, child := range condition.Any {
		if err := validatePackCondition(child, depth+1, nodes, leafKinds); err != nil {
			return err
		}
	}
	if condition.Not != nil {
		return validatePackCondition(*condition.Not, depth+1, nodes, leafKinds)
	}
	if condition.Assertion != nil {
		if condition.Assertion.Path == "" || condition.Assertion.Operator == "" {
			return fmt.Errorf("assertion path and operator are required")
		}
	}
	if condition.Exact != nil && condition.Exact.Path == "" {
		return fmt.Errorf("exact path is required")
	}
	if condition.Diff != nil {
		allowed := map[string]bool{"unchanged": true, "changed": true, "increased": true, "decreased": true, "not_increased": true, "not_decreased": true}
		if condition.Diff.Path == "" || !allowed[condition.Diff.Operator] {
			return fmt.Errorf("diff path and supported operator are required")
		}
	}
	if condition.Deviation != nil {
		allowed := map[string]bool{"within": true, "outside": true, "increase_lte": true, "decrease_lte": true}
		if condition.Deviation.Path == "" || condition.Deviation.TolerancePercent < 0 ||
			math.IsNaN(condition.Deviation.TolerancePercent) || math.IsInf(condition.Deviation.TolerancePercent, 0) ||
			condition.Deviation.TolerancePercent > 1_000_000 || !allowed[condition.Deviation.Operator] {
			return fmt.Errorf("deviation path, supported operator, and non-negative tolerance are required")
		}
	}
	if condition.Custom != nil {
		if len(condition.Custom.Inputs) == 0 || len(condition.Custom.Inputs) > 128 || condition.Custom.Script == "" || len(condition.Custom.Script) > 64<<10 {
			return fmt.Errorf("custom condition requires 1-128 inputs and a script no larger than 64KiB")
		}
		if err := validationengine.ValidateCustomScript(condition.Custom.Script); err != nil {
			return err
		}
	}
	return nil
}

type commandCatalog struct {
	APIVersion string         `yaml:"apiVersion"`
	Kind       string         `yaml:"kind"`
	Metadata   map[string]any `yaml:"metadata"`
	Platforms  []struct {
		ID       string   `yaml:"id"`
		Name     string   `yaml:"name"`
		Aliases  []string `yaml:"aliases"`
		Commands []struct {
			ID             string         `yaml:"id"`
			Command        string         `yaml:"command"`
			Aliases        []string       `yaml:"aliases"`
			Definition     string         `yaml:"definition"`
			ResultPaths    []string       `yaml:"result_paths"`
			ValidationHint map[string]any `yaml:"validation_hint"`
		} `yaml:"commands"`
	} `yaml:"platforms"`
}

// OutputFSMDocument is one catalog-referenced definition with its exact YAML
// bytes. Source always uses a clean repository-relative POSIX path so the
// document can be transported to independent execution services without
// changing its identity or digest.
type OutputFSMDocument struct {
	Source string `json:"source"`
	YAML   string `json:"yaml"`
}

type inventorySourceDefinition struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		ID   string `yaml:"id"`
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Kind           string            `yaml:"kind"`
		Endpoint       string            `yaml:"endpoint"`
		Query          string            `yaml:"query"`
		Variables      map[string]any    `yaml:"variables"`
		DataPath       string            `yaml:"data_path"`
		FieldMappings  map[string]string `yaml:"field_mappings"`
		CustomMappings map[string]string `yaml:"custom_mappings"`
		AuthRef        string            `yaml:"auth_ref"`
		AuthScheme     string            `yaml:"auth_scheme"`
	} `yaml:"spec"`
}

// LoadInventorySource loads the single declarative GraphQL source owned by an
// inventory repository. Secrets are never accepted; auth_ref remains an
// environment-backed reference validated by inventory.Service.
func LoadInventorySource(root string) (model.InventorySource, error) {
	var definition inventorySourceDefinition
	path := filepath.Join(root, "inventory-source.yaml")
	if err := decodeFile(path, &definition); err != nil {
		return model.InventorySource{}, err
	}
	if definition.APIVersion != "opennv.io/v1alpha1" || definition.Kind != "InventorySource" {
		return model.InventorySource{}, fmt.Errorf("inventory-source.yaml: unsupported apiVersion or kind")
	}
	if definition.Metadata.Name == "" {
		return model.InventorySource{}, fmt.Errorf("inventory-source.yaml: metadata.name is required")
	}
	return model.InventorySource{
		ID:             definition.Metadata.ID,
		Name:           definition.Metadata.Name,
		Kind:           definition.Spec.Kind,
		Endpoint:       definition.Spec.Endpoint,
		Query:          definition.Spec.Query,
		Variables:      definition.Spec.Variables,
		DataPath:       definition.Spec.DataPath,
		FieldMappings:  definition.Spec.FieldMappings,
		CustomMappings: definition.Spec.CustomMappings,
		AuthRef:        definition.Spec.AuthRef,
		AuthScheme:     definition.Spec.AuthScheme,
	}, nil
}

func LoadCommandCatalog(root string) (map[string][]string, error) {
	catalog, _, err := LoadOutputFSM(root)
	return catalog, err
}

// LoadOutputFSM validates the catalog and every referenced definition. It
// rejects path traversal, duplicate platform/command/source identities,
// symlinks, missing definitions, and unreferenced YAML under packs/ so a GitOps
// activation cannot silently publish a partial or ambiguous snapshot.
func LoadOutputFSM(root string) (map[string][]string, []OutputFSMDocument, error) {
	var c commandCatalog
	if err := decodeFile(filepath.Join(root, "catalog", "index.yaml"), &c); err != nil {
		return nil, nil, err
	}
	if c.APIVersion != "opennv.io/v1alpha1" || c.Kind != "OutputFSMCatalog" {
		return nil, nil, fmt.Errorf("catalog/index.yaml: unsupported apiVersion or kind")
	}
	out := map[string][]string{}
	documents := []OutputFSMDocument{}
	platforms := map[string]bool{}
	sources := map[string]bool{}
	identities := map[string]bool{}
	for _, platform := range c.Platforms {
		if platform.ID == "" || platforms[platform.ID] {
			return nil, nil, fmt.Errorf("catalog contains an empty or duplicate platform id %q", platform.ID)
		}
		platforms[platform.ID] = true
		for _, command := range platform.Commands {
			identity := platform.ID + "\x00" + command.Command
			if command.ID == "" || command.Command == "" || identities[identity] {
				return nil, nil, fmt.Errorf("platform %s contains an empty or duplicate command", platform.ID)
			}
			identities[identity] = true
			source := path.Clean(strings.ReplaceAll(command.Definition, "\\", "/"))
			if source == "." || source != command.Definition || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "../") || path.Ext(source) != ".yaml" {
				return nil, nil, fmt.Errorf("platform %s command %s has unsafe definition path %q", platform.ID, command.ID, command.Definition)
			}
			if sources[source] {
				return nil, nil, fmt.Errorf("definition %s is referenced more than once", source)
			}
			raw, err := readRegularFile(root, source)
			if err != nil {
				return nil, nil, err
			}
			sources[source] = true
			documents = append(documents, OutputFSMDocument{Source: source, YAML: string(raw)})
			out[platform.ID] = append(out[platform.ID], command.Command)
		}
		if len(out[platform.ID]) == 0 {
			return nil, nil, fmt.Errorf("platform %s has no commands", platform.ID)
		}
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("catalog contains no platforms")
	}
	definitionFiles, err := filepath.Glob(filepath.Join(root, "packs", "*", "commands", "*.yaml"))
	if err != nil {
		return nil, nil, err
	}
	if len(definitionFiles) != len(documents) {
		return nil, nil, fmt.Errorf("catalog references %d definitions but packs contains %d YAML definitions", len(documents), len(definitionFiles))
	}
	sort.Slice(documents, func(i, j int) bool { return documents[i].Source < documents[j].Source })
	return out, documents, nil
}

func readRegularFile(root, source string) ([]byte, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(absoluteRoot, filepath.FromSlash(source))
	relative, err := filepath.Rel(absoluteRoot, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("definition path %q escapes pack root", source)
	}
	current := absoluteRoot
	for _, component := range strings.Split(filepath.FromSlash(source), string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, statErr := os.Lstat(current)
		if statErr != nil {
			return nil, fmt.Errorf("definition %s: %w", source, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("definition %s traverses a forbidden symlink", source)
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("definition %s: %w", source, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxDefinitionBytes {
		return nil, fmt.Errorf("definition %s must be a regular file no larger than 1 MiB", source)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return nil, fmt.Errorf("definition %s: %w", source, err)
	}
	return raw, nil
}

func decodeFile(path string, dst any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() > maxDefinitionBytes {
		return fmt.Errorf("%s exceeds 1 MiB", path)
	}
	decoder := yaml.NewDecoder(io.LimitReader(file, maxDefinitionBytes+1))
	decoder.KnownFields(true)
	if err = decoder.Decode(dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
