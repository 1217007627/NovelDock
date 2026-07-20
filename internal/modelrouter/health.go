package modelrouter

import (
	"context"
	"fmt"
	"strings"
	"time"

	"deepseek-orca/internal/config"
	"deepseek-orca/internal/netclient"
	"deepseek-orca/internal/provider"
)

// HealthCheckResult is one probe outcome.
type HealthCheckResult struct {
	Ref       string      `json:"ref"`
	Status    ModelStatus `json:"status"`
	Error     string      `json:"error,omitempty"`
	DurationMs int64      `json:"duration_ms"`
}

// ProbeModel sends a tiny non-streaming-ish completion request via Stream and
// waits for first chunk or error. Records a health CallType task (not billable).
func (r *Router) ProbeModel(ctx context.Context, cfg *config.Config, ref string) HealthCheckResult {
	start := time.Now()
	r.cooler.MarkChecking(ref)
	rec := r.BeginTask(TaskMeta{Source: SourceHealthCheck}, "health", CallHealth)
	rec.PrimaryRef = ref

	cand, ok := r.resolveCandidate(ref, "health", cfg)
	if !ok {
		msg := "model not resolvable"
		r.cooler.MarkFailure(ref, FailNotFound, msg)
		r.NoteAttempt(rec, Candidate{Ref: ref, Slot: "health"}, "failure", msg, time.Since(start), 0, 0)
		_ = r.Complete(rec, "failure")
		return HealthCheckResult{Ref: ref, Status: StatusUnavailable, Error: msg, DurationMs: time.Since(start).Milliseconds()}
	}

	entry, err := providerEntryForCandidate(cfg, r.pool, cand)
	if err != nil {
		r.cooler.MarkFailure(ref, FailOther, err.Error())
		r.NoteAttempt(rec, cand, "failure", err.Error(), time.Since(start), 0, 0)
		_ = r.Complete(rec, "failure")
		return HealthCheckResult{Ref: cand.Ref, Status: StatusUnavailable, Error: err.Error(), DurationMs: time.Since(start).Milliseconds()}
	}

	proxy := netclient.ProxySpec{Mode: netclient.ModeAuto}
	if cfg != nil {
		proxy = cfg.NetworkProxySpec()
	}
	prov, err := provider.New(entry.Kind, provider.Config{
		Name:    entry.Name,
		BaseURL: entry.BaseURL,
		Model:   entry.Model,
		APIKey:  entry.APIKey(),
		Extra: map[string]any{
			"api_key_env": entry.APIKeyEnv,
			"proxy_spec":  proxy,
		},
	})
	if err != nil {
		r.cooler.MarkFailure(cand.Ref, FailOther, err.Error())
		r.NoteAttempt(rec, cand, "failure", err.Error(), time.Since(start), 0, 0)
		_ = r.Complete(rec, "failure")
		return HealthCheckResult{Ref: cand.Ref, Status: StatusUnavailable, Error: err.Error(), DurationMs: time.Since(start).Milliseconds()}
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ch, err := prov.Stream(ctx, provider.Request{
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "ping"},
		},
		Temperature: 0,
	})
	if err != nil {
		fc := ClassifyError(err)
		r.cooler.MarkFailure(cand.Ref, fc, err.Error())
		r.NoteAttempt(rec, cand, "failure", string(fc)+": "+err.Error(), time.Since(start), 0, 0)
		_ = r.Complete(rec, "failure")
		st := StatusCooling
		if fc == FailAuth || fc == FailNotFound || fc == FailPermission || fc == FailQuota {
			st = StatusUnavailable
		}
		return HealthCheckResult{Ref: cand.Ref, Status: st, Error: err.Error(), DurationMs: time.Since(start).Milliseconds()}
	}
	got := false
	var streamErr error
	for chunk := range ch {
		if chunk.Type == provider.ChunkError {
			streamErr = chunk.Err
			break
		}
		if chunk.Type == provider.ChunkText || chunk.Type == provider.ChunkReasoning || chunk.Type == provider.ChunkDone {
			got = true
			cancel() // stop early after first useful signal
			break
		}
	}
	if streamErr != nil && !got {
		fc := ClassifyError(streamErr)
		r.cooler.MarkFailure(cand.Ref, fc, streamErr.Error())
		r.NoteAttempt(rec, cand, "failure", string(fc)+": "+streamErr.Error(), time.Since(start), 0, 0)
		_ = r.Complete(rec, "failure")
		return HealthCheckResult{Ref: cand.Ref, Status: StatusCooling, Error: streamErr.Error(), DurationMs: time.Since(start).Milliseconds()}
	}
	r.cooler.MarkOK(cand.Ref)
	r.NoteAttempt(rec, cand, "success", "", time.Since(start), 0, 0)
	_ = r.Complete(rec, "success")
	return HealthCheckResult{Ref: cand.Ref, Status: StatusOK, DurationMs: time.Since(start).Milliseconds()}
}

// ProbeRoutedModels probes each unique routed ref once.
func (r *Router) ProbeRoutedModels(ctx context.Context, cfg *config.Config) []HealthCheckResult {
	refs := r.AllRoutedRefs()
	out := make([]HealthCheckResult, 0, len(refs))
	for _, ref := range refs {
		select {
		case <-ctx.Done():
			return out
		default:
		}
		out = append(out, r.ProbeModel(ctx, cfg, ref))
	}
	return out
}

func providerEntryForCandidate(cfg *config.Config, pool *FreePool, cand Candidate) (config.ProviderEntry, error) {
	if strings.HasPrefix(cand.Provider, "free-") || cand.CostType == CostFree {
		if fm, ok := pool.ResolveFreeRef(cand.Ref); ok {
			return config.ProviderEntry{
				Name:    fm.Provider,
				Kind:    "openai",
				BaseURL: fm.Endpoint,
				Model:   fm.ID,
				Models:  []string{fm.ID},
			}, nil
		}
		return config.ProviderEntry{
			Name:    cand.Provider,
			Kind:    "openai",
			BaseURL: cand.BaseURL,
			Model:   cand.Model,
			Models:  []string{cand.Model},
		}, nil
	}
	if cfg == nil {
		return config.ProviderEntry{}, fmt.Errorf("no config")
	}
	entry, ok := cfg.ResolveModel(cand.Ref)
	if !ok {
		entry, ok = cfg.ResolveModel(cand.Provider)
	}
	if !ok {
		return config.ProviderEntry{}, fmt.Errorf("unknown model %q", cand.Ref)
	}
	return *entry, nil
}

// ResolveProviderEntry is exported for Controller failover rebuilds.
func ResolveProviderEntry(cfg *config.Config, pool *FreePool, cand Candidate) (config.ProviderEntry, error) {
	return providerEntryForCandidate(cfg, pool, cand)
}
