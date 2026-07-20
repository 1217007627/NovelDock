import { useCallback, useEffect, useState } from "react";
import { app } from "../lib/bridge";
import { useI18n, useT } from "../lib/i18n";

type Tier = { primary: string; backup: string; floor: string };
type RouterView = {
  enabled: boolean;
  failoverEnabled: boolean;
  dailyHealthCheck: boolean;
  freeEndpoints: string[];
  light: Tier;
  medium: Tier;
  heavy: Tier;
  freeModels: { ref: string; id: string; endpoint: string; status: string }[];
  health: { ref: string; status: string; lastError: string }[];
  modelOptions: string[];
};

type ClassifyResult = {
  difficulty: string;
  reasons: string[];
  source: string;
  fileCount: number;
  toolsHint: boolean;
  longContext: boolean;
  longOutput: boolean;
  baseTier: string;
  elevated: boolean;
  primary: string;
  backup: string;
  floor: string;
};

type TaskView = {
  id: string;
  startedAt: string;
  source: string;
  difficulty: string;
  reasons: string[];
  primaryRef: string;
  finalRef: string;
  finalCostType: string;
  modelCalls: number;
  autoSwitched: boolean;
  visibleReply: number;
  billable: number;
  result: string;
  durationMs: number;
  attempts: { index: number; ref: string; result: string; reason: string; durationMs: number; costType: string; slot: string }[];
};

type StatsView = {
  userTasks: number;
  modelCalls: number;
  visibleReplies: number;
  billable: number;
  freeCalls: number;
  lowCalls: number;
  highCalls: number;
  autoSwitchTasks: number;
  switchSuccess: number;
  allFailed: number;
  lightTasks: number;
  mediumTasks: number;
  heavyTasks: number;
  lightFreeDone: number;
  mediumLowDone: number;
  freeHitRate: number;
  lowHitRate: number;
  avgModelCalls: number;
  switchSuccessRate: number;
};

const emptyTier = (): Tier => ({ primary: "", backup: "", floor: "" });

const TIER_KEYS = ["light", "medium", "heavy"] as const;
const SLOT_KEYS = ["primary", "backup", "floor"] as const;

function shortModel(ref: string): string {
  if (!ref) return "—";
  const i = ref.lastIndexOf("/");
  return i >= 0 ? ref.slice(i + 1) : ref;
}

/** Make classify reason tags readable in the recognition test panel. */
function formatClassifyReason(reason: string, locale: "en" | "zh"): string {
  const zh = locale === "zh";
  if (reason.startsWith("intent:heavy:gen_chapter")) {
    const detail = reason.slice("intent:heavy:gen_chapter".length).replace(/^:/, "");
    if (zh) return detail ? `重度·章节生成(${detail})` : "重度·章节生成";
    return detail ? `heavy·chapter gen(${detail})` : "heavy·chapter gen";
  }
  if (reason.startsWith("intent:heavy:plan")) {
    const detail = reason.slice("intent:heavy:plan".length).replace(/^:/, "");
    if (zh) return detail ? `重度·规划(${detail})` : "重度·规划";
    return detail ? `heavy·plan(${detail})` : "heavy·plan";
  }
  if (reason.startsWith("intent:heavy:")) {
    const rest = reason.slice("intent:heavy:".length);
    return zh ? `重度·${rest}` : `heavy·${rest}`;
  }
  if (reason.startsWith("intent:medium:advise")) {
    const detail = reason.slice("intent:medium:advise".length).replace(/^:/, "");
    if (zh) return detail ? `中等·建议(${detail})` : "中等·建议";
    return detail ? `medium·advise(${detail})` : "medium·advise";
  }
  if (reason.startsWith("intent:medium:analyze")) return zh ? "中等·分析" : "medium·analyze";
  if (reason.startsWith("intent:medium:pacing")) return zh ? "中等·节奏" : "medium·pacing";
  if (reason.startsWith("intent:medium:worldview")) return zh ? "中等·世界观" : "medium·worldview";
  if (reason.startsWith("intent:medium:")) {
    const rest = reason.slice("intent:medium:".length);
    return zh ? `中等·${rest}` : `medium·${rest}`;
  }
  if (reason.startsWith("intent:light:")) {
    const rest = reason.slice("intent:light:".length);
    return zh ? `轻量·${rest}` : `light·${rest}`;
  }
  if (reason.startsWith("entry:")) return zh ? `入口:${reason.slice(6)}` : `entry:${reason.slice(6)}`;
  if (reason.startsWith("elevated:")) return zh ? `已提升:${reason.slice(9)}` : `elevated:${reason.slice(9)}`;
  if (reason === "short_prompt") return zh ? "短提示" : "short prompt";
  if (reason === "has_files") return zh ? "含文件" : "has files";
  if (reason === "multi_file_or_steps") return zh ? "多文件/多步" : "multi-file/steps";
  if (reason === "long_context") return zh ? "长上下文" : "long context";
  if (reason === "medium_context") return zh ? "中等上下文" : "medium context";
  if (reason === "long_output") return zh ? "长输出" : "long output";
  if (reason === "tools") return zh ? "工具调用" : "tools";
  return reason;
}

