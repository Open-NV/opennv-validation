package validation

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/open-nv/opennv-validation/backend/internal/model"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const (
	maxConditionDepth = 20
	maxConditionNodes = 1000
	maxEvidenceBytes  = 4 << 20
	maxScriptBytes    = 64 << 10
	maxScriptNodes    = 256
	maxScriptDepth    = 64
)

type conditionState string

const (
	statePassed  conditionState = "passed"
	stateFailed  conditionState = "failed"
	stateUnknown conditionState = "unknown"
	stateError   conditionState = "error"
)

type conditionResult struct {
	state   conditionState
	message string
}

func Evaluate(check model.Check, result model.TaskResult) model.Outcome {
	out := model.Outcome{CheckID: check.ID, Severity: check.Severity, Expected: check.Expected}
	if out.Severity == "" {
		out.Severity = "warning"
	}
	if result.State != "succeeded" {
		if check.EmptyPolicy == "skip" {
			out.State = "skipped"
		} else if check.EmptyPolicy == "unknown" {
			out.State = "unknown"
		} else {
			out.State = "failed"
		}
		out.Message = "command evidence unavailable"
		return out
	}
	if check.Condition != nil {
		evaluation, err := evaluateConditionWithEvidence(*check.Condition, result.Parsed, result.Baseline)
		if len(result.Baseline) > 0 {
			out.Actual = map[string]any{"current": result.Parsed, "baseline": result.Baseline}
		} else {
			out.Actual = result.Parsed
		}
		if err != nil {
			out.State = "error"
			out.Message = err.Error()
			return out
		}
		out.State = string(evaluation.state)
		out.Message = evaluation.message
		if out.Message == "" {
			out.Message = "condition " + out.State
		}
		return out
	}
	actual, ok := path(result.Parsed, check.Path)
	if check.Path == "" {
		actual = result.Output
		ok = result.Output != ""
	}
	out.Actual = actual
	if !ok || actual == nil {
		if check.EmptyPolicy == "skip" {
			out.State = "skipped"
		} else if check.EmptyPolicy == "unknown" {
			out.State = "unknown"
		} else {
			out.State = "failed"
		}
		out.Message = "value missing"
		return out
	}
	pass := false
	switch check.Assert {
	case "equals":
		pass = equal(actual, check.Expected)
	case "not_equals":
		pass = !equal(actual, check.Expected)
	case "contains":
		pass = strings.Contains(strings.ToLower(fmt.Sprint(actual)), strings.ToLower(fmt.Sprint(check.Expected)))
	case "not_contains":
		pass = !strings.Contains(strings.ToLower(fmt.Sprint(actual)), strings.ToLower(fmt.Sprint(check.Expected)))
	case "exists", "not_empty":
		pass = !reflect.ValueOf(actual).IsZero()
	case "count":
		v := reflect.ValueOf(actual)
		pass = (v.Kind() == reflect.Slice || v.Kind() == reflect.Array || v.Kind() == reflect.Map || v.Kind() == reflect.String) && equal(v.Len(), check.Expected)
	case "range":
		value, vok := number(actual)
		bounds, bok := check.Expected.([]any)
		if bok && len(bounds) == 2 {
			low, lok := number(bounds[0])
			high, hok := number(bounds[1])
			pass = vok && lok && hok && value >= low && value <= high
		}
	case "starlark":
		var err error
		pass, err = evalStarlark(check.Script, actual, check.Expected, result.Parsed)
		if err != nil {
			out.State = "error"
			out.Message = err.Error()
			return out
		}
	default:
		out.State = "error"
		out.Message = "unsupported assertion: " + check.Assert
		return out
	}
	if pass {
		out.State = "passed"
		out.Message = "assertion passed"
	} else {
		out.State = "failed"
		out.Message = "assertion failed"
	}
	return out
}

