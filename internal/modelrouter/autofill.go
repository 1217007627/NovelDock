package modelrouter

import (
	"sort"
	"strings"

	"deepseek-orca/internal/config"
)

// CandidateMeta is a selectable model ref for AutoFillTiers.
type CandidateMeta struct {
	Ref    string
	HasKey bool
	Entry  *config.ProviderEntry // optional; used for official pricing heuristics
}

// ClassifyCapability buckets a model into free / low / high by ID heuristics
// (and optional official pricing). Non-free models default to high.
func ClassifyCapability(ref string, entry *config.ProviderEntry) CostType {
	modelID := modelIDFromRef(ref)
	if entry != nil && strings.TrimSpace(entry.Model) != "" {
		modelID = entry.Model
	}
	if IsFreeModelID(modelID) || IsFreeModelID(ref) {
		return CostFree
	}
	if entry != nil && entry.Price != nil {
		if entry.Price.Input <= 1.5 && entry.Price.Output <= 3 {
			return CostLow
		}
		return CostHigh
	}
	lower := strings.ToLower(modelID + " " + ref)
	if containsAny(lower, "flash", "mini", "haiku", "small", "lite") {
		return CostLow
	}
	if containsAny(lower, "pro", "max", "opus", "ultra", "sonnet") {
		return CostHigh
	}
	return CostHigh
}

func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// IsPaidFlashModel reports a non-free paid flash SKU suitable as floor.
// Excludes free IDs and anything with "pro" in the name.
func IsPaidFlashModel(ref string, entry *config.ProviderEntry) bool {
	modelID := modelIDFromRef(ref)
	if entry != nil && strings.TrimSpace(entry.Model) != "" {
		modelID = entry.Model
	}
	if IsFreeModelID(modelID) || IsFreeModelID(ref) {
		return false
	}
	lower := strings.ToLower(modelID + " " + ref)
	if strings.Contains(lower, "pro") {
		return false
	}
	return strings.Contains(lower, "flash")
}

// capabilityStrength ranks how "strong" a name looks (higher = stronger).
// Stronger names sort later so backup prefer them within the free pool.
func capabilityStrength(ref string) int {
	lower := strings.ToLower(ref)
	score := 0
	for _, p := range []string{"ultra", "opus", "max", "pro", "sonnet", "large"} {
		if strings.Contains(lower, p) {
			score += 2
		}
	}
	for _, p := range []string{"flash", "mini", "haiku", "small", "lite", "nano"} {
		if strings.Contains(lower, p) {
			score -= 2
		}
	}
	return score
}

func sortPool(pool []CandidateMeta) {
	sort.SliceStable(pool, func(i, j int) bool {
		if pool[i].HasKey != pool[j].HasKey {
			return pool[i].HasKey
		}
		si, sj := capabilityStrength(pool[i].Ref), capabilityStrength(pool[j].Ref)
		if si != sj {
			return si < sj
		}
		return pool[i].Ref < pool[j].Ref
	})
}

// sortPaidFlash prefers deepseek-v4-flash, then keyed, then weaker names first.
func sortPaidFlash(pool []CandidateMeta) {
	preferScore := func(ref string) int {
		lower := strings.ToLower(ref)
		if strings.Contains(lower, "deepseek-v4-flash") {
			return 0
		}
		if strings.Contains(lower, "deepseek") && strings.Contains(lower, "flash") {
			return 1
		}
		return 2
	}
	sort.SliceStable(pool, func(i, j int) bool {
		pi, pj := preferScore(pool[i].Ref), preferScore(pool[j].Ref)
		if pi != pj {
			return pi < pj
		}
		if pool[i].HasKey != pool[j].HasKey {
			return pool[i].HasKey
		}
		return pool[i].Ref < pool[j].Ref
	})
}

func at(pool []CandidateMeta, i int) string {
	if i >= 0 && i < len(pool) {
		return pool[i].Ref
	}
	return ""
}

// AutoFillTiers fills light / medium / heavy with:
//   - primary & backup: free pool only (leave empty if short)
//   - floor: paid flash only (no pro); prefer deepseek-v4-flash
func AutoFillTiers(cands []CandidateMeta) (light, medium, heavy TierSlots) {
	var free, paidFlash []CandidateMeta
	seen := map[string]bool{}
	for _, c := range cands {
		ref := strings.TrimSpace(c.Ref)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		c.Ref = ref
		if IsFreeModelID(modelIDFromRef(ref)) || IsFreeModelID(ref) {
			free = append(free, c)
			continue
		}
		if IsPaidFlashModel(ref, c.Entry) {
			paidFlash = append(paidFlash, c)
		}
	}
	sortPool(free)
	sortPaidFlash(paidFlash)

	// All tiers share free primary/backup and the same paid-flash floor.
	slots := fillFreePrimaryBackup(free, 0)
	slots.Floor = at(paidFlash, 0)
	light, medium, heavy = slots, slots, slots
	return light, medium, heavy
}

// fillFreePrimaryBackup takes free[offset] and free[offset+1] as primary/backup.
func fillFreePrimaryBackup(free []CandidateMeta, offset int) TierSlots {
	var s TierSlots
	s.Primary = at(free, offset)
	s.Backup = at(free, offset+1)
	if s.Backup == "" && s.Primary != "" {
		// Prefer a distinct second free model from the start of the pool.
		for i := 0; i < len(free); i++ {
			if free[i].Ref != s.Primary {
				s.Backup = free[i].Ref
				break
			}
		}
	}
	return s
}
