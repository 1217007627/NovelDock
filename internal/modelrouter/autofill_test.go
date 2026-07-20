package modelrouter

import (
	"testing"

	"deepseek-orca/internal/config"
	"deepseek-orca/internal/provider"
)

func TestIsFreeModelID(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"deepseek-v4-flash-free", true},
		{"mimo-v2.5-free", true},
		{"FREE-model", true},
		{"deepseek-v4-flash", false},
		{"big-pickle", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsFreeModelID(tc.id); got != tc.want {
			t.Errorf("IsFreeModelID(%q)=%v want %v", tc.id, got, tc.want)
		}
	}
}

func TestIsPaidFlashModel(t *testing.T) {
	if !IsPaidFlashModel("deepseek/deepseek-v4-flash", nil) {
		t.Fatal("want paid flash")
	}
	if IsPaidFlashModel("deepseek/deepseek-v4-pro", nil) {
		t.Fatal("pro must not be floor")
	}
	if IsPaidFlashModel("free-zen/deepseek-v4-flash-free", nil) {
		t.Fatal("free must not count as paid flash")
	}
}

func TestClassifyCapability(t *testing.T) {
	if got := ClassifyCapability("free-zen/deepseek-v4-flash-free", nil); got != CostFree {
		t.Fatalf("free id: %s", got)
	}
	if got := ClassifyCapability("deepseek-flash/deepseek-v4-flash", nil); got != CostLow {
		t.Fatalf("flash: %s", got)
	}
	if got := ClassifyCapability("deepseek-pro/deepseek-v4-pro", nil); got != CostHigh {
		t.Fatalf("pro: %s", got)
	}
	cheap := &config.ProviderEntry{
		Name: "x", Model: "custom-model",
		Price: &provider.Pricing{Input: 1, Output: 2},
	}
	if got := ClassifyCapability("x/custom-model", cheap); got != CostLow {
		t.Fatalf("cheap price: %s", got)
	}
	if got := ClassifyCapability("other/unknown-model", nil); got != CostHigh {
		t.Fatalf("default high: %s", got)
	}
}

func TestAutoFillTiers(t *testing.T) {
	cands := []CandidateMeta{
		{Ref: "free-zen/mimo-v2.5-free", HasKey: true},
		{Ref: "free-zen/deepseek-v4-flash-free", HasKey: true},
		{Ref: "free-zen/hy3-free", HasKey: true},
		{Ref: "deepseek/deepseek-v4-flash", HasKey: true},
		{Ref: "deepseek/deepseek-v4-pro", HasKey: true},
		{Ref: "mimo-pro/mimo-v2.5-pro", HasKey: true},
	}
	light, medium, heavy := AutoFillTiers(cands)

	for _, tier := range []struct {
		name string
		s    TierSlots
	}{
		{"light", light}, {"medium", medium}, {"heavy", heavy},
	} {
		if tier.s.Primary != "" && !IsFreeModelID(modelIDFromRef(tier.s.Primary)) {
			t.Fatalf("%s primary must be free, got %q", tier.name, tier.s.Primary)
		}
		if tier.s.Backup != "" && !IsFreeModelID(modelIDFromRef(tier.s.Backup)) {
			t.Fatalf("%s backup must be free, got %q", tier.name, tier.s.Backup)
		}
		if tier.s.Floor != "deepseek/deepseek-v4-flash" {
			t.Fatalf("%s floor want deepseek-v4-flash, got %q", tier.name, tier.s.Floor)
		}
		if stringsContainsPro(tier.s.Floor) {
			t.Fatalf("%s floor must not be pro: %q", tier.name, tier.s.Floor)
		}
	}
	if light.Primary == "" || light.Backup == "" {
		t.Fatalf("light primary/backup incomplete: %+v", light)
	}
	if light.Primary == light.Backup {
		t.Fatalf("light primary/backup should differ: %+v", light)
	}
}

func stringsContainsPro(ref string) bool {
	return len(ref) > 0 && (containsAny(ref, "pro") || containsAny(ref, "Pro"))
}

func TestAutoFillTiersNoCrossPaidForPrimary(t *testing.T) {
	cands := []CandidateMeta{
		{Ref: "deepseek/deepseek-v4-flash", HasKey: true},
		{Ref: "deepseek/deepseek-v4-pro", HasKey: true},
	}
	light, _, _ := AutoFillTiers(cands)
	if light.Primary != "" || light.Backup != "" {
		t.Fatalf("primary/backup must stay empty without free models: %+v", light)
	}
	if light.Floor != "deepseek/deepseek-v4-flash" {
		t.Fatalf("floor=%q", light.Floor)
	}
}

func TestAutoFillTiersEmpty(t *testing.T) {
	light, medium, heavy := AutoFillTiers(nil)
	if light.Primary != "" || medium.Primary != "" || heavy.Primary != "" {
		t.Fatalf("expected empty, got light=%+v medium=%+v heavy=%+v", light, medium, heavy)
	}
}

func TestAutoFillTiersPrefersDeepSeekFlashFloor(t *testing.T) {
	cands := []CandidateMeta{
		{Ref: "mimo-flash/mimo-v2.5", HasKey: true},
		{Ref: "deepseek/deepseek-v4-flash", HasKey: true},
		{Ref: "free-zen/a-free", HasKey: true},
	}
	light, _, _ := AutoFillTiers(cands)
	if light.Floor != "deepseek/deepseek-v4-flash" {
		t.Fatalf("floor=%q", light.Floor)
	}
}