func path(value any, field string) (any, bool) {
	if field == "" {
		return value, value != nil
	}
	current := value
	for _, key := range strings.Split(field, ".") {
		switch object := current.(type) {
		case map[string]any:
			var ok bool
			current, ok = object[key]
			if !ok {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return current, true
}

func equal(a, b any) bool          { return strings.EqualFold(fmt.Sprint(a), fmt.Sprint(b)) }
func number(v any) (float64, bool) { n, e := strconv.ParseFloat(fmt.Sprint(v), 64); return n, e == nil }

// EvaluateCondition preserves the v1alpha1 boolean API for callers that only
// have a current observation. Unknown evidence is fail-closed and therefore
// returned as false. Use EvaluateConditionWithEvidence when the distinction
// between failed and unknown is required.
func EvaluateCondition(condition model.Condition, observation map[string]any) (bool, error) {
	result, err := evaluateConditionWithEvidence(condition, observation, nil)
	return err == nil && result.state == statePassed, err
}

// EvaluateConditionWithEvidence evaluates current and optional baseline
// observations and returns passed, failed, or unknown. Definition/runtime
// faults are returned as errors rather than being confused with evidence.
func EvaluateConditionWithEvidence(condition model.Condition, current, baseline map[string]any) (string, error) {
	result, err := evaluateConditionWithEvidence(condition, current, baseline)
	return string(result.state), err
}

func evaluateConditionWithEvidence(condition model.Condition, current, baseline map[string]any) (conditionResult, error) {
	nodes := 0
	return evaluateCondition(condition, current, baseline, 0, &nodes)
}

func evaluateCondition(condition model.Condition, current, baseline map[string]any, depth int, nodes *int) (conditionResult, error) {
	(*nodes)++
	if depth > maxConditionDepth || *nodes > maxConditionNodes {
		return conditionResult{state: stateError}, fmt.Errorf("condition exceeds depth or node limit")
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
	}
	if condition.Exact != nil {
		kinds++
	}
	if condition.Diff != nil {
		kinds++
	}
	if condition.Deviation != nil {
		kinds++
	}
	if condition.Custom != nil {
		kinds++
	}
	if kinds != 1 {
		return conditionResult{state: stateError}, fmt.Errorf("condition node must contain exactly one condition kind")
	}
	if len(condition.All) > 0 {
		aggregate := conditionResult{state: statePassed, message: "all conditions passed"}
		for _, child := range condition.All {
			result, err := evaluateCondition(child, current, baseline, depth+1, nodes)
			if err != nil {
				return conditionResult{state: stateError}, err
			}
			if result.state == stateFailed {
				aggregate = conditionResult{state: stateFailed, message: result.message}
			} else if result.state == stateUnknown && aggregate.state == statePassed {
				aggregate = conditionResult{state: stateUnknown, message: result.message}
			}
		}
		return aggregate, nil
	}
	if len(condition.Any) > 0 {
		aggregate := conditionResult{state: stateFailed, message: "all alternatives failed"}
		for _, child := range condition.Any {
			result, err := evaluateCondition(child, current, baseline, depth+1, nodes)
			if err != nil {
				return conditionResult{state: stateError}, err
			}
			if result.state == statePassed {
				aggregate = conditionResult{state: statePassed, message: "an alternative passed"}
			} else if result.state == stateUnknown && aggregate.state == stateFailed {
				aggregate = conditionResult{state: stateUnknown, message: result.message}
			}
		}
		return aggregate, nil
	}
	if condition.Not != nil {
		result, err := evaluateCondition(*condition.Not, current, baseline, depth+1, nodes)
		if err != nil {
			return conditionResult{state: stateError}, err
		}
		switch result.state {
		case statePassed:
			return conditionResult{state: stateFailed, message: "negated condition passed"}, nil
		case stateFailed:
			return conditionResult{state: statePassed, message: "negated condition failed"}, nil
		default:
			return result, nil
		}
	}
	if condition.Assertion != nil {
		return evaluateAssertion(*condition.Assertion, current)
	}
	if condition.Exact != nil {
		return evaluateExact(*condition.Exact, current)
	}
	if condition.Diff != nil {
		return evaluateDiff(*condition.Diff, current, baseline)
	}
	if condition.Deviation != nil {
		return evaluateDeviation(*condition.Deviation, current, baseline)
	}
	return evaluateCustom(*condition.Custom, current, baseline)
}

func evaluateAssertion(assertion model.Assertion, observation map[string]any) (conditionResult, error) {
	actual, exists := path(observation, assertion.Path)
	if assertion.Operator == "exists" {
		wanted, ok := assertion.Expected.(bool)
		if !ok {
			return conditionResult{state: stateError}, fmt.Errorf("exists expected value must be boolean")
		}
		return leafResult(exists == wanted, assertion.Message), nil
	}
	if !exists {
		return conditionResult{state: stateFailed, message: assertion.Message}, nil
	}
	var passed bool
	switch assertion.Operator {
	case "eq":
		passed = typedEqual(actual, assertion.Expected)
	case "ne":
		passed = !typedEqual(actual, assertion.Expected)
	case "gt", "gte", "lt", "lte":
		a, aok := number(actual)
		b, bok := number(assertion.Expected)
		if !aok || !bok {
			return conditionResult{state: stateFailed, message: assertion.Message}, nil
		}
		switch assertion.Operator {
		case "gt":
			passed = a > b
		case "gte":
			passed = a >= b
		case "lt":
			passed = a < b
		default:
			passed = a <= b
		}
	case "contains", "not_contains":
		passed = contains(actual, assertion.Expected)
		if assertion.Operator == "not_contains" {
			passed = !passed
		}
	case "in", "not_in":
		passed = contains(assertion.Expected, actual)
		if assertion.Operator == "not_in" {
			passed = !passed
		}
	case "regex":
		pattern, ok := assertion.Expected.(string)
		if !ok || len(pattern) > 1024 {
			return conditionResult{state: stateError}, fmt.Errorf("regex pattern must be a string no longer than 1024 bytes")
		}
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return conditionResult{state: stateError}, fmt.Errorf("invalid regex: %w", err)
		}
		text, ok := actual.(string)
		passed = ok && compiled.MatchString(text)
	default:
		return conditionResult{state: stateError}, fmt.Errorf("unsupported condition operator %q", assertion.Operator)
	}
	return leafResult(passed, assertion.Message), nil
}

func leafResult(passed bool, message string) conditionResult {
	if passed {
		return conditionResult{state: statePassed, message: message}
	}
	return conditionResult{state: stateFailed, message: message}
}

func evaluateExact(exact model.Exact, current map[string]any) (conditionResult, error) {
	actual, exists := path(current, exact.Path)
	if !exists {
		return conditionResult{state: stateUnknown, message: "current evidence missing: " + exact.Path}, nil
	}
	return leafResult(typedEqual(actual, exact.Expected), exact.Message), nil
}

func evaluateDiff(diff model.Diff, current, baseline map[string]any) (conditionResult, error) {
	if len(baseline) == 0 {
		return conditionResult{state: stateUnknown, message: "baseline evidence unavailable"}, nil
	}
	baselinePath := diff.BaselinePath
	if baselinePath == "" {
		baselinePath = diff.Path
	}
	after, afterOK := path(current, diff.Path)
	before, beforeOK := path(baseline, baselinePath)
	if !afterOK || !beforeOK {
		return conditionResult{state: stateUnknown, message: "baseline or current diff evidence missing"}, nil
	}
	var passed bool
	switch diff.Operator {
	case "unchanged":
		passed = typedEqual(after, before)
	case "changed":
		passed = !typedEqual(after, before)
	case "increased", "decreased", "not_increased", "not_decreased":
		afterNumber, afterNumeric := number(after)
		beforeNumber, beforeNumeric := number(before)
		if !afterNumeric || !beforeNumeric || math.IsNaN(afterNumber) || math.IsInf(afterNumber, 0) ||
			math.IsNaN(beforeNumber) || math.IsInf(beforeNumber, 0) {
			return conditionResult{state: stateError}, fmt.Errorf("diff %s requires numeric evidence", diff.Operator)
		}
		switch diff.Operator {
		case "increased":
			passed = afterNumber > beforeNumber
		case "decreased":
			passed = afterNumber < beforeNumber
		case "not_increased":
			passed = afterNumber <= beforeNumber
		default:
			passed = afterNumber >= beforeNumber
		}
	default:
		return conditionResult{state: stateError}, fmt.Errorf("unsupported diff operator %q", diff.Operator)
	}
	return leafResult(passed, diff.Message), nil
}

func evaluateDeviation(deviation model.Deviation, current, baseline map[string]any) (conditionResult, error) {
	if len(baseline) == 0 {
		return conditionResult{state: stateUnknown, message: "baseline evidence unavailable"}, nil
	}
	if deviation.TolerancePercent < 0 || deviation.TolerancePercent > 1_000_000 ||
		math.IsNaN(deviation.TolerancePercent) || math.IsInf(deviation.TolerancePercent, 0) {
		return conditionResult{state: stateError}, fmt.Errorf("deviation tolerance_percent must be a finite non-negative number")
	}
	baselinePath := deviation.BaselinePath
	if baselinePath == "" {
		baselinePath = deviation.Path
	}
	after, afterOK := path(current, deviation.Path)
	before, beforeOK := path(baseline, baselinePath)
	if !afterOK || !beforeOK {
		return conditionResult{state: stateUnknown, message: "baseline or current deviation evidence missing"}, nil
	}
	afterNumber, afterNumeric := number(after)
	beforeNumber, beforeNumeric := number(before)
	if !afterNumeric || !beforeNumeric || math.IsNaN(afterNumber) || math.IsInf(afterNumber, 0) ||
		math.IsNaN(beforeNumber) || math.IsInf(beforeNumber, 0) {
		return conditionResult{state: stateError}, fmt.Errorf("deviation requires numeric evidence")
	}
	change := 0.0
	if beforeNumber == 0 {
		if afterNumber != 0 {
			return conditionResult{state: stateError}, fmt.Errorf("percentage deviation is undefined for a zero baseline")
		}
	} else {
		change = (afterNumber - beforeNumber) / math.Abs(beforeNumber) * 100
	}
	var passed bool
	switch deviation.Operator {
	case "within":
		passed = math.Abs(change) <= deviation.TolerancePercent
	case "outside":
		passed = math.Abs(change) > deviation.TolerancePercent
	case "increase_lte":
		passed = change <= deviation.TolerancePercent
	case "decrease_lte":
		passed = change >= -deviation.TolerancePercent
	default:
		return conditionResult{state: stateError}, fmt.Errorf("unsupported deviation operator %q", deviation.Operator)
	}
	return leafResult(passed, deviation.Message), nil
}

func evaluateCustom(custom model.Custom, current, baseline map[string]any) (conditionResult, error) {
	if len(custom.Inputs) == 0 || len(custom.Inputs) > 128 {
		return conditionResult{state: stateError}, fmt.Errorf("custom condition must declare 1-128 inputs")
	}
	currentProjection, ok := projectEvidence(current, custom.Inputs)
	if !ok {
		return conditionResult{state: stateUnknown, message: "declared current custom evidence missing"}, nil
	}
	var baselineProjection map[string]any
	if custom.RequiresBaseline {
		if len(baseline) == 0 {
			return conditionResult{state: stateUnknown, message: "baseline evidence unavailable"}, nil
		}
		baselineProjection, ok = projectEvidence(baseline, custom.Inputs)
		if !ok {
			return conditionResult{state: stateUnknown, message: "declared baseline custom evidence missing"}, nil
		}
	}
	encoded, err := json.Marshal(map[string]any{"current": currentProjection, "baseline": baselineProjection})
	if err != nil || len(encoded) > maxEvidenceBytes {
		return conditionResult{state: stateError}, fmt.Errorf("custom evidence exceeds safe serialization limit")
	}
	passed, err := evalStarlarkExpression(custom.Script, starlark.StringDict{
		"current":  toValue(currentProjection),
		"baseline": toValue(baselineProjection),
	})
	if err != nil {
		return conditionResult{state: stateError}, err
	}
	return leafResult(passed, custom.Message), nil
}

func projectEvidence(source map[string]any, inputs []string) (map[string]any, bool) {
	projected := map[string]any{}
	for _, input := range inputs {
		value, ok := path(source, input)
		if !ok {
			return nil, false
		}
		parts := strings.Split(input, ".")
		current := projected
		for _, part := range parts[:len(parts)-1] {
			next, ok := current[part].(map[string]any)
			if !ok {
				next = map[string]any{}
				current[part] = next
			}
			current = next
		}
		current[parts[len(parts)-1]] = value
	}
	return projected, true
}

func typedEqual(a, b any) bool {
	if an, aok := number(a); aok {
		if bn, bok := number(b); bok {
			return an == bn
		}
	}
	return reflect.DeepEqual(a, b)
}

func contains(container, item any) bool {
	if text, ok := container.(string); ok {
		return strings.Contains(text, fmt.Sprint(item))
	}
	v := reflect.ValueOf(container)
	if !v.IsValid() {
		return false
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if typedEqual(v.Index(i).Interface(), item) {
				return true
			}
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			if typedEqual(key.Interface(), item) {
				return true
			}
		}
	}
	return false
}

func evalStarlark(script string, actual, expected any, parsed map[string]any) (bool, error) {
	return evalStarlarkExpression(script, starlark.StringDict{
		"actual":   toValue(actual),
		"expected": toValue(expected),
		"parsed":   toValue(parsed),
		"current":  toValue(parsed),
		"baseline": starlark.None,
	})
}

func evalStarlarkExpression(script string, predeclared starlark.StringDict) (bool, error) {
	if len(script) == 0 || len(script) > maxScriptBytes {
		return false, fmt.Errorf("starlark expression must be 1-64KiB")
	}
	if err := validateStarlarkExpression(script); err != nil {
		return false, err
	}
	thread := &starlark.Thread{
		Name:  "validation",
		Print: func(_ *starlark.Thread, _ string) {},
		Load: func(_ *starlark.Thread, _ string) (starlark.StringDict, error) {
			return nil, fmt.Errorf("starlark load is disabled")
		},
	}
	thread.SetMaxExecutionSteps(100000)
	globals, err := starlark.ExecFile(thread, "validation.star", script, predeclared)
	if err != nil {
		return false, fmt.Errorf("starlark: %w", err)
	}
	value, ok := globals["result"]
	if !ok {
		return false, fmt.Errorf("starlark must assign boolean result")
	}
	b, ok := value.(starlark.Bool)
	if !ok {
		return false, fmt.Errorf("starlark result must be boolean")
	}
	return bool(b), nil
}

// validateStarlarkExpression intentionally permits a small, auditable subset
// of Starlark: one `result = <expression>` assignment with literals, projected
// evidence indexing, boolean/comparison operators, and bounded arithmetic.
// Calls, loads, loops, comprehensions, functions, mutation, multiplication,
// collections, attributes, and slices are rejected before execution.
func validateStarlarkExpression(script string) error {
	file, err := syntax.Parse("validation.star", script, 0)
	if err != nil {
		return fmt.Errorf("starlark syntax: %w", err)
	}
	if len(file.Stmts) != 1 {
		return fmt.Errorf("starlark must contain exactly one result assignment")
	}
	assignment, ok := file.Stmts[0].(*syntax.AssignStmt)
	if !ok || assignment.Op != syntax.EQ {
		return fmt.Errorf("starlark must contain exactly one result assignment")
	}
	identifier, ok := assignment.LHS.(*syntax.Ident)
	if !ok || identifier.Name != "result" {
		return fmt.Errorf("starlark must assign its expression to result")
	}
	nodes := 0
	if err := validateStarlarkNode(assignment.RHS, 0, &nodes); err != nil {
		return fmt.Errorf("starlark expression rejected: %w", err)
	}
	return nil
}

// ValidateCustomScript allows repository loaders to reject an unsafe or
// malformed expression before a run reaches the evaluation hot path.
func ValidateCustomScript(script string) error {
	return validateStarlarkExpression(script)
}

func validateStarlarkNode(expression syntax.Expr, depth int, nodes *int) error {
	(*nodes)++
	if depth > maxScriptDepth || *nodes > maxScriptNodes {
		return fmt.Errorf("expression exceeds depth or node limit")
	}
	switch node := expression.(type) {
	case *syntax.Literal:
		return nil
	case *syntax.Ident:
		switch node.Name {
		case "current", "baseline", "actual", "expected", "parsed", "True", "False", "None":
			return nil
		default:
			return fmt.Errorf("identifier %q is not available", node.Name)
		}
	case *syntax.ParenExpr:
		return validateStarlarkNode(node.X, depth+1, nodes)
	case *syntax.IndexExpr:
		if err := validateStarlarkNode(node.X, depth+1, nodes); err != nil {
			return err
		}
		return validateStarlarkNode(node.Y, depth+1, nodes)
	case *syntax.UnaryExpr:
		if node.Op != syntax.NOT && node.Op != syntax.PLUS && node.Op != syntax.MINUS {
			return fmt.Errorf("unary operator %q is not allowed", node.Op)
		}
		return validateStarlarkNode(node.X, depth+1, nodes)
	case *syntax.BinaryExpr:
		switch node.Op {
		case syntax.AND, syntax.OR, syntax.EQL, syntax.NEQ, syntax.LT, syntax.GT,
			syntax.LE, syntax.GE, syntax.IN, syntax.NOT_IN, syntax.PLUS, syntax.MINUS,
			syntax.SLASH, syntax.SLASHSLASH, syntax.PERCENT:
		default:
			return fmt.Errorf("binary operator %q is not allowed", node.Op)
		}
		if err := validateStarlarkNode(node.X, depth+1, nodes); err != nil {
			return err
		}
		return validateStarlarkNode(node.Y, depth+1, nodes)
	case *syntax.CondExpr:
		if err := validateStarlarkNode(node.Cond, depth+1, nodes); err != nil {
			return err
		}
		if err := validateStarlarkNode(node.True, depth+1, nodes); err != nil {
			return err
		}
		return validateStarlarkNode(node.False, depth+1, nodes)
	default:
		return fmt.Errorf("%T is not allowed", expression)
	}
}

func toValue(v any) starlark.Value {
	if v == nil {
		return starlark.None
	}
	switch x := v.(type) {
	case string:
		return starlark.String(x)
	case bool:
		return starlark.Bool(x)
	case int:
		return starlark.MakeInt(x)
	case int64:
		return starlark.MakeInt64(x)
	case float64:
		return starlark.Float(x)
	case []any:
		values := make([]starlark.Value, len(x))
		for i, item := range x {
			values[i] = toValue(item)
		}
		return starlark.NewList(values)
	case map[string]any:
		d := starlark.NewDict(len(x))
		for k, item := range x {
			_ = d.SetKey(starlark.String(k), toValue(item))
		}
		d.Freeze()
		return d
	}
	raw, _ := json.Marshal(v)
	return starlark.String(raw)
}
