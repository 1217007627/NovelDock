package modelrouter

import "deepseek-orca/internal/config"

// FromConfig maps config.ModelRouterConfig into the runtime Config view.
func FromConfig(mr config.ModelRouterConfig) Config {
	cfg := Config{
		Enabled:          mr.Enabled,
		FailoverEnabled:  mr.FailoverOn(),
		DailyHealthCheck: mr.DailyHealthCheck,
		Light: TierSlots{
			Primary: mr.Tiers.Light.Primary,
			Backup:  mr.Tiers.Light.Backup,
			Floor:   mr.Tiers.Light.Floor,
		},
		Medium: TierSlots{
			Primary: mr.Tiers.Medium.Primary,
			Backup:  mr.Tiers.Medium.Backup,
			Floor:   mr.Tiers.Medium.Floor,
		},
		Heavy: TierSlots{
			Primary: mr.Tiers.Heavy.Primary,
			Backup:  mr.Tiers.Heavy.Backup,
			Floor:   mr.Tiers.Heavy.Floor,
		},
	}
	for _, u := range mr.FreeEndpoints {
		cfg.FreeEndpoints = append(cfg.FreeEndpoints, FreeEndpoint{BaseURL: u})
	}
	NormalizeFreeEndpoints(&cfg)
	return cfg
}

// ToConfig maps runtime Config back to config.ModelRouterConfig for persistence.
func ToConfig(cfg Config) config.ModelRouterConfig {
	NormalizeFreeEndpoints(&cfg)
	fo := cfg.FailoverEnabled
	out := config.ModelRouterConfig{
		Enabled:          cfg.Enabled,
		FailoverEnabled:  &fo,
		DailyHealthCheck: cfg.DailyHealthCheck,
	}
	for _, ep := range cfg.FreeEndpoints {
		out.FreeEndpoints = append(out.FreeEndpoints, ep.BaseURL)
	}
	out.Tiers.Light = config.ModelRouterTier{Primary: cfg.Light.Primary, Backup: cfg.Light.Backup, Floor: cfg.Light.Floor}
	out.Tiers.Medium = config.ModelRouterTier{Primary: cfg.Medium.Primary, Backup: cfg.Medium.Backup, Floor: cfg.Medium.Floor}
	out.Tiers.Heavy = config.ModelRouterTier{Primary: cfg.Heavy.Primary, Backup: cfg.Heavy.Backup, Floor: cfg.Heavy.Floor}
	return out
}
