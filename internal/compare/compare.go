package compare

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"ferryshadow/internal/model"
)

type FieldDiff struct {
	Path  string   `json:"path"`
	Field string   `json:"field"`
	Kind  string   `json:"kind"`
	Old   any      `json:"old,omitempty"`
	New   any      `json:"new,omitempty"`
	Delta *float64 `json:"delta,omitempty"`
}

type Result struct {
	Match                  bool        `json:"match"`
	BothErrored            bool        `json:"both_errored"`
	OldErrorCategory       string      `json:"old_error_category,omitempty"`
	NewErrorCategory       string      `json:"new_error_category,omitempty"`
	ErrorCategoryMatch     bool        `json:"error_category_match"`
	Diffs                  []FieldDiff `json:"diffs,omitempty"`
	IgnoredNoiseFields     int         `json:"ignored_noise_fields"`
	IgnoredErrorTextFields int         `json:"ignored_error_text_fields"`
}

// ignoredPatterns are non-semantic fields. Matching is on normalized paths
// where every array index is represented as [].
var ignoredPatterns = []string{
	"request_id",
	"trace_id",
	"server_time",
	"processing_ms",
	"node",
	"noise",
	"*.trace_id",
	"data.quote_token",
	"data.generated_at",
	"data.cache_node",
	"data.snapshot_at",
	"data.refund_token",
	"data.calculated_at",
	"data.scanned_at",
	"data.device_id",
}

type comparator struct {
	diffs              []FieldDiff
	ignoredNoise       int
	ignoredErrorFields int
}

func Compare(oldResp, newResp *model.Response) Result {
	om := toGenericMap(oldResp)
	nm := toGenericMap(newResp)
	c := &comparator{}

	oldErr, oldHasErr := errorMap(om)
	newErr, newHasErr := errorMap(nm)

	switch {
	case oldHasErr && newHasErr:
		c.compareErrorCategories(oldErr, newErr)
	case oldHasErr != newHasErr:
		oldCat, newCat := "SUCCESS", "SUCCESS"
		if oldHasErr {
			oldCat = category(oldErr)
		}
		if newHasErr {
			newCat = category(newErr)
		}
		c.add("$outcome", "$outcome", "error_outcome", oldCat, newCat, nil)
	default:
		c.compareValue("", "", om, nm)
	}

	res := Result{
		Match:                  len(c.diffs) == 0,
		Diffs:                  c.diffs,
		IgnoredNoiseFields:     c.ignoredNoise,
		IgnoredErrorTextFields: c.ignoredErrorFields,
	}
	if oldHasErr && newHasErr {
		res.BothErrored = true
		res.OldErrorCategory = category(oldErr)
		res.NewErrorCategory = category(newErr)
		res.ErrorCategoryMatch = res.OldErrorCategory == res.NewErrorCategory
		res.Match = res.ErrorCategoryMatch
		if !res.ErrorCategoryMatch {
			// compareErrorCategories already added the field diff.
			res.Match = false
		}
	}
	return res
}

func toGenericMap(v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return map[string]any{}
	}
	return m
}

func errorMap(m map[string]any) (map[string]any, bool) {
	e, ok := m["error"].(map[string]any)
	return e, ok && e != nil
}

func category(e map[string]any) string {
	if e == nil {
		return "SUCCESS"
	}
	if c, ok := e["category"].(string); ok {
		return c
	}
	return "UNKNOWN_ERROR"
}

func (c *comparator) compareErrorCategories(oldErr, newErr map[string]any) {
	oldCat := category(oldErr)
	newCat := category(newErr)
	if oldCat != newCat {
		delta := 0.0
		c.add("error.category", "error.category", "value_mismatch", oldCat, newCat, &delta)
	}
	// The compatibility rule says: when both fail, compare category only.
	// Code/message/retryable text/envelope differences are intentionally ignored.
	c.ignoredErrorFields += nonCategoryLeafCount(oldErr)
}

func nonCategoryLeafCount(e map[string]any) int {
	if e == nil {
		return 0
	}
	n := 0
	for k, v := range e {
		if k == "category" {
			continue
		}
		n += leafCount(v)
	}
	return n
}

func leafCount(v any) int {
	switch x := v.(type) {
	case map[string]any:
		n := 0
		for _, child := range x {
			n += leafCount(child)
		}
		return n
	case []any:
		n := 0
		for _, child := range x {
			n += leafCount(child)
		}
		return n
	case nil:
		return 0
	default:
		return 1
	}
}

