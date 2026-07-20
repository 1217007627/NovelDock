package control

import (
	"context"
	"errors"
	"fmt"
	"time"

	"deepseek-orca/internal/agent"
	"deepseek-orca/internal/config"
	"deepseek-orca/internal/event"
	"deepseek-orca/internal/modelrouter"
	"deepseek-orca/internal/netclient"
	"deepseek-orca/internal/provider"
)

// TaskMeta is optional metadata attached to a Submit for model routing.
type TaskMeta = modelrouter.TaskMeta

// prepareModelRoute configures the executor's provider + failover chain for this
// turn when automatic routing is enabled. Returns a task record that the caller
// must Complete.
func (c *Controller) prepareModelRoute(ctx context.Context, input string, meta TaskMeta) *modelrouter.TaskRecord {
	if c.router == nil || c.executor == nil {
		return nil
	}
	c.executor.ClearRouteFailover()
	cfg := c.router.Config()
	if !cfg.Enabled || meta.ManualModel != "" {
		rec := c.router.BeginTask(meta, input, modelrouter.CallUser)
		if meta.ManualModel != "" {
			rec.BypassRouting = true
			rec.Reasons = []string{"manual_model"}
			rec.FinalRef = meta.ManualModel
		}
		return rec
	}

	rec := c.router.BeginTask(meta, input, modelrouter.CallUser)
	appCfg := c.routeConfig
	defaultRef := c.label
	if appCfg != nil && appCfg.DefaultModel != "" {
		defaultRef = appCfg.DefaultModel
	}
	cands, fallback := c.router.BuildChain(rec.Difficulty, appCfg, defaultRef)
	if fallback != "" {
		rec.FallbackReason = fallback
	}
	if len(cands) == 0 {
		return rec
	}

	proxy := netclient.ProxySpec{Mode: netclient.ModeAuto}
	if appCfg != nil {
		proxy = appCfg.NetworkProxySpec()
	}

	buildSlot := func(cand modelrouter.Candidate) (agent.FailoverSlot, error) {
		entry, err := modelrouter.ResolveProviderEntry(appCfg, c.router.Pool(), cand)
		if err != nil {
			return agent.FailoverSlot{}, err
		}
		prov, err := provider.New(entry.Kind, provider.Config{
			Name:    entry.Name,
			BaseURL: entry.BaseURL,
			Model:   entry.Model,
			APIKey:  entry.APIKey(),
			Extra: map[string]any{
				"api_key_env":        entry.APIKeyEnv,
				"thinking":           entry.Thinking,
				"effort":             config.EffectiveEffort(&entry),
				"reasoning_protocol": config.ReasoningProtocolForEntry(&entry),
				"proxy_spec":         proxy,
			},
		})
		if err != nil {
			return agent.FailoverSlot{}, err
		}
		return agent.FailoverSlot{Prov: prov, Ref: cand.Ref, Pricing: entry.Price}, nil
	}

	primary, err := buildSlot(cands[0])
	if err != nil {
		c.sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: "model router: " + err.Error()})
		return rec
	}
	c.executor.SetProvider(primary.Prov, primary.Pricing)
	rec.PrimaryRef = primary.Ref
	rec.FinalRef = primary.Ref
	rec.FinalCostType = cands[0].CostType

	slotLabel := cands[0].Slot
	if slotLabel == "" {
		slotLabel = "primary"
	}
	c.sink.Emit(event.Event{
		Kind:  event.Notice,
		Level: event.LevelInfo,
		Text:  formatRoutePickNotice(rec.Difficulty, primary.Ref, slotLabel),
	})

	var backups []agent.FailoverSlot
	onSwitch := func(from, to string) {
		c.router.NoteAttempt(rec, modelrouter.Candidate{Ref: from, Slot: "primary"}, "failure", "failover", 0, 0, 0)
		toSlot := "backup"
		for _, cand := range cands {
			if cand.Ref == to {
				c.router.NoteAttempt(rec, cand, "success", "switched", 0, 0, 0)
				rec.FinalRef = to
				rec.FinalCostType = cand.CostType
				rec.AutoSwitched = true
				if cand.Slot != "" {
					toSlot = cand.Slot
				}
				break
			}
		}
		c.sink.Emit(event.Event{
			Kind:  event.Notice,
			Level: event.LevelInfo,
			Text:  formatRouteFailoverNotice(from, to, toSlot),
		})
	}
	if cfg.FailoverEnabled {
		for _, cand := range cands[1:] {
			slot, err := buildSlot(cand)
			if err != nil {
				continue
			}
			backups = append(backups, slot)
		}
	}
	c.executor.SetRouteFailover(primary.Ref, backups, onSwitch)

	// Record primary as pending attempt start; finalized in finishModelRoute.
	c.pendingRoute = &pendingRoute{
		rec:      rec,
		cands:    cands,
		primary:  primary.Ref,
		started:  time.Now(),
	}
	return rec
}

