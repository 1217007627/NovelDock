package config

import "strings"

// MergeFreeProviders injects or replaces free-* provider entries synthesized
// from the free-model pool so ResolveModel can find them.
func (c *Config) MergeFreeProviders(entries []ProviderEntry) {
	if c == nil || len(entries) == 0 {
		return
	}
	var kept []ProviderEntry
	for _, p := range c.Providers {
		if strings.HasPrefix(p.Name, "free-") {
			continue
		}
		kept = append(kept, p)
	}
	c.Providers = append(kept, entries...)
}

// SetModelRouter replaces the [model_router] section.
func (c *Config) SetModelRouter(mr ModelRouterConfig) {
	if mr.FailoverEnabled == nil {
		mr.FailoverEnabled = boolPtr(true)
	}
	c.ModelRouter = mr
}

// ModelRouterFailoverEnabled reports the effective failover switch.
func (c *Config) ModelRouterFailoverEnabled() bool {
	return c.ModelRouter.FailoverOn()
}
