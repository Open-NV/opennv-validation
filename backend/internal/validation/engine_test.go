package validation

import (
	"github.com/open-nv/opennv-validation/backend/internal/model"
	"testing"
)

func TestAssertions(t *testing.T) {
	r := model.TaskResult{State: "succeeded", Parsed: map[string]any{"neighbors": 3.0, "state": "up"}}
	cases := []model.Check{{ID: "eq", Path: "state", Assert: "equals", Expected: "UP"}, {ID: "range", Path: "neighbors", Assert: "range", Expected: []any{2.0, 4.0}}, {ID: "star", Path: "neighbors", Assert: "starlark", Expected: 2.0, Script: "result = actual > expected"}}
	for _, c := range cases {
		if got := Evaluate(c, r); got.State != "passed" {
			t.Errorf("%s = %#v", c.ID, got)
		}
	}
}

func TestMissingFailsClosed(t *testing.T) {
	got := Evaluate(model.Check{ID: "missing", Path: "nope", Assert: "equals", Expected: "x"}, model.TaskResult{State: "succeeded", Parsed: map[string]any{}})
	if got.State != "failed" {
		t.Fatalf("state=%s", got.State)
	}
}

func TestNestedPackCondition(t *testing.T) {
	condition := model.Condition{All: []model.Condition{
		{Assertion: &model.Assertion{Path: "interfaces.down", Operator: "lte", Expected: 1}},
		{Any: []model.Condition{
			{Assertion: &model.Assertion{Path: "system.state", Operator: "eq", Expected: "up"}},
			{Assertion: &model.Assertion{Path: "system.maintenance", Operator: "eq", Expected: true}},
		}},
	}}
	passed, err := EvaluateCondition(condition, map[string]any{
		"interfaces": map[string]any{"down": 0},
		"system":     map[string]any{"state": "up"},
	})
	if err != nil || !passed {
		t.Fatalf("condition=%v err=%v", passed, err)
	}
	passed, err = EvaluateCondition(condition, map[string]any{
		"interfaces": map[string]any{"down": 4},
		"system":     map[string]any{"state": "up"},
	})
	if err != nil || passed {
		t.Fatalf("condition=%v err=%v", passed, err)
	}
}

func TestExactPassFailAndUnknown(t *testing.T) {
	check := model.Check{ID: "exact", Mode: "exact", Condition: &model.Condition{
		Exact: &model.Exact{Path: "system.oper_state", Expected: "up", Message: "state must be up"},
	}}
	for name, result := range map[string]struct {
		parsed map[string]any
		state  string
	}{
		"pass":    {map[string]any{"system": map[string]any{"oper_state": "up"}}, "passed"},
		"fail":    {map[string]any{"system": map[string]any{"oper_state": "down"}}, "failed"},
		"unknown": {map[string]any{}, "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			got := Evaluate(check, model.TaskResult{State: "succeeded", Parsed: result.parsed})
			if got.State != result.state {
				t.Fatalf("state=%s message=%s", got.State, got.Message)
			}
		})
	}
}

func TestDiffPassFailAndMissingBaselineUnknown(t *testing.T) {
	check := model.Check{ID: "bgp-diff", Mode: "diff", Condition: &model.Condition{
		Diff: &model.Diff{Path: "routing.established_ratio_pct", Operator: "not_decreased"},
	}}
	baseline := map[string]any{"routing": map[string]any{"established_ratio_pct": 95.0}}
	for name, result := range map[string]struct {
		current  float64
		baseline map[string]any
		state    string
	}{
		"pass":    {100, baseline, "passed"},
		"fail":    {80, baseline, "failed"},
		"unknown": {100, nil, "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			got := Evaluate(check, model.TaskResult{
				State:    "succeeded",
				Parsed:   map[string]any{"routing": map[string]any{"established_ratio_pct": result.current}},
				Baseline: result.baseline,
			})
			if got.State != result.state {
				t.Fatalf("state=%s message=%s", got.State, got.Message)
			}
		})
	}
}

func TestDeviationAndZeroBaselineError(t *testing.T) {
	check := model.Check{ID: "memory-deviation", Mode: "deviation", Condition: &model.Condition{
		Deviation: &model.Deviation{Path: "resources.memory_used_pct", Operator: "increase_lte", TolerancePercent: 20},
	}}
	for name, result := range map[string]struct {
		current  float64
		baseline float64
		state    string
	}{
		"pass":  {77, 70, "passed"},
		"fail":  {91, 70, "failed"},
		"error": {5, 0, "error"},
	} {
		t.Run(name, func(t *testing.T) {
			got := Evaluate(check, model.TaskResult{
				State:    "succeeded",
				Parsed:   map[string]any{"resources": map[string]any{"memory_used_pct": result.current}},
				Baseline: map[string]any{"resources": map[string]any{"memory_used_pct": result.baseline}},
			})
			if got.State != result.state {
				t.Fatalf("state=%s message=%s", got.State, got.Message)
			}
		})
	}
}

func TestBoundedCustomPassFailUnknownAndError(t *testing.T) {
	base := model.Custom{
		Inputs: []string{"resources.cpu_pct"},
		Script: `result = current["resources"]["cpu_pct"] <= 80`,
	}
	for name, test := range map[string]struct {
		custom model.Custom
		parsed map[string]any
		state  string
	}{
		"pass":    {base, map[string]any{"resources": map[string]any{"cpu_pct": 40}}, "passed"},
		"fail":    {base, map[string]any{"resources": map[string]any{"cpu_pct": 95}}, "failed"},
		"unknown": {base, map[string]any{}, "unknown"},
		"error": {
			model.Custom{Inputs: []string{"resources.cpu_pct"}, Script: `result = len(current["resources"]) > 0`},
			map[string]any{"resources": map[string]any{"cpu_pct": 40}},
			"error",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := Evaluate(model.Check{ID: name, Mode: "custom", Condition: &model.Condition{Custom: &test.custom}}, model.TaskResult{
				State: "succeeded", Parsed: test.parsed,
			})
			if got.State != test.state {
				t.Fatalf("state=%s message=%s", got.State, got.Message)
			}
		})
	}
}

func TestNestedUnknownCannotBeNegatedIntoPass(t *testing.T) {
	condition := model.Condition{Not: &model.Condition{Diff: &model.Diff{
		Path: "routing.peers_established", Operator: "decreased",
	}}}
	state, err := EvaluateConditionWithEvidence(condition, map[string]any{
		"routing": map[string]any{"peers_established": 10},
	}, nil)
	if err != nil || state != "unknown" {
		t.Fatalf("state=%s err=%v", state, err)
	}
}