func (c *comparator) add(path, field, kind string, oldVal, newVal any, delta *float64) {
	c.diffs = append(c.diffs, FieldDiff{
		Path:  path,
		Field: field,
		Kind:  kind,
		Old:   oldVal,
		New:   newVal,
		Delta: delta,
	})
}

func (c *comparator) compareValue(display, norm string, oldVal, newVal any) {
	if isIgnoredNoise(norm) {
		if oldVal != nil {
			c.ignoredNoise += leafCount(oldVal)
		} else {
			c.ignoredNoise += leafCount(newVal)
		}
		return
	}

	if oldVal == nil || newVal == nil {
		if oldVal == nil && newVal == nil {
			return
		}
		kind := "added"
		if newVal == nil {
			kind = "removed"
		}
		c.add(display, norm, kind, oldVal, newVal, nil)
		return
	}

	om, oldIsMap := oldVal.(map[string]any)
	nm, newIsMap := newVal.(map[string]any)
	if oldIsMap || newIsMap {
		if !oldIsMap || !newIsMap {
			c.add(display, norm, "type_changed", oldVal, newVal, nil)
			return
		}
		c.compareMaps(display, norm, om, nm)
		return
	}

	os, oldIsSlice := oldVal.([]any)
	ns, newIsSlice := newVal.([]any)
	if oldIsSlice || newIsSlice {
		if !oldIsSlice || !newIsSlice {
			c.add(display, norm, "type_changed", oldVal, newVal, nil)
			return
		}
		c.compareSlices(display, norm, os, ns)
		return
	}

	if !scalarEqual(oldVal, newVal) {
		var delta *float64
		if d, ok := numericDelta(oldVal, newVal); ok {
			delta = &d
		}
		c.add(display, norm, "value_mismatch", oldVal, newVal, delta)
	}
}

func (c *comparator) compareMaps(display, norm string, oldMap, newMap map[string]any) {
	keys := make(map[string]struct{}, len(oldMap)+len(newMap))
	for k := range oldMap {
		keys[k] = struct{}{}
	}
	for k := range newMap {
		keys[k] = struct{}{}
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	for _, k := range sorted {
		childDisplay := joinMapPath(display, k)
		childNorm := joinMapPath(norm, k)
		ov, oo := oldMap[k]
		nv, no := newMap[k]
		if !oo {
			c.compareValue(childDisplay, childNorm, nil, nv)
			continue
		}
		if !no {
			c.compareValue(childDisplay, childNorm, ov, nil)
			continue
		}
		c.compareValue(childDisplay, childNorm, ov, nv)
	}
}

func joinMapPath(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

func (c *comparator) compareSlices(display, norm string, oldSlice, newSlice []any) {
	if len(oldSlice) != len(newSlice) {
		c.add(display, norm+"#length", "array_length", len(oldSlice), len(newSlice), nil)
	}
	n := len(oldSlice)
	if len(newSlice) < n {
		n = len(newSlice)
	}
	for i := 0; i < n; i++ {
		childDisplay := fmt.Sprintf("%s[%d]", display, i)
		childNorm := norm + "[]"
		c.compareValue(childDisplay, childNorm, oldSlice[i], newSlice[i])
	}
}

func scalarEqual(a, b any) bool {
	an, aok := toFloat(a)
	bn, bok := toFloat(b)
	if aok && bok {
		return an == bn
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func numericDelta(oldVal, newVal any) (float64, bool) {
	oldF, oldOK := toFloat(oldVal)
	newF, newOK := toFloat(newVal)
	if !oldOK || !newOK {
		return 0, false
	}
	return newF - oldF, true
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func isIgnoredNoise(path string) bool {
	if path == "" {
		return false
	}
	for _, p := range ignoredPatterns {
		if matchPattern(p, path) {
			return true
		}
	}
	return false
}

func matchPattern(pattern, path string) bool {
	ps := strings.Split(pattern, ".")
	qs := strings.Split(path, ".")
	if len(ps) != len(qs) {
		return false
	}
	for i := range ps {
		if ps[i] == "*" {
			continue
		}
		if ps[i] != qs[i] {
			return false
		}
	}
	return true
}

// FormatDelta renders fen/integer deltas in a dashboard-friendly form.
func FormatDelta(d float64) string {
	if d == float64(int64(d)) {
		return strconv.FormatInt(int64(d), 10)
	}
	return strconv.FormatFloat(d, 'f', 2, 64)
}