function difficultyTone(d: string): string {
  switch (d) {
    case "heavy":
      return "router-pill--heavy";
    case "medium":
      return "router-pill--medium";
    default:
      return "router-pill--light";
  }
}

function resultTone(r: string): string {
  switch (r) {
    case "success":
      return "router-pill--ok";
    case "failure":
      return "router-pill--bad";
    case "cancelled":
      return "router-pill--muted";
    default:
      return "router-pill--muted";
  }
}

export function ModelRouterSettingsPage() {
  const t = useT();
  const { locale } = useI18n();
  const [view, setView] = useState<RouterView | null>(null);
  const [busy, setBusy] = useState("");
  const [msg, setMsg] = useState("");
  const [msgTone, setMsgTone] = useState<"ok" | "err">("ok");
  const [endpointDraft, setEndpointDraft] = useState("");
  const [testText, setTestText] = useState("帮我生成章节大纲");
  const [testSource, setTestSource] = useState("chat");
  const [testFiles, setTestFiles] = useState(0);
  const [testLongOut, setTestLongOut] = useState(false);
  const [testTools, setTestTools] = useState(false);
  const [classify, setClassify] = useState<ClassifyResult | null>(null);

  const load = useCallback(async () => {
    try {
      const v = await app.ModelRouterSettings();
      setView(v as RouterView);
    } catch (e) {
      setMsgTone("err");
      setMsg(String(e));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  if (!view) {
    return <div className="settings-section"><div className="settings-section__desc">{t("router.loading")}</div></div>;
  }

  const flash = (text: string, tone: "ok" | "err" = "ok") => {
    setMsgTone(tone);
    setMsg(text);
  };

  const save = async () => {
    setBusy("save");
    try {
      await app.SaveModelRouter(view);
      flash(t("router.saved"));
      await load();
    } catch (e) {
      flash(String(e), "err");
    } finally {
      setBusy("");
    }
  };

  const refreshFree = async () => {
    setBusy("free");
    try {
      // Persist endpoints first so fetch uses the latest list.
      await app.SaveModelRouter(view);
      const n = await app.RefreshFreeModels();
      flash(t("router.freeFetched").replace("{n}", String(n)));
      await load();
    } catch (e) {
      flash(String(e), "err");
    } finally {
      setBusy("");
    }
  };

  const probeAll = async () => {
    setBusy("probe");
    try {
      await app.SaveModelRouter(view);
      await app.ProbeRouterModels();
      flash(t("router.probed"));
      await load();
    } catch (e) {
      flash(String(e), "err");
    } finally {
      setBusy("");
    }
  };

  const reset = async () => {
    setBusy("reset");
    try {
      await app.ResetModelRouterDefaults();
      await load();
      flash(t("router.resetDone"));
    } catch (e) {
      flash(String(e), "err");
    } finally {
      setBusy("");
    }
  };

  const autoFillTiers = async () => {
    setBusy("autofill");
    try {
      const filled = await app.AutoFillModelRouterTiers() as RouterView;
      const next: RouterView = {
        ...view,
        enabled: true,
        light: filled.light ?? emptyTier(),
        medium: filled.medium ?? emptyTier(),
        heavy: filled.heavy ?? emptyTier(),
        modelOptions: filled.modelOptions?.length ? filled.modelOptions : view.modelOptions,
        freeModels: filled.freeModels ?? view.freeModels,
      };
      const filledSlots = [next.light, next.medium, next.heavy]
        .flatMap((tier) => [tier?.primary, tier?.backup, tier?.floor])
        .filter(Boolean).length;
      if (filledSlots === 0) {
        setView(next);
        flash(t("router.autofillEmpty"), "err");
        return;
      }
      await app.SaveModelRouter(next);
      setView(next);
      if (filledSlots < 9) {
        flash(t("router.autofillSavedPartial").replace("{n}", String(filledSlots)));
      } else {
        flash(t("router.autofillSaved"));
      }
    } catch (e) {
      flash(String(e), "err");
    } finally {
      setBusy("");
    }
  };

  const setEnabled = async (enabled: boolean) => {
    const next = { ...view, enabled };
    setView(next);
    const hasPrimary = !!(next.light?.primary || next.medium?.primary || next.heavy?.primary);
    if (enabled && hasPrimary) {
      setBusy("save");
      try {
        await app.SaveModelRouter(next);
        flash(t("router.enabledSaved"));
      } catch (e) {
        flash(String(e), "err");
      } finally {
        setBusy("");
      }
    }
  };

  const runClassify = async () => {
    setBusy("classify");
    try {
      const r = await app.TestModelRouterClassify({
        text: testText,
        source: testSource,
        fileCount: testFiles,
        contextTokens: 0,
        expectLongOutput: testLongOut,
        toolsHint: testTools,
        multiStepHint: false,
        light: view.light,
        medium: view.medium,
        heavy: view.heavy,
      });
      setClassify(r as ClassifyResult);
      if (!r.primary && !r.backup && !r.floor) {
        flash(t("router.classifyEmptySlots"), "err");
      }
    } catch (e) {
      flash(String(e), "err");
    } finally {
      setBusy("");
    }
  };

  const setTier = (key: (typeof TIER_KEYS)[number], slot: keyof Tier, value: string) => {
    setView({ ...view, [key]: { ...(view[key] || emptyTier()), [slot]: value } });
  };

  const addEndpoint = () => {
    // Docs often show .../v1/models; we need the API base (.../v1).
    let u = endpointDraft.trim().replace(/\/+$/, "");
    u = u.replace(/\/(models|chat\/completions|completions|responses)$/i, "");
    if (!u) return;
    if (view.freeEndpoints.includes(u)) return;
    setView({ ...view, freeEndpoints: [...view.freeEndpoints, u] });
    setEndpointDraft("");
  };

  return (
    <div className="router-page">
      {msg ? <div className={`router-banner router-banner--${msgTone}`} role="status">{msg}</div> : null}

      <section className="settings-section">
        <div className="settings-section__head">
          <div>
            <div className="settings-section__title">{t("router.optionsTitle")}</div>
            <div className="settings-section__desc">{t("router.optionsDesc")}</div>
          </div>
          <div className="settings-section__actions">
            <button type="button" className="btn btn--small" disabled={!!busy} onClick={() => void probeAll()}>{t("router.probeNow")}</button>
            <button type="button" className="btn btn--small" disabled={!!busy} onClick={() => void reset()}>{t("router.reset")}</button>
            <button type="button" className="btn btn--primary btn--small" disabled={!!busy} onClick={() => void save()}>{t("router.save")}</button>
          </div>
        </div>
        <div className="settings-section__body">
          <div className="router-toggles">
            <Toggle
              checked={view.enabled}
              label={t("router.autoClassify")}
              hint={t("router.autoClassifyHint")}
              onChange={(v) => { void setEnabled(v); }}
            />
            <Toggle
              checked={view.failoverEnabled}
              label={t("router.autoFailover")}
              hint={t("router.autoFailoverHint")}
              onChange={(v) => setView({ ...view, failoverEnabled: v })}
            />
            <Toggle
              checked={view.dailyHealthCheck}
              label={t("router.dailyCheck")}
              hint={t("router.dailyCheckHint")}
              onChange={(v) => setView({ ...view, dailyHealthCheck: v })}
            />
          </div>
        </div>
      </section>

      <section className="settings-section">
        <div className="settings-section__head">
          <div>
            <div className="settings-section__title">{t("router.freeEndpoints")}</div>
            <div className="settings-section__desc">{t("router.freeEndpointsHint")}</div>
          </div>
          <div className="settings-section__actions">
            <button type="button" className="btn btn--small" disabled={!!busy || view.freeEndpoints.length === 0} onClick={() => void refreshFree()}>
              {busy === "free" ? t("router.fetching") : t("router.fetchFree")}
            </button>
          </div>
        </div>
        <div className="settings-section__body">
          {view.freeEndpoints.length > 0 ? (
            <div className="router-chips">
              {view.freeEndpoints.map((u) => (
                <span key={u} className="router-chip">
                  <span className="router-chip__text" title={u}>{u}</span>
                  <button
                    type="button"
                    className="router-chip__remove"
                    aria-label={t("router.remove")}
                    onClick={() => setView({ ...view, freeEndpoints: view.freeEndpoints.filter((x) => x !== u) })}
                  >
                    ×
                  </button>
                </span>
              ))}
            </div>
          ) : (
            <div className="router-empty">{t("router.noEndpoints")}</div>
          )}
          <div className="router-add-row">
            <input
              className="mem-input"
              value={endpointDraft}
              onChange={(e) => setEndpointDraft(e.target.value)}
              onKeyDown={(e) => { if (e.key === "Enter") addEndpoint(); }}
              placeholder="https://opencode.ai/zen/v1"
            />
            <button type="button" className="btn btn--small" onClick={addEndpoint} disabled={!endpointDraft.trim()}>{t("router.add")}</button>
          </div>
          {view.freeModels.length > 0 ? (
            <div className="router-free-meta">
              <span className="router-pill router-pill--ok">{t("router.freeModelCount").replace("{n}", String(view.freeModels.length))}</span>
              <span className="router-free-sample">{view.freeModels.slice(0, 6).map((m) => m.id).join(" · ")}{view.freeModels.length > 6 ? " …" : ""}</span>
            </div>
          ) : null}
        </div>
      </section>

      <section className="settings-section">
        <div className="settings-section__head">
          <div>
            <div className="settings-section__title">{t("router.tiersTitle")}</div>
            <div className="settings-section__desc">{t("router.tiersDesc")}</div>
          </div>
          <div className="settings-section__actions">
            <button type="button" className="btn btn--small" disabled={!!busy} onClick={() => void autoFillTiers()}>
              {busy === "autofill" ? t("router.autofilling") : t("router.autofill")}
            </button>
          </div>
        </div>
        <div className="settings-section__body router-tiers">
          {TIER_KEYS.map((tier) => (
            <div key={tier} className={`router-tier router-tier--${tier}`}>
              <div className="router-tier__head">
                <div className="router-tier__title">{t(`router.tier.${tier}`)}</div>
                <div className="router-tier__desc">{t(`router.tierDesc.${tier}`)}</div>
              </div>
              <div className="router-tier__slots">
                {SLOT_KEYS.map((slot) => (
                  <label key={slot} className="router-slot">
                    <span className="router-slot__label">{t(`router.slot.${slot}`)}</span>
                    <select
                      className="mem-select"
                      value={view[tier][slot]}
                      onChange={(e) => setTier(tier, slot, e.target.value)}
                    >
                      <option value="">{t("router.none")}</option>
                      {view.modelOptions.map((opt) => (
                        <option key={opt} value={opt}>{opt}</option>
                      ))}
                    </select>
                  </label>
                ))}
              </div>
            </div>
          ))}
        </div>
      </section>

      <section className="settings-section">
        <div className="settings-section__head">
          <div>
            <div className="settings-section__title">{t("router.testTitle")}</div>
            <div className="settings-section__desc">{t("router.testDesc")}</div>
          </div>
          <div className="settings-section__actions">
            <button type="button" className="btn btn--primary btn--small" disabled={!!busy} onClick={() => void runClassify()}>
              {t("router.classifyOnly")}
            </button>
          </div>
        </div>
        <div className="settings-section__body">
          <textarea
            className="mem-input router-test-input"
            rows={3}
            value={testText}
            onChange={(e) => setTestText(e.target.value)}
            placeholder={t("router.testPlaceholder")}
          />
          <div className="router-test-controls">
            <label className="router-slot">
              <span className="router-slot__label">{t("router.source")}</span>
              <select className="mem-select" value={testSource} onChange={(e) => setTestSource(e.target.value)}>
                <option value="chat">chat</option>
                <option value="chapter_analyze">chapter_analyze</option>
                <option value="chapter_gen">chapter_gen</option>
                <option value="outline">outline</option>
                <option value="title_gen">title_gen</option>
                <option value="summary">summary</option>
              </select>
            </label>
            <label className="router-slot">
              <span className="router-slot__label">{t("router.files")}</span>
              <input className="mem-input" type="number" min={0} value={testFiles} onChange={(e) => setTestFiles(Number(e.target.value) || 0)} />
            </label>
            <label className="router-check">
              <input type="checkbox" checked={testLongOut} onChange={(e) => setTestLongOut(e.target.checked)} />
              <span>{t("router.longOut")}</span>
            </label>
            <label className="router-check">
              <input type="checkbox" checked={testTools} onChange={(e) => setTestTools(e.target.checked)} />
              <span>{t("router.tools")}</span>
            </label>
          </div>
          {classify ? (
            <div className="router-result">
              <div className="router-result__row">
                <span className={`router-pill ${difficultyTone(classify.difficulty)}`}>{classify.difficulty}</span>
                {classify.elevated ? <span className="router-pill router-pill--muted">{t("router.elevated")}</span> : null}
                <span className="router-result__meta">{t("router.baseTier")}: {classify.baseTier}</span>
              </div>
              <div className="router-result__reasons">{classify.reasons.map((r) => formatClassifyReason(r, locale)).join(" · ")}</div>
              <div className="router-result__chain">
                <div><span>{t("router.slot.primary")}</span><strong>{shortModel(classify.primary)}</strong></div>
                <div><span>{t("router.slot.backup")}</span><strong>{shortModel(classify.backup)}</strong></div>
                <div><span>{t("router.slot.floor")}</span><strong>{shortModel(classify.floor)}</strong></div>
              </div>
              {!classify.primary && !classify.backup && !classify.floor ? (
                <div className="router-result__meta">{t("router.classifyEmptySlots")}</div>
              ) : null}
            </div>
          ) : null}
        </div>
      </section>
    </div>
  );
}

function Toggle({ checked, label, hint, onChange }: { checked: boolean; label: string; hint: string; onChange: (v: boolean) => void }) {
  return (
    <label className="router-toggle">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span className="router-toggle__copy">
        <span className="router-toggle__label">{label}</span>
        <span className="router-toggle__hint">{hint}</span>
      </span>
    </label>
  );
}

export function CallLogsSettingsPage() {
  const t = useT();
  const [stats, setStats] = useState<StatsView | null>(null);
  const [tasks, setTasks] = useState<TaskView[]>([]);
  const [selected, setSelected] = useState<TaskView | null>(null);
  const [includeHealth, setIncludeHealth] = useState(false);

  const load = useCallback(async () => {
    try {
      const [s, list] = await Promise.all([
        app.RouterCallStats(),
        app.ListRouterTasks(100, includeHealth),
      ]);
      setStats(s as StatsView);
      setTasks(list as TaskView[]);
    } catch {
      /* ignore */
    }
  }, [includeHealth]);

  useEffect(() => {
    void load();
  }, [load]);

  const pct = (n: number) => `${Math.round((n || 0) * 100)}%`;

  return (
    <div className="router-page call-logs-page">
      <section className="settings-section">
        <div className="settings-section__head">
          <div>
            <div className="settings-section__title">{t("logs.overviewTitle")}</div>
            <div className="settings-section__desc">{t("logs.overviewDesc")}</div>
          </div>
          <div className="settings-section__actions">
            <label className="router-check">
              <input type="checkbox" checked={includeHealth} onChange={(e) => setIncludeHealth(e.target.checked)} />
              <span>{t("logs.includeHealth")}</span>
            </label>
            <button type="button" className="btn btn--small" onClick={() => void load()}>{t("logs.refresh")}</button>
          </div>
        </div>
        <div className="settings-section__body">
          {stats ? (
            <div className="router-stats-grid">
              <Stat label={t("logs.userTasks")} value={stats.userTasks} />
              <Stat label={t("logs.modelCalls")} value={stats.modelCalls} />
              <Stat label={t("logs.visibleReplies")} value={stats.visibleReplies} />
              <Stat label={t("logs.billable")} value={stats.billable} />
              <Stat label={t("logs.freeCalls")} value={stats.freeCalls} />
              <Stat label={t("logs.lowCalls")} value={stats.lowCalls} />
              <Stat label={t("logs.highCalls")} value={stats.highCalls} />
              <Stat label={t("logs.autoSwitch")} value={stats.autoSwitchTasks} />
              <Stat label={t("logs.freeHitRate")} value={pct(stats.freeHitRate)} />
              <Stat label={t("logs.lowHitRate")} value={pct(stats.lowHitRate)} />
              <Stat label={t("logs.avgCalls")} value={(stats.avgModelCalls || 0).toFixed(2)} />
              <Stat label={t("logs.switchRate")} value={pct(stats.switchSuccessRate)} />
            </div>
          ) : (
            <div className="router-empty">{t("logs.empty")}</div>
          )}
          {stats ? (
            <div className="router-effect">
              <div className="router-effect__item">{t("logs.lightSummary").replace("{total}", String(stats.lightTasks)).replace("{free}", String(stats.lightFreeDone))}</div>
              <div className="router-effect__item">{t("logs.mediumSummary").replace("{total}", String(stats.mediumTasks)).replace("{low}", String(stats.mediumLowDone))}</div>
              <div className="router-effect__item">{t("logs.heavySummary").replace("{total}", String(stats.heavyTasks))}</div>
            </div>
          ) : null}
        </div>
      </section>

      <section className="settings-section">
        <div className="settings-section__head">
          <div>
            <div className="settings-section__title">{t("logs.listTitle")}</div>
            <div className="settings-section__desc">{t("logs.listDesc")}</div>
          </div>
        </div>
        <div className="settings-section__body">
          {tasks.length === 0 ? (
            <div className="router-empty">{t("logs.empty")}</div>
          ) : (
            <div className="router-task-table">
              <div className="router-task-table__head">
                <span>{t("logs.colTime")}</span>
                <span>{t("logs.colSource")}</span>
                <span>{t("logs.colLevel")}</span>
                <span>{t("logs.colModel")}</span>
                <span>{t("logs.colCalls")}</span>
                <span>{t("logs.colResult")}</span>
              </div>
              {tasks.map((task) => (
                <button
                  key={task.id}
                  type="button"
                  className={`router-task-row${selected?.id === task.id ? " router-task-row--active" : ""}`}
                  onClick={() => setSelected(selected?.id === task.id ? null : task)}
                >
                  <span>{task.startedAt}</span>
                  <span>{task.source}</span>
                  <span><span className={`router-pill ${difficultyTone(task.difficulty)}`}>{task.difficulty}</span></span>
                  <span className="router-task-row__model" title={task.finalRef}>{shortModel(task.finalRef)}</span>
                  <span>{task.modelCalls}</span>
                  <span><span className={`router-pill ${resultTone(task.result)}`}>{task.result}</span></span>
                </button>
              ))}
            </div>
          )}

          {selected ? (
            <div className="router-task-detail">
              <div className="router-task-detail__head">
                <div>
                  <div className="router-task-detail__id">{selected.id}</div>
                  <div className="router-task-detail__sub">{selected.reasons?.join(" · ") || "—"}</div>
                </div>
                <button type="button" className="btn btn--small" onClick={() => setSelected(null)}>{t("logs.close")}</button>
              </div>
              <div className="router-result__chain">
                <div><span>{t("router.slot.primary")}</span><strong>{shortModel(selected.primaryRef)}</strong></div>
                <div><span>{t("logs.colModel")}</span><strong>{shortModel(selected.finalRef)}</strong></div>
                <div><span>{t("logs.billable")}</span><strong>{selected.billable}</strong></div>
              </div>
              <ol className="router-attempts">
                {selected.attempts.map((a) => (
                  <li key={a.index}>
                    <span className={`router-pill ${resultTone(a.result)}`}>{a.result}</span>
                    <strong>{shortModel(a.ref)}</strong>
                    <span className="router-attempts__meta">{a.slot} · {a.durationMs}ms{a.reason ? ` · ${a.reason}` : ""}</span>
                  </li>
                ))}
              </ol>
            </div>
          ) : null}
        </div>
      </section>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="router-stat">
      <div className="router-stat-value">{value}</div>
      <div className="router-stat-label">{label}</div>
    </div>
  );
}
