package memory

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// The weights can be set by name, for the recall evaluation (docs/recall-eval.md): the names are the fields of
// RecallWeights, matched without regard to case.

// WeightNames are the names of RecallWeights' fields, in the order of the struct.
func WeightNames() []string {
	t := reflect.TypeOf(RecallWeights{})
	names := make([]string, t.NumField())
	for i := range names {
		names[i] = t.Field(i).Name
	}
	return names
}

// With returns w with the named weights replaced. A count (Seeds, FullMax, ...) must be a whole number.
func (w RecallWeights) With(set map[string]float64) (RecallWeights, error) {
	v := reflect.ValueOf(&w).Elem()
	for name, val := range set {
		f := v.FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, name) })
		if !f.IsValid() {
			return w, fmt.Errorf("no recall weight named %q (have %s)", name, strings.Join(WeightNames(), ", "))
		}
		switch f.Kind() {
		case reflect.Float64:
			f.SetFloat(val)
		case reflect.Int:
			if val != math.Trunc(val) {
				return w, fmt.Errorf("recall weight %s is a count: %v is not a whole number", name, val)
			}
			f.SetInt(int64(val))
		default:
			return w, fmt.Errorf("recall weight %s has an unsupported type", name)
		}
	}
	return w, nil
}

// ParseWeights reads "Name=value,Name=value".
func ParseWeights(spec string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, part := range strings.Split(spec, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		name, raw, ok := strings.Cut(part, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, fmt.Errorf("weight %q is not name=value", part)
		}
		val, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, fmt.Errorf("weight %s: %w", name, err)
		}
		out[name] = val
	}
	return out, nil
}