type pendingRoute struct {
	rec     *modelrouter.TaskRecord
	cands   []modelrouter.Candidate
	primary string
	started time.Time
}

func (c *Controller) finishModelRoute(err error) {
	pr := c.pendingRoute
	c.pendingRoute = nil
	if c.router == nil || pr == nil || pr.rec == nil {
		return
	}
	rec := pr.rec
	if len(rec.Attempts) == 0 {
		cand := modelrouter.Candidate{Ref: pr.primary, Slot: "primary"}
		if len(pr.cands) > 0 {
			cand = pr.cands[0]
		}
		if err == nil {
			c.router.NoteAttempt(rec, cand, "success", "", time.Since(pr.started), 0, 0)
		} else if errors.Is(err, context.Canceled) {
			c.router.NoteAttempt(rec, cand, "cancelled", "user_cancel", time.Since(pr.started), 0, 0)
		} else {
			fc := modelrouter.ClassifyError(err)
			c.router.NoteAttempt(rec, cand, "failure", string(fc)+": "+err.Error(), time.Since(pr.started), 0, 0)
			c.router.Cooler().MarkFailure(cand.Ref, fc, err.Error())
		}
	}
	result := "success"
	switch {
	case err == nil:
		result = "success"
	case errors.Is(err, context.Canceled):
		result = "cancelled"
		rec.Billable = 0
		rec.VisibleReply = 0
	default:
		if rec.FinalRef != "" && rec.Result != "failure" && len(rec.Attempts) > 0 {
			// Check last attempt
			last := rec.Attempts[len(rec.Attempts)-1]
			if last.Result == "success" {
				result = "success"
				err = nil
			} else {
				result = "failure"
			}
		} else {
			result = "failure"
		}
	}
	_ = c.router.Complete(rec, result)
}

// SetRouter attaches the shared model router (called from boot).
func (c *Controller) SetRouter(r *modelrouter.Router, cfg *config.Config) {
	c.router = r
	c.routeConfig = cfg
}

// Router returns the attached model router, if any.
func (c *Controller) Router() *modelrouter.Router { return c.router }

// SubmitMeta is like Submit but attaches routing metadata.
func (c *Controller) SubmitMeta(input string, meta TaskMeta) {
	c.pendingMeta = meta
	c.submit(input, "")
}

func (c *Controller) takePendingMeta() TaskMeta {
	m := c.pendingMeta
	c.pendingMeta = TaskMeta{}
	if m.Source == "" {
		m.Source = modelrouter.SourceChat
	}
	return m
}

// classifyOnly is used by the settings "test routing" UI.
func ClassifyOnly(meta TaskMeta, text string) modelrouter.ClassifyResult {
	return modelrouter.Classify(modelrouter.ClassifyInput{
		Source:           meta.Source,
		Text:             text,
		FileCount:        meta.FileCount,
		ContextTokens:    meta.ContextTokens,
		ExpectLongOutput: meta.ExpectLongOutput,
		ToolsHint:        meta.ToolsHint,
		MultiStepHint:    meta.MultiStepHint,
		ManualModel:      meta.ManualModel != "",
	})
}

// EnsureFreeProviders merges free-pool providers into cfg for ResolveModel.
func EnsureFreeProviders(cfg *config.Config, r *modelrouter.Router) {
	if cfg == nil || r == nil {
		return
	}
	cfg.MergeFreeProviders(r.Pool().AsProviderEntries())
}

func formatRoutePickNotice(diff modelrouter.Difficulty, ref, slot string) string {
	slotCN := map[string]string{
		"primary": "首选",
		"backup":  "备用",
		"floor":   "保底",
	}
	label := slotCN[slot]
	if label == "" {
		label = slot
	}
	return fmt.Sprintf("模型路由: %s → %s（%s）", diff, ref, label)
}

func formatRouteFailoverNotice(from, to, slot string) string {
	slotCN := map[string]string{
		"primary": "首选",
		"backup":  "备用",
		"floor":   "保底",
	}
	label := slotCN[slot]
	if label == "" {
		label = slot
	}
	return fmt.Sprintf("模型路由已切换%s: %s → %s", label, from, to)
}
