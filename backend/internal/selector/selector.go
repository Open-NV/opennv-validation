package selector

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/open-nv/opennv-validation/backend/internal/model"
)

const maxDepth = 20
const maxNodes = 1000

func Validate(s model.Selector) error {
	nodes := 0
	return validate(s, 0, &nodes)
}

func validate(s model.Selector, depth int, nodes *int) error {
	*nodes++
	if depth > maxDepth || *nodes > maxNodes {
		return errors.New("selector exceeds depth or node limit")
	}
	kinds := 0
	if len(s.All) > 0 {
		kinds++
	}
	if len(s.Any) > 0 {
		kinds++
	}
	if s.Not != nil {
		kinds++
	}
	if s.Field != "" || s.Op != "" {
		kinds++
	}
	if kinds != 1 {
		return errors.New("each selector node must contain exactly one of all, any, not, or predicate")
	}
	children := s.All
	if len(s.Any) > 0 {
		children = s.Any
	}
	for _, child := range children {
		if err := validate(child, depth+1, nodes); err != nil {
			return err
		}
	}
	if s.Not != nil {
		return validate(*s.Not, depth+1, nodes)
	}
	if s.Field != "" {
		allowed := map[string]bool{"eq": true, "ne": true, "in": true, "not_in": true, "contains": true, "starts_with": true, "exists": true, "gt": true, "gte": true, "lt": true, "lte": true}
		if !allowed[s.Op] {
			return fmt.Errorf("unsupported selector operator %q", s.Op)
		}
	}
	return nil
}

func Match(s model.Selector, d model.Device) (bool, error) {
	if err := Validate(s); err != nil {
		return false, err
	}
	return match(s, d), nil
}

func Filter(s model.Selector, devices []model.Device) ([]model.Device, error) {
	if err := Validate(s); err != nil {
		return nil, err
	}
	out := make([]model.Device, 0, len(devices))
	for _, device := range devices {
		if match(s, device) {
			out = append(out, device)
		}
	}
	return out, nil
}

func match(s model.Selector, d model.Device) bool {
	if len(s.All) > 0 {
		for _, child := range s.All {
			if !match(child, d) {
				return false
			}
		}
		return true
	}
	if len(s.Any) > 0 {
		for _, child := range s.Any {
			if match(child, d) {
				return true
			}
		}
		return false
	}
	if s.Not != nil {
		return !match(*s.Not, d)
	}
	actual, exists := deviceValue(d, s.Field)
	switch s.Op {
	case "exists":
		wanted, ok := s.Value.(bool)
		if !ok {
			wanted = true
		}
		return exists == wanted
	case "eq":
		return equal(actual, s.Value)
	case "ne":
		return !equal(actual, s.Value)
	case "in", "not_in":
		found := false
		v := reflect.ValueOf(s.Value)
		if v.IsValid() && (v.Kind() == reflect.Slice || v.Kind() == reflect.Array) {
			for i := 0; i < v.Len(); i++ {
				if equal(actual, v.Index(i).Interface()) {
					found = true
					break
				}
			}
		}
		if s.Op == "not_in" {
			return !found
		}
		return found
	case "contains":
		if text, ok := actual.(string); ok {
			return strings.Contains(strings.ToLower(text), strings.ToLower(fmt.Sprint(s.Value)))
		}
		v := reflect.ValueOf(actual)
		if v.IsValid() && (v.Kind() == reflect.Slice || v.Kind() == reflect.Array) {
			for i := 0; i < v.Len(); i++ {
				if equal(v.Index(i).Interface(), s.Value) {
					return true
				}
			}
		}
		return false
	case "starts_with":
		return strings.HasPrefix(strings.ToLower(fmt.Sprint(actual)), strings.ToLower(fmt.Sprint(s.Value)))
	case "gt", "gte", "lt", "lte":
		a, aok := number(actual)
		b, bok := number(s.Value)
		if !aok || !bok {
			return false
		}
		switch s.Op {
		case "gt":
			return a > b
		case "gte":
			return a >= b
		case "lt":
			return a < b
		default:
			return a <= b
		}
	}
	return false
}

func deviceValue(d model.Device, path string) (any, bool) {
	switch path {
	case "id":
		return d.ID, true
	case "name":
		return d.Name, true
	case "platform":
		return d.Platform, true
	case "managementAddress":
		return d.ManagementAddress, true
	case "role":
		return d.Role, true
	case "site":
		return d.Site, true
	case "status":
		return d.Status, true
	case "osVersion":
		return d.OSVersion, d.OSVersion != ""
	case "imageFile":
		return d.ImageFile, d.ImageFile != ""
	case "vendor":
		return d.Vendor, d.Vendor != ""
	case "model":
		return d.Model, d.Model != ""
	case "serial":
		return d.Serial, d.Serial != ""
	case "tags":
		return d.Tags, true
	}
	if !strings.HasPrefix(path, "customFields.") {
		return nil, false
	}
	var current any = d.CustomFields
	for _, part := range strings.Split(strings.TrimPrefix(path, "customFields."), ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func equal(a, b any) bool {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		return ok && strings.EqualFold(av, bv)
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case int:
		if bv, ok := number(b); ok {
			return float64(av) == bv
		}
	case int64:
		if bv, ok := number(b); ok {
			return float64(av) == bv
		}
	case float64:
		if bv, ok := number(b); ok {
			return av == bv
		}
	}
	return reflect.DeepEqual(a, b)
}
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		value, err := n.Float64()
		return value, err == nil
	case string:
		value, err := strconv.ParseFloat(n, 64)
		return value, err == nil
	}
	return 0, false
}
