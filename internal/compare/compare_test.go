package compare

import (
	"testing"

	"ferryshadow/internal/model"
)

func TestBothErrorsCompareCategoryOnly(t *testing.T) {
	old := &model.Response{
		Error: &model.ErrorBody{
			Category: "SOLD_OUT",
			Code:     "LEGACY_SOLD_OUT",
			Message:  "老系统中文错误：座位不足",
		},
	}
	newSame := &model.Response{
		Error: &model.ErrorBody{
			Category: "SOLD_OUT",
			Code:     "NEW_INVENTORY_409",
			Message:  "new service english sold-out explanation",
		},
	}
	res := Compare(old, newSame)
	if !res.Match {
		t.Fatalf("same category should match; diffs=%+v", res.Diffs)
	}
	if res.IgnoredErrorTextFields == 0 {
		t.Fatal("expected non-category error fields to be ignored/counted")
	}

	newOther := &model.Response{Error: &model.ErrorBody{Category: "VALIDATION", Message: "other"}}
	res = Compare(old, newOther)
	if res.Match {
		t.Fatal("different error category must not match")
	}
	if len(res.Diffs) != 1 || res.Diffs[0].Field != "error.category" {
		t.Fatalf("expected one error.category diff, got %+v", res.Diffs)
	}
}

func TestNoiseFieldsDoNotCauseDiff(t *testing.T) {
	old := &model.Response{
		RequestID: "R1", TraceID: "old-trace", Node: "old-a", ProcessingMS: 11,
		Noise: model.Noise{SpanID: "span-old", CacheNode: "cache-1"},
		Data:  map[string]any{"total_fen": 1000, "quote_token": "old-token", "cache_node": "old-cache"},
	}
	new := &model.Response{
		RequestID: "R1", TraceID: "new-trace", Node: "new-b", ProcessingMS: 99,
		Noise: model.Noise{SpanID: "span-new", CacheNode: "cache-7"},
		Data:  map[string]any{"total_fen": 1000, "quote_token": "new-token", "cache_node": "new-cache"},
	}
	res := Compare(old, new)
	if !res.Match {
		t.Fatalf("noise produced diffs: %+v", res.Diffs)
	}
	if res.IgnoredNoiseFields < 8 {
		t.Fatalf("expected multiple ignored noise leaves, got %d", res.IgnoredNoiseFields)
	}
}

func TestNumericDeltaReported(t *testing.T) {
	old := &model.Response{Data: map[string]any{"rounding_fen": 0}}
	new := &model.Response{Data: map[string]any{"rounding_fen": 100}}
	res := Compare(old, new)
	if res.Match || len(res.Diffs) != 1 || res.Diffs[0].Delta == nil || *res.Diffs[0].Delta != 100 {
		t.Fatalf("expected +100 delta, got %+v", res.Diffs)
	}
}
