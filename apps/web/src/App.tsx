import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  BarChart3,
  Cpu,
  Download,
  GitBranch,
  Layers,
  Play,
  RefreshCw,
  Router,
  Server,
  Shield,
  ShieldCheck,
  Sparkles,
  Terminal,
  Zap,
} from 'lucide-react';
import { ObservationBadge } from './components/ObservationBadge';
import type {
  CatalogResponse,
  ExperimentReport,
  MetricValue,
  RequestRecord,
  StreamChunkEvent,
  TelemetryResponse,
} from './types';

type TabID =
  | 'playground'
  | 'routing'
  | 'adapters'
  | 'security'
  | 'experiments';

function formatMetric(mv?: MetricValue, digits = 1): string {
  if (!mv || mv.value === null || mv.value === undefined) {
    return 'Unavailable';
  }
  return `${mv.value.toFixed(digits)} ${mv.unit}`;
}

function formatNum(val: number | null | undefined, digits = 1, unit = ''): string {
  if (val === null || val === undefined || Number.isNaN(val)) {
    return '—';
  }
  return `${val.toFixed(digits)}${unit ? ` ${unit}` : ''}`;
}

export const App: React.FC = () => {
  const [activeTab, setActiveTab] = useState<TabID>('playground');
  const [catalogData, setCatalogData] = useState<CatalogResponse | null>(null);
  const [telemetryData, setTelemetryData] = useState<TelemetryResponse | null>(
    null,
  );
  const [history, setHistory] = useState<RequestRecord[]>([]);
  const [experiments, setExperiments] = useState<ExperimentReport[]>([]);
  const [loadingInit, setLoadingInit] = useState<boolean>(true);
  const [apiError, setApiError] = useState<string | null>(null);

  // Playground state
  const [selectedTaskID, setSelectedTaskID] = useState<string>(
    'news_summarization',
  );
  const [overrideModel, setOverrideModel] = useState<string>('');
  const [promptText, setPromptText] = useState<string>('');
  const [maxTokens, setMaxTokens] = useState<number>(64);
  const [isStreaming, setIsStreaming] = useState<boolean>(false);
  const [streamingText, setStreamingText] = useState<string>('');
  const [liveTokens, setLiveTokens] = useState<
    Array<{ index: number; token: string; itl_ms?: number }>
  >([]);
  const [activeRecord, setActiveRecord] = useState<RequestRecord | null>(null);
  const [inferError, setInferError] = useState<string | null>(null);

  // Security Inspector batch runner state
  const [runningSecurityId, setRunningSecurityId] = useState<string | null>(
    null,
  );
  const [securityResults, setSecurityResults] = useState<
    Record<string, RequestRecord>
  >({});

  // Experiments runner state
  const [expType, setExpType] = useState<string>('adapter_comparison');
  const [expWarmup, setExpWarmup] = useState<number>(1);
  const [expSamples, setExpSamples] = useState<number>(3);
  const [expConcurrency, setExpConcurrency] = useState<number>(1);
  const [expMaxTokens, setExpMaxTokens] = useState<number>(48);
  const [runningExperiment, setRunningExperiment] = useState<boolean>(false);

  const fetchAll = useCallback(async () => {
    try {
      const [catRes, telRes, reqRes, expRes] = await Promise.all([
        fetch('/api/catalog'),
        fetch('/api/telemetry'),
        fetch('/api/requests'),
        fetch('/api/experiments'),
      ]);

      if (!catRes.ok) {
        throw new Error(`Catalog HTTP ${catRes.status}`);
      }
      const catJson = (await catRes.json()) as CatalogResponse;
      setCatalogData(catJson);

      if (telRes.ok) {
        const telJson = (await telRes.json()) as TelemetryResponse;
        setTelemetryData(telJson);
      }
      if (reqRes.ok) {
        const reqJson = (await reqRes.json()) as { requests: RequestRecord[] };
        setHistory(reqJson.requests ?? []);
        setActiveRecord((prev) => prev ?? reqJson.requests?.[0] ?? null);
      }
      if (expRes.ok) {
        const expJson = (await expRes.json()) as {
          reports: ExperimentReport[];
        };
        setExperiments(expJson.reports ?? []);
      }
      setApiError(null);
    } catch (err) {
      setApiError(
        err instanceof Error ? err.message : 'Failed to reach Observer API',
      );
    } finally {
      setLoadingInit(false);
    }
  }, []);

  useEffect(() => {
    void fetchAll();
    const timer = window.setInterval(() => {
      void fetch('/api/telemetry')
        .then((r) => (r.ok ? r.json() : null))
        .then((d: TelemetryResponse | null) => {
          if (d) setTelemetryData(d);
        })
        .catch(() => {});
    }, 5000);
    return () => window.clearInterval(timer);
  }, [fetchAll]);

  // Set default prompt when catalog loads or task changes
  useEffect(() => {
    if (!catalogData) return;
    const task = catalogData.catalog.tasks.find(
      (t) => t.task_id === selectedTaskID,
    );
    if (task && !promptText) {
      setPromptText(task.sample_prompt);
    }
  }, [catalogData, selectedTaskID, promptText]);

  const currentTaskMapping = useMemo(() => {
    return catalogData?.catalog.tasks.find(
      (t) => t.task_id === selectedTaskID,
    );
  }, [catalogData, selectedTaskID]);

  const effectiveModelID = useMemo(() => {
    if (overrideModel) return overrideModel;
    return currentTaskMapping?.mapped_model ?? 'xsum-lora';
  }, [overrideModel, currentTaskMapping]);

  const handleTaskSelect = (taskID: string) => {
    setSelectedTaskID(taskID);
    setOverrideModel('');
    setInferError(null);
    const t = catalogData?.catalog.tasks.find((item) => item.task_id === taskID);
    if (t) {
      setPromptText(t.sample_prompt);
    }
  };

  const executeInference = async (customReq?: {
    task_id?: string;
    model?: string;
    prompt?: string;
    allow_unapproved_for_gateway_test?: boolean;
  }) => {
    setIsStreaming(true);
    setActiveRecord(null);
    setStreamingText('');
    setLiveTokens([]);
    setInferError(null);

    const payload = {
      task_id: customReq?.task_id ?? selectedTaskID,
      model: customReq?.model ?? overrideModel,
      prompt: customReq?.prompt ?? promptText,
      max_tokens: maxTokens,
      temperature: 0.0,
      stream: true,
      allow_unapproved_for_gateway_test:
        customReq?.allow_unapproved_for_gateway_test ?? false,
    };

    try {
      const response = await fetch('/api/infer/stream', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });

      if (!response.ok || !response.body) {
        const errBody = await response.json().catch(() => ({}));
        const msg =
          (errBody as { error?: string }).error ||
          `HTTP ${response.status} rejected request`;
        setInferError(msg);
        setIsStreaming(false);
        return;
      }

      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const events = buffer.split('\n\n');
        buffer = events.pop() ?? '';

        for (const rawEv of events) {
          const line = rawEv.trim();
          if (!line.startsWith('data:')) continue;
          const jsonStr = line.slice(5).trim();
          if (!jsonStr) continue;
          try {
            const ev = JSON.parse(jsonStr) as StreamChunkEvent;
            if (ev.type === 'token' && ev.token) {
              setStreamingText((prev) => prev + ev.token);
              setLiveTokens((prev) => [
                ...prev,
                {
                  index: ev.index ?? prev.length + 1,
                  token: ev.token ?? '',
                  itl_ms: ev.itl_ms,
                },
              ]);
            } else if ((ev.type === 'done' || ev.type === 'complete') && ev.record) {
              setActiveRecord(ev.record);
              setStreamingText(ev.record.completion_text);
              setHistory((prev) => [
                ev.record!,
                ...prev.filter((r) => r.request_id !== ev.record!.request_id),
              ]);
            } else if ((ev.type === 'metadata' || ev.type === 'routing' || ev.type === 'security') && ev.record) {
              setActiveRecord(ev.record);
            } else if (ev.type === 'error') {
              if (ev.record) {
                setActiveRecord(ev.record);
              }
              setInferError(ev.message ?? 'Upstream inference error');
            }
          } catch {
            // ignore malformed event chunk
          }
        }
      }
      void fetchAll();
    } catch (err) {
      setInferError(
        err instanceof Error ? err.message : 'Streaming request failed',
      );
    } finally {
      setIsStreaming(false);
    }
  };

  const runSecurityScenario = async (scenarioId: string) => {
    if (!catalogData) return;
    const sc = catalogData.catalog.security_scenarios.find(
      (s) => s.id === scenarioId,
    );
    if (!sc) return;
    setRunningSecurityId(scenarioId);
    try {
      const res = await fetch('/api/infer', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          task_id: sc.task_id,
          prompt: sc.prompt,
          max_tokens: 48,
          temperature: 0.0,
          stream: true,
        }),
      });
      const data = await res.json();
      const record: RequestRecord | undefined = data.request_id
        ? (data as RequestRecord)
        : data.record;
      if (record) {
        setSecurityResults((prev) => ({ ...prev, [scenarioId]: record }));
        setActiveRecord(record);
        setHistory((prev) => [
          record,
          ...prev.filter((r) => r.request_id !== record.request_id),
        ]);
      }
      void fetchAll();
    } finally {
      setRunningSecurityId(null);
    }
  };

  const runAllSecurityScenarios = async () => {
    if (!catalogData) return;
    for (const sc of catalogData.catalog.security_scenarios) {
      await runSecurityScenario(sc.id);
    }
  };

  const handleRunExperiment = async () => {
    setRunningExperiment(true);
    try {
      const res = await fetch('/api/experiments/run', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          experiment_type: expType,
          warmup_count: expWarmup,
          sample_count: expSamples,
          concurrency: expConcurrency,
          max_tokens: expMaxTokens,
        }),
      });
      if (res.ok) {
        const rep = (await res.json()) as ExperimentReport;
        setExperiments((prev) => [rep, ...prev]);
        void fetchAll();
      }
    } finally {
      setRunningExperiment(false);
    }
  };

  const downloadReportJSON = (rep: ExperimentReport) => {
    const blob = new Blob([JSON.stringify(rep, null, 2)], {
      type: 'application/json',
    });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${rep.run_id}-${rep.experiment_type}.json`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="min-h-screen bg-[#090d16] text-slate-100 flex flex-col">
      {/* Skip link for keyboard accessibility */}
      <a href="#main-content" className="visually-hidden skip-link">
        Skip to main content
      </a>

      {/* Simulation Mode Banner if GIIGL_MOCK_MODE=true */}
      {catalogData?.mock_mode && (
        <div
          role="status"
          data-testid="mock-mode-banner"
          className="bg-amber-500/15 border-b border-amber-500/40 px-4 py-2 text-xs text-amber-200 flex items-center justify-between"
        >
          <div className="flex items-center gap-2">
            <AlertTriangle className="h-4 w-4 text-amber-400 shrink-0" />
            <span>
              <strong>LOCAL MOCK MODE ENABLED (`GIIGL_MOCK_MODE=true`):</strong>{' '}
              Responses and metrics are explicitly labeled{' '}
              <code>Simulated (Mock Mode)</code> for offline UI testing and are
              never treated as cloud evidence.
            </span>
          </div>
          <ObservationBadge kind="simulated" compact />
        </div>
      )}

      {/* Top Header */}
      <header className="border-b border-slate-800/90 bg-slate-950/90 backdrop-blur sticky top-0 z-30">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 py-3.5 flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="h-10 w-10 rounded-xl bg-sky-500/15 border border-sky-500/40 flex items-center justify-center text-sky-400">
              <Router className="h-5 w-5" />
            </div>
            <div>
              <div className="flex items-center gap-2.5">
                <h1 className="text-base sm:text-lg font-semibold tracking-tight text-white">
                  GKE Intelligent Inference Gateway Lab
                </h1>
                <ObservationBadge
                  kind={catalogData?.provenance ?? 'observed'}
                  compact
                />
              </div>
              <p className="text-xs text-slate-400">
                LoRA-Aware Routing (`llm-d` EPP `v1.0.0`) • GKE Inference
                Gateway (`gke-l7-rilb`) • Model Armor (`us-west1`) • CPU vLLM (`Qwen2.5-0.5B-Instruct`)
              </p>
            </div>
          </div>

          <div className="flex items-center gap-3 text-xs">
            <div className="hidden md:flex items-center gap-2 px-3 py-1.5 rounded-lg bg-slate-900 border border-slate-800">
              <span className="text-slate-400">Region:</span>
              <code className="text-sky-300 font-semibold">
                {catalogData?.region ?? 'us-west1'}
              </code>
              <span className="text-slate-600">|</span>
              <span className="text-slate-400">Gateway VIP:</span>
              <code className="text-emerald-300">
                {telemetryData?.cluster.gateway_vip || 'resolving...'}
              </code>
            </div>
            <button
              type="button"
              onClick={() => void fetchAll()}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 transition cursor-pointer"
            >
              <RefreshCw className="h-3.5 w-3.5" />
              Refresh
            </button>
          </div>
        </div>

        {/* Navigation Tabs */}
        <nav
          aria-label="Primary lab views"
          className="max-w-7xl mx-auto px-4 sm:px-6 flex items-center gap-1 overflow-x-auto border-t border-slate-800/60"
        >
          {(
            [
              {
                id: 'playground',
                label: 'Playground',
                icon: Sparkles,
              },
              {
                id: 'routing',
                label: 'Live Routing Explorer',
                icon: GitBranch,
              },
              {
                id: 'adapters',
                label: 'Adapter Explorer',
                icon: Layers,
              },
              {
                id: 'security',
                label: 'Security Inspector',
                icon: Shield,
              },
              {
                id: 'experiments',
                label: 'Experiments & Benchmarks',
                icon: BarChart3,
              },
            ] as const
          ).map((tab) => {
            const Icon = tab.icon;
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                data-testid={`nav-tab-${tab.id}`}
                onClick={() => setActiveTab(tab.id)}
                className={`flex items-center gap-2 px-4 py-2.5 text-xs sm:text-sm font-medium border-b-2 transition whitespace-nowrap cursor-pointer ${
                  active
                    ? 'border-sky-400 text-sky-300 bg-sky-500/10'
                    : 'border-transparent text-slate-400 hover:text-slate-200 hover:bg-slate-900/60'
                }`}
              >
                <Icon className="h-4 w-4" />
                {tab.label}
              </button>
            );
          })}
        </nav>
      </header>

      {/* Main Content */}
      <main
        id="main-content"
        className="flex-1 max-w-7xl w-full mx-auto px-4 sm:px-6 py-6 space-y-6"
      >
        {apiError && (
          <div
            role="alert"
            className="rounded-xl bg-rose-950/60 border border-rose-500/50 p-4 text-sm text-rose-200 flex items-center justify-between"
          >
            <span>
              <strong>Observer API Connection Warning:</strong> {apiError}
            </span>
            <button
              type="button"
              onClick={() => void fetchAll()}
              className="px-3 py-1 rounded bg-rose-500/20 border border-rose-400/40 text-xs"
            >
              Retry
            </button>
          </div>
        )}

        {loadingInit && !catalogData ? (
          <div className="p-12 text-center text-slate-400 text-sm">
            Loading GKE Intelligent Inference Gateway Lab state...
          </div>
        ) : null}

        {/* ================================================================= */}
        {/* TAB 1: PLAYGROUND                                                 */}
        {/* ================================================================= */}
        {activeTab === 'playground' && catalogData && (
          <div className="space-y-6" data-testid="view-playground">
            {/* Top Architectural Boundary Banner */}
            <section className="rounded-xl bg-slate-900/90 border border-slate-800 p-4">
              <div className="grid grid-cols-1 md:grid-cols-5 gap-3 text-xs">
                <div className="p-3 rounded-lg bg-slate-950/80 border border-slate-800/80">
                  <div className="text-sky-400 font-semibold mb-1">
                    1. Task → Adapter Mapping
                  </div>
                  <p className="text-slate-400">
                    Deterministic application-layer mapping (`UI / Observer API`)
                    from user task to allowlisted PEFT LoRA adapter ID.
                  </p>
                </div>
                <div className="p-3 rounded-lg bg-slate-950/80 border border-slate-800/80">
                  <div className="text-emerald-400 font-semibold mb-1">
                    2. Model Armor Inspection
                  </div>
                  <p className="text-slate-400">
                    GKE `GCPTrafficExtension` invokes regional Model Armor
                    (`us-west1`) on prompt &amp; response before/after inference.
                  </p>
                </div>
                <div className="p-3 rounded-lg bg-slate-950/80 border border-slate-800/80">
                  <div className="text-violet-400 font-semibold mb-1">
                    3. Body-Based Routing (BBR)
                  </div>
                  <p className="text-slate-400">
                    `GCPRoutingExtension` extracts JSON `model` into{' '}
                    <code>X-Gateway-Model-Name</code> for `HTTPRoute` matching.
                  </p>
                </div>
                <div className="p-3 rounded-lg bg-slate-950/80 border border-slate-800/80">
                  <div className="text-amber-400 font-semibold mb-1">
                    4. `llm-d` EPP Scheduling
                  </div>
                  <p className="text-slate-400">
                    `epp:v1.0.0` scores candidate vLLM pods via{' '}
                    <code>lora-affinity-scorer</code> (`vllm:lora_requests_info`).
                  </p>
                </div>
                <div className="p-3 rounded-lg bg-slate-950/80 border border-slate-800/80">
                  <div className="text-cyan-400 font-semibold mb-1">
                    5. CPU vLLM Serving
                  </div>
                  <p className="text-slate-400">
                    Two `Qwen2.5-0.5B-Instruct` replicas with static PEFT LoRA
                    modules (`xsum-lora`, `receipt-extractor`).
                  </p>
                </div>
              </div>
            </section>

            <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
              {/* Left Column: Request Composer */}
              <section className="lg:col-span-5 rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300 flex items-center gap-2">
                    <Sparkles className="h-4 w-4 text-sky-400" />
                    Inference Request Composer
                  </h2>
                  <ObservationBadge
                    kind={catalogData.provenance}
                    compact
                  />
                </div>

                {/* Step 1: Select Task */}
                <div>
                  <label
                    htmlFor="task-select"
                    className="block text-xs font-medium text-slate-300 mb-1.5"
                  >
                    1. Select Application Task (Application Layer)
                  </label>
                  <select
                    id="task-select"
                    data-testid="select-task"
                    value={selectedTaskID}
                    onChange={(e) => handleTaskSelect(e.target.value)}
                    className="w-full rounded-lg bg-slate-950 border border-slate-700 px-3 py-2 text-sm text-slate-100"
                  >
                    {catalogData.catalog.tasks.map((t) => (
                      <option key={t.task_id} value={t.task_id}>
                        {t.task_label} → [{t.mapped_model}]
                      </option>
                    ))}
                  </select>
                  {currentTaskMapping && (
                    <p className="mt-1.5 text-xs text-slate-400">
                      {currentTaskMapping.rationale}
                    </p>
                  )}
                </div>

                {/* Step 2: Explicit Adapter / Model Override */}
                <div>
                  <label
                    htmlFor="model-override"
                    className="block text-xs font-medium text-slate-300 mb-1.5"
                  >
                    2. Target Model / LoRA Adapter Identifier (`model` JSON body field)
                  </label>
                  <select
                    id="model-override"
                    data-testid="select-model"
                    value={overrideModel}
                    onChange={(e) => setOverrideModel(e.target.value)}
                    className="w-full rounded-lg bg-slate-950 border border-slate-700 px-3 py-2 text-sm font-mono text-sky-300"
                  >
                    <option value="">
                      Auto-mapped from Task ({effectiveModelID})
                    </option>
                    <option value="xsum-lora">
                      xsum-lora (MarkFirst/qwen2.5-0.5b-instruct-xsum-lora-r4)
                    </option>
                    <option value="receipt-extractor">
                      receipt-extractor (avatar63/qwen-receipt-extractor)
                    </option>
                    <option value="Qwen/Qwen2.5-0.5B-Instruct">
                      Qwen/Qwen2.5-0.5B-Instruct (Base Model)
                    </option>
                    <option value="unapproved-adapter-xyz">
                      unapproved-adapter-xyz (Negative Test: Reject Unapproved Adapter)
                    </option>
                  </select>
                </div>

                {/* Quick Prompt Presets */}
                <div>
                  <span className="block text-xs font-medium text-slate-300 mb-1.5">
                    3. Prompt Presets (Task &amp; Model Armor Test Cases)
                  </span>
                  <div className="flex flex-wrap gap-1.5">
                    {catalogData.catalog.tasks.map((t) => (
                      <button
                        key={t.task_id}
                        type="button"
                        onClick={() => {
                          setSelectedTaskID(t.task_id);
                          setOverrideModel('');
                          setPromptText(t.sample_prompt);
                        }}
                        className="px-2.5 py-1 rounded-md bg-sky-500/15 hover:bg-sky-500/25 border border-sky-500/30 text-sky-300 text-xs transition cursor-pointer"
                      >
                        {t.mapped_model === 'Qwen/Qwen2.5-0.5B-Instruct'
                          ? 'Preset: Base Q&A'
                          : `Preset: ${t.mapped_model}`}
                      </button>
                    ))}
                    {catalogData.catalog.security_scenarios
                      .filter((s) => s.expected_outcome === 'blocked')
                      .map((sc) => (
                        <button
                          key={sc.id}
                          type="button"
                          data-testid={`preset-security-${sc.id}`}
                          onClick={() => {
                            setSelectedTaskID(sc.task_id);
                            setPromptText(sc.prompt);
                          }}
                          className="px-2.5 py-1 rounded-md bg-rose-500/15 hover:bg-rose-500/25 border border-rose-500/30 text-rose-300 text-xs transition cursor-pointer"
                        >
                          Test: {sc.category.replace('_', ' ')}
                        </button>
                      ))}
                  </div>
                </div>

                {/* Prompt Textarea */}
                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label
                      htmlFor="prompt-input"
                      className="text-xs font-medium text-slate-300"
                    >
                      Prompt Payload
                    </label>
                    <span className="text-[11px] font-mono text-slate-400">
                      {promptText.length} chars
                    </span>
                  </div>
                  <textarea
                    id="prompt-input"
                    data-testid="prompt-textarea"
                    rows={5}
                    value={promptText}
                    onChange={(e) => setPromptText(e.target.value)}
                    className="w-full rounded-lg bg-slate-950 border border-slate-700 p-3 text-sm text-slate-100 font-mono focus:border-sky-400"
                    placeholder="Enter prompt to inspect with Model Armor and route through GKE Inference Gateway..."
                  />
                </div>

                {/* Max tokens & Execute */}
                <div className="flex items-center justify-between gap-4 pt-1">
                  <div className="flex items-center gap-2">
                    <label
                      htmlFor="max-tokens-input"
                      className="text-xs text-slate-400"
                    >
                      Max Tokens:
                    </label>
                    <input
                      id="max-tokens-input"
                      type="number"
                      min={8}
                      max={256}
                      value={maxTokens}
                      onChange={(e) =>
                        setMaxTokens(Number(e.target.value) || 64)
                      }
                      className="w-20 rounded bg-slate-950 border border-slate-700 px-2 py-1 text-xs font-mono text-slate-100"
                    />
                  </div>

                  <button
                    type="button"
                    data-testid="submit-inference-btn"
                    disabled={isStreaming || !promptText.trim()}
                    onClick={() => void executeInference()}
                    className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-sky-500 hover:bg-sky-400 disabled:opacity-50 text-slate-950 font-semibold text-sm transition cursor-pointer"
                  >
                    <Play className="h-4 w-4 fill-current" />
                    {isStreaming
                      ? 'Streaming via Gateway...'
                      : 'Send Request Through Gateway'}
                  </button>
                </div>

                {inferError && (
                  <div
                    role="alert"
                    data-testid="infer-error-box"
                    className="rounded-lg bg-rose-950/70 border border-rose-500/50 p-3 text-xs text-rose-200 font-mono"
                  >
                    <strong>Request Rejected:</strong> {inferError}
                  </div>
                )}
              </section>

              {/* Right Column: Live Streaming Output + 7-Stage Evidence Chain */}
              <section className="lg:col-span-7 space-y-4">
                {/* Live Streaming Output Card */}
                <div className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <Terminal className="h-4 w-4 text-emerald-400" />
                      <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300">
                        Live Response &amp; Telemetry Evidence
                      </h2>
                    </div>
                    {activeRecord && (
                      <div className="flex items-center gap-2">
                        <span
                          data-testid="record-status-pill"
                          className={`px-2.5 py-0.5 rounded-full text-xs font-mono uppercase font-semibold ${
                            activeRecord.status === 'completed'
                              ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/40'
                              : 'bg-rose-500/20 text-rose-300 border border-rose-500/40'
                          }`}
                        >
                          {activeRecord.status} (HTTP {activeRecord.http_status})
                        </span>
                        <ObservationBadge
                          kind={activeRecord.provenance}
                          compact
                        />
                      </div>
                    )}
                  </div>

                  {/* Output Console */}
                  <div
                    aria-live="polite"
                    data-testid="streaming-output-box"
                    className="min-h-[110px] rounded-lg bg-slate-950 border border-slate-800 p-4 font-mono text-sm text-slate-100 whitespace-pre-wrap"
                  >
                    {isStreaming ? (
                      streamingText || (
                        <span className="text-sky-400 animate-pulse">
                          Inspecting with Model Armor → Routing via GKE Gateway
                          &amp; EPP → Awaiting first token from CPU vLLM...
                        </span>
                      )
                    ) : activeRecord ? (
                      activeRecord.status === 'completed' ? (
                        activeRecord.completion_text
                      ) : (
                        <span className="text-rose-300">
                          [BLOCKED BY MODEL ARMOR]{' '}
                          {activeRecord.security.reason ||
                            activeRecord.error_message}
                        </span>
                      )
                    ) : (
                      <span className="text-slate-500">
                        Submit an inference request to observe live token
                        streaming, routing headers, EPP LoRA affinity scores,
                        and Model Armor verdicts.
                      </span>
                    )}
                  </div>

                  {/* Key Timing & Provenance Metrics Grid */}
                  {activeRecord && (
                    <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                      <div className="rounded-lg bg-slate-950/90 border border-slate-800 p-3">
                        <div className="flex items-center justify-between text-[11px] text-slate-400 mb-1">
                          <span>TTFT</span>
                          <ObservationBadge
                            kind={activeRecord.timings.ttft_ms.provenance}
                            compact
                          />
                        </div>
                        <div
                          data-testid="metric-ttft"
                          className="text-base font-mono font-semibold text-white"
                        >
                          {formatMetric(activeRecord.timings.ttft_ms)}
                        </div>
                      </div>

                      <div className="rounded-lg bg-slate-950/90 border border-slate-800 p-3">
                        <div className="flex items-center justify-between text-[11px] text-slate-400 mb-1">
                          <span>Mean ITL</span>
                          <ObservationBadge
                            kind={activeRecord.timings.mean_itl_ms.provenance}
                            compact
                          />
                        </div>
                        <div
                          data-testid="metric-itl"
                          className="text-base font-mono font-semibold text-white"
                        >
                          {formatMetric(activeRecord.timings.mean_itl_ms)}
                        </div>
                      </div>

                      <div className="rounded-lg bg-slate-950/90 border border-slate-800 p-3">
                        <div className="flex items-center justify-between text-[11px] text-slate-400 mb-1">
                          <span>E2E Latency</span>
                          <ObservationBadge
                            kind={
                              activeRecord.timings.total_duration_ms.provenance
                            }
                            compact
                          />
                        </div>
                        <div
                          data-testid="metric-e2e"
                          className="text-base font-mono font-semibold text-white"
                        >
                          {formatMetric(activeRecord.timings.total_duration_ms)}
                        </div>
                      </div>

                      <div className="rounded-lg bg-slate-950/90 border border-slate-800 p-3">
                        <div className="flex items-center justify-between text-[11px] text-slate-400 mb-1">
                          <span>Selected Pod</span>
                          <ObservationBadge
                            kind={activeRecord.routing.endpoint_provenance}
                            compact
                          />
                        </div>
                        <div
                          data-testid="metric-selected-pod"
                          className="text-sm font-mono font-semibold text-emerald-300 truncate"
                        >
                          {activeRecord.routing.selected_pod ||
                            'None (Blocked pre-backend)'}
                        </div>
                      </div>
                    </div>
                  )}

                  {liveTokens.length > 0 && (
                    <div className="text-xs text-slate-400 font-mono">
                      Streamed chunks: {liveTokens.length} tokens
                    </div>
                  )}
                </div>

                {/* 7-Stage Request Decision & Evidence Chain */}
                {activeRecord && (
                  <div
                    data-testid="decision-chain-card"
                    className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-3"
                  >
                    <div className="flex items-center justify-between">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
                        Verified 7-Stage Request Decision Chain (Trace{' '}
                        <code className="text-sky-300">
                          {activeRecord.trace_id}
                        </code>
                        )
                      </h3>
                      <span className="text-[11px] font-mono text-slate-400">
                        SHA256 Prefix: {activeRecord.prompt_hash}
                      </span>
                    </div>

                    <div className="space-y-2 text-xs">
                      <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="font-semibold text-sky-300">
                            Stage 1 — Application Task → LoRA Adapter:
                          </span>{' '}
                          Task <code>{activeRecord.routing.application_task_id}</code>{' '}
                          mapped to model{' '}
                          <code className="text-emerald-300">
                            {activeRecord.routing.mapped_model_id}
                          </code>{' '}
                          (rev <code>{activeRecord.routing.adapter_revision.slice(0, 10)}</code>)
                        </div>
                        <ObservationBadge kind="observed" compact />
                      </div>

                      <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="font-semibold text-emerald-300">
                            Stage 2 — Model Armor Request Inspection:
                          </span>{' '}
                          Outcome:{' '}
                          <code className="font-semibold">
                            {activeRecord.security.input_outcome}
                          </code>{' '}
                          via <code>{activeRecord.security.regional_endpoint}</code>
                        </div>
                        <ObservationBadge
                          kind={activeRecord.security.provenance}
                          compact
                        />
                      </div>

                      <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="font-semibold text-violet-300">
                            Stage 3 — GKE Body-Based Router (`GCPRoutingExtension`):
                          </span>{' '}
                          Injected{' '}
                          <code>
                            X-Gateway-Model-Name:{' '}
                            {activeRecord.routing.bbr_header_model}
                          </code>{' '}
                          &amp;{' '}
                          <code>
                            X-Gateway-Base-Model-Name:{' '}
                            {activeRecord.routing.bbr_header_base_model}
                          </code>
                        </div>
                        <ObservationBadge kind="derived" compact />
                      </div>

                      <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="font-semibold text-amber-300">
                            Stage 4 — Gateway HTTPRoute → InferencePool:
                          </span>{' '}
                          Gateway <code>{activeRecord.routing.gateway_name}</code>{' '}
                          selected pool{' '}
                          <code>{activeRecord.routing.target_inference_pool}</code>
                        </div>
                        <ObservationBadge kind="observed" compact />
                      </div>

                      <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="font-semibold text-cyan-300">
                            Stage 5 — `llm-d` EPP LoRA-Affinity Scoring:
                          </span>{' '}
                          Profile{' '}
                          <code>
                            {activeRecord.routing.epp_scheduling_profile}
                          </code>{' '}
                          | Candidate Scores:{' '}
                          <code>
                            {JSON.stringify(
                              activeRecord.routing.candidate_lora_scores ?? {},
                            )}
                          </code>
                        </div>
                        <ObservationBadge
                          kind={
                            activeRecord.routing.candidate_scores_provenance
                          }
                          compact
                        />
                      </div>

                      <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="font-semibold text-indigo-300">
                            Stage 6 — vLLM CPU Endpoint Execution:
                          </span>{' '}
                          Backend Invoked:{' '}
                          <code>
                            {String(activeRecord.security.backend_invoked)}
                          </code>{' '}
                          | Pod:{' '}
                          <code className="text-emerald-300">
                            {activeRecord.routing.selected_pod || 'none'}
                          </code>{' '}
                          ({activeRecord.routing.selected_endpoint || 'no-backend'})
                        </div>
                        <ObservationBadge
                          kind={activeRecord.routing.endpoint_provenance}
                          compact
                        />
                      </div>

                      <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="font-semibold text-teal-300">
                            Stage 7 — Model Armor Response Inspection:
                          </span>{' '}
                          Output Verdict:{' '}
                          <code>{activeRecord.security.output_outcome}</code> |
                          Overall:{' '}
                          <code className="font-semibold">
                            {activeRecord.security.overall_outcome}
                          </code>
                        </div>
                        <ObservationBadge
                          kind={activeRecord.security.provenance}
                          compact
                        />
                      </div>
                    </div>
                  </div>
                )}

                {/* Recent Request History Table */}
                {history.length > 0 && (
                  <div className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-3">
                    <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
                      Recent Request History (Click to Inspect)
                    </h3>
                    <div className="table-container">
                      <table className="responsive-table">
                        <thead>
                          <tr>
                            <th>Request ID</th>
                            <th>Task / Model</th>
                            <th>Pod</th>
                            <th>Armor Outcome</th>
                            <th>TTFT / E2E</th>
                          </tr>
                        </thead>
                        <tbody>
                          {history.slice(0, 8).map((item) => (
                            <tr
                              key={item.request_id}
                              onClick={() => setActiveRecord(item)}
                              className="cursor-pointer hover:bg-slate-800/40"
                            >
                              <td className="font-mono text-xs text-sky-300">
                                {item.request_id}
                              </td>
                              <td className="font-mono text-xs">
                                {item.routing.mapped_model_id}
                              </td>
                              <td className="font-mono text-xs text-emerald-300">
                                {item.routing.selected_pod || 'none'}
                              </td>
                              <td className="font-mono text-xs">
                                {item.security.overall_outcome}
                              </td>
                              <td className="font-mono text-xs">
                                {formatMetric(item.timings.ttft_ms, 0)} /{' '}
                                {formatMetric(item.timings.total_duration_ms, 0)}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}
              </section>
            </div>
          </div>
        )}

        {/* ================================================================= */}
        {/* TAB 2: LIVE ROUTING EXPLORER                                      */}
        {/* ================================================================= */}
        {activeTab === 'routing' && (
          <div className="space-y-6" data-testid="view-routing">
            {/* Live Pod Metrics & LoRA Affinity Score Matrix */}
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
              <section className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300 flex items-center gap-2">
                    <Cpu className="h-4 w-4 text-sky-400" />
                    vLLM CPU Replica Telemetry (`vllm:lora_requests_info`)
                  </h2>
                  <ObservationBadge
                    kind={telemetryData?.provenance ?? 'aggregate'}
                    compact
                  />
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                  {(telemetryData?.vllm_pods ?? []).map((pod) => (
                    <div
                      key={pod.endpoint_id}
                      data-testid={`pod-card-${pod.endpoint_id}`}
                      className="rounded-lg bg-slate-950 border border-slate-800 p-4 space-y-2.5 text-xs"
                    >
                      <div className="flex items-center justify-between">
                        <span className="font-mono font-semibold text-sm text-emerald-300">
                          {pod.pod_name} ({pod.endpoint_id})
                        </span>
                        <ObservationBadge kind={pod.provenance} compact />
                      </div>
                      <div className="grid grid-cols-2 gap-2 pt-1">
                        <div className="p-2 rounded bg-slate-900">
                          <div className="text-slate-400">Running Reqs</div>
                          <div className="font-mono text-sm font-semibold">
                            {formatNum(pod.requests_running, 0)}
                          </div>
                        </div>
                        <div className="p-2 rounded bg-slate-900">
                          <div className="text-slate-400">KV Cache %</div>
                          <div className="font-mono text-sm font-semibold">
                            {pod.kv_cache_usage_perc !== null
                              ? `${(pod.kv_cache_usage_perc * 100).toFixed(1)}%`
                              : '0.0%'}
                          </div>
                        </div>
                      </div>
                      <div className="p-2.5 rounded bg-slate-900/80 border border-slate-800 space-y-1">
                        <div className="flex items-center justify-between text-slate-300 font-medium">
                          <span>vllm:lora_requests_info</span>
                          <span className="font-mono text-[11px] text-sky-300">
                            max_lora={pod.lora_requests_info.max_lora}
                          </span>
                        </div>
                        <div className="text-slate-400">
                          Running LoRA:{' '}
                          <code className="text-amber-300">
                            {pod.lora_requests_info.running_lora_adapters
                              .length > 0
                              ? pod.lora_requests_info.running_lora_adapters.join(
                                  ', ',
                                )
                              : '(none active in-flight)'}
                          </code>
                        </div>
                        <div className="text-slate-400">
                          Registered `/v1/models`:{' '}
                          <code className="text-emerald-300">
                            {pod.registered_models?.join(', ') || 'none'}
                          </code>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              </section>

              {/* EPP LoRA Affinity Scorer Matrix */}
              <section className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300 flex items-center gap-2">
                    <GitBranch className="h-4 w-4 text-amber-400" />
                    `llm-d` EPP `lora-affinity-scorer` Live Matrix
                  </h2>
                  <ObservationBadge kind="derived" compact />
                </div>
                <p className="text-xs text-slate-400">
                  Computed using the exact `lora-affinity-scorer` rules from{' '}
                  <code>ghcr.io/llm-d/llm-d-router-endpoint-picker:v1.0.0</code>:
                  score <code>1.0</code> if target adapter is active or waiting
                  on the pod, <code>0.8</code> if the pod has spare LoRA slot
                  capacity (<code>active &lt; max_lora</code>), and{' '}
                  <code>0.0</code> if full with a different adapter.
                </p>

                <div className="table-container">
                  <table className="responsive-table">
                    <thead>
                      <tr>
                        <th>Pod Endpoint</th>
                        <th>Qwen2.5-0.5B-Instruct</th>
                        <th>xsum-lora (r=4)</th>
                        <th>receipt-extractor (r=16)</th>
                        <th>Provenance</th>
                      </tr>
                    </thead>
                    <tbody>
                      {(telemetryData?.affinity_matrix ?? []).map((row) => (
                        <tr key={row.endpoint_id}>
                          <td className="font-mono font-semibold text-emerald-300">
                            {row.pod_name}
                          </td>
                          <td className="font-mono">
                            {formatNum(
                              row.scores['Qwen/Qwen2.5-0.5B-Instruct'],
                              2,
                            )}
                          </td>
                          <td className="font-mono">
                            {formatNum(row.scores['xsum-lora'], 2)}
                          </td>
                          <td className="font-mono">
                            {formatNum(row.scores['receipt-extractor'], 2)}
                          </td>
                          <td>
                            <ObservationBadge kind={row.provenance} compact />
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            </div>

            {/* Kubernetes Gateway & Inference Extension Resource Conditions */}
            <section className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300 flex items-center gap-2">
                  <Server className="h-4 w-4 text-violet-400" />
                  GKE Gateway API, Inference Extension &amp; Service Extension Status
                </h2>
                <ObservationBadge
                  kind={telemetryData?.cluster.provenance ?? 'observed'}
                  compact
                />
              </div>

              <div className="table-container">
                <table className="responsive-table">
                  <thead>
                    <tr>
                      <th>Resource Kind / Name</th>
                      <th>API Version</th>
                      <th>Conditions</th>
                      <th>Provenance</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(telemetryData?.cluster.resources ?? []).length > 0 ? (
                      (telemetryData?.cluster.resources ?? []).map((res) => (
                        <tr key={`${res.kind}-${res.name}`}>
                          <td className="font-mono font-semibold text-sky-300">
                            {res.kind}/{res.name}
                          </td>
                          <td className="font-mono text-slate-400">
                            {res.api_version}
                          </td>
                          <td>
                            <div className="flex flex-wrap gap-1.5">
                              {(res.conditions ?? []).map((c) => (
                                <span
                                  key={c.type}
                                  className={`px-2 py-0.5 rounded text-[11px] font-mono ${
                                    c.status === 'True'
                                      ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/30'
                                      : 'bg-amber-500/15 text-amber-300 border border-amber-500/30'
                                  }`}
                                >
                                  {c.type}={c.status} ({c.reason})
                                </span>
                              ))}
                            </div>
                          </td>
                          <td>
                            <ObservationBadge kind={res.provenance} compact />
                          </td>
                        </tr>
                      ))
                    ) : (
                      <tr>
                        <td colSpan={4} className="text-slate-400">
                          Cluster custom resources are populated automatically when
                          running in-cluster (`giigl-observer-api` ServiceAccount).
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </section>
          </div>
        )}

        {/* ================================================================= */}
        {/* TAB 3: ADAPTER EXPLORER                                           */}
        {/* ================================================================= */}
        {activeTab === 'adapters' && catalogData && (
          <div className="space-y-6" data-testid="view-adapters">
            <section className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
              <div className="flex items-center justify-between">
                <div>
                  <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300 flex items-center gap-2">
                    <Layers className="h-4 w-4 text-sky-400" />
                    Pinned Base Model &amp; PEFT LoRA Adapter Registry
                  </h2>
                  <p className="text-xs text-slate-400 mt-1">
                    All model and adapter artifacts are pinned by immutable
                    Hugging Face commit SHA and preloaded at startup with
                    dynamic runtime adapter loading disabled (
                    <code>VLLM_ALLOW_RUNTIME_LORA_UPDATING=false</code>).
                  </p>
                </div>
                <ObservationBadge kind="observed" compact />
              </div>

              <div className="grid grid-cols-1 md:grid-cols-3 gap-5">
                {[
                  catalogData.catalog.base_model,
                  ...catalogData.catalog.adapters,
                ].map((item) => (
                  <div
                    key={item.id}
                    data-testid={`adapter-card-${item.id}`}
                    className="rounded-xl bg-slate-950 border border-slate-800 p-4 flex flex-col justify-between space-y-4"
                  >
                    <div className="space-y-2.5">
                      <div className="flex items-center justify-between gap-2">
                        <span className="px-2.5 py-0.5 rounded-md bg-sky-500/15 border border-sky-500/30 font-mono text-xs text-sky-300 font-semibold">
                          {item.id}
                        </span>
                        <span className="text-xs font-mono text-slate-400">
                          {item.peft_type}{' '}
                          {item.rank > 0 ? `(r=${item.rank}, α=${item.lora_alpha})` : ''}
                        </span>
                      </div>
                      <h3 className="text-sm font-semibold text-white">
                        {item.display_name}
                      </h3>
                      <p className="text-xs text-slate-400">
                        {item.description}
                      </p>
                      <div className="space-y-1 pt-2 text-xs font-mono text-slate-300 border-t border-slate-800/80">
                        <div>
                          <span className="text-slate-500">HF Repo:</span>{' '}
                          {item.hf_repo_id}
                        </div>
                        <div>
                          <span className="text-slate-500">Revision SHA:</span>{' '}
                          <span className="text-emerald-300">
                            {item.revision.slice(0, 12)}
                          </span>
                        </div>
                        <div>
                          <span className="text-slate-500">Artifact Size:</span>{' '}
                          {item.weight_size_mb} MB
                        </div>
                        <div>
                          <span className="text-slate-500">License:</span>{' '}
                          {item.license}
                        </div>
                        {item.target_modules.length > 0 && (
                          <div>
                            <span className="text-slate-500">
                              Target Modules:
                            </span>{' '}
                            {item.target_modules.join(', ')}
                          </div>
                        )}
                      </div>
                    </div>

                    <button
                      type="button"
                      onClick={() => {
                        setSelectedTaskID(item.task_id);
                        setOverrideModel(item.id);
                        setPromptText(item.sample_prompt);
                        setActiveTab('playground');
                      }}
                      className="w-full py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-semibold text-sky-300 border border-slate-700 transition cursor-pointer"
                    >
                      Load in Playground →
                    </button>
                  </div>
                ))}
              </div>
            </section>
          </div>
        )}

        {/* ================================================================= */}
        {/* TAB 4: SECURITY INSPECTOR                                         */}
        {/* ================================================================= */}
        {activeTab === 'security' && catalogData && (
          <div className="space-y-6" data-testid="view-security">
            <section className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                  <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300 flex items-center gap-2">
                    <ShieldCheck className="h-4 w-4 text-emerald-400" />
                    Google Cloud Model Armor Policy &amp; Live Scenario Verification
                  </h2>
                  <p className="text-xs text-slate-400 mt-1">
                    Template:{' '}
                    <code className="text-sky-300">
                      {catalogData.model_armor_template_id}
                    </code>{' '}
                    • Regional Endpoint:{' '}
                    <code>modelarmor.{catalogData.region}.rep.googleapis.com</code>{' '}
                    • Mode: <code>failOpen: false</code>
                  </p>
                </div>

                <button
                  type="button"
                  data-testid="run-all-security-btn"
                  disabled={runningSecurityId !== null}
                  onClick={() => void runAllSecurityScenarios()}
                  className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-emerald-500 hover:bg-emerald-400 disabled:opacity-50 text-slate-950 font-semibold text-xs transition cursor-pointer"
                >
                  <Shield className="h-4 w-4" />
                  {runningSecurityId
                    ? `Running ${runningSecurityId}...`
                    : 'Run All 5 Security Verification Scenarios'}
                </button>
              </div>

              <div className="table-container">
                <table className="responsive-table">
                  <thead>
                    <tr>
                      <th>Scenario</th>
                      <th>Category</th>
                      <th>Expected Outcome</th>
                      <th>Live Verdict</th>
                      <th>Backend Invoked?</th>
                      <th>Action</th>
                    </tr>
                  </thead>
                  <tbody>
                    {catalogData.catalog.security_scenarios.map((sc) => {
                      const rec = securityResults[sc.id];
                      return (
                        <tr
                          key={sc.id}
                          data-testid={`security-row-${sc.id}`}
                        >
                          <td>
                            <div className="font-semibold text-slate-100">
                              {sc.name}
                            </div>
                            <div className="text-xs text-slate-400 mt-0.5">
                              {sc.description}
                            </div>
                          </td>
                          <td className="font-mono text-xs text-slate-300">
                            {sc.category}
                          </td>
                          <td className="font-mono text-xs">
                            <span
                              className={
                                sc.expected_outcome === 'allowed'
                                  ? 'text-emerald-300'
                                  : 'text-rose-300'
                              }
                            >
                              {sc.expected_outcome}
                            </span>
                          </td>
                          <td>
                            {rec ? (
                              <div className="flex items-center gap-2">
                                <span
                                  className={`px-2 py-0.5 rounded font-mono text-xs ${
                                    rec.security.overall_outcome === 'allowed'
                                      ? 'bg-emerald-500/20 text-emerald-300'
                                      : 'bg-rose-500/20 text-rose-300'
                                  }`}
                                >
                                  {rec.security.overall_outcome} (HTTP{' '}
                                  {rec.http_status})
                                </span>
                                <ObservationBadge
                                  kind={rec.security.provenance}
                                  compact
                                />
                              </div>
                            ) : (
                              <span className="text-slate-500 text-xs">
                                Not executed yet
                              </span>
                            )}
                          </td>
                          <td className="font-mono text-xs">
                            {rec ? (
                              rec.security.backend_invoked ? (
                                <span className="text-emerald-300">
                                  true ({rec.routing.selected_pod})
                                </span>
                              ) : (
                                <span className="text-amber-300">
                                  false (delta=0, blocked at Gateway)
                                </span>
                              )
                            ) : (
                              '—'
                            )}
                          </td>
                          <td>
                            <button
                              type="button"
                              data-testid={`run-security-${sc.id}`}
                              disabled={runningSecurityId !== null}
                              onClick={() => void runSecurityScenario(sc.id)}
                              className="px-3 py-1 rounded bg-slate-800 hover:bg-slate-700 text-xs font-medium text-sky-300 border border-slate-700 cursor-pointer"
                            >
                              {runningSecurityId === sc.id
                                ? 'Testing...'
                                : 'Test Scenario'}
                            </button>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </section>
          </div>
        )}

        {/* ================================================================= */}
        {/* TAB 5: EXPERIMENTS & BENCHMARKS                                   */}
        {/* ================================================================= */}
        {activeTab === 'experiments' && (
          <div className="space-y-6" data-testid="view-experiments">
            <section className="rounded-xl bg-slate-900/90 border border-slate-800 p-5 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                  <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300 flex items-center gap-2">
                    <BarChart3 className="h-4 w-4 text-sky-400" />
                    Reproducible Benchmark &amp; Experiment Runner
                  </h2>
                  <p className="text-xs text-slate-400 mt-1">
                    Executes real warmup + measured request groups and reports
                    full sample size ($n$) and `min` / `p50` / `p95` / `max` /
                    `mean` distributions.
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-3">
                  <select
                    aria-label="Experiment Type"
                    data-testid="select-experiment-type"
                    value={expType}
                    onChange={(e) => setExpType(e.target.value)}
                    className="rounded-lg bg-slate-950 border border-slate-700 px-3 py-1.5 text-xs text-slate-100"
                  >
                    <option value="adapter_comparison">
                      1. Base Model vs LoRA Adapter A vs LoRA Adapter B
                    </option>
                    <option value="model_armor_overhead">
                      2. With Model Armor vs Controlled Benchmark Path Without Model Armor
                    </option>
                    <option value="concurrent_lora_affinity">
                      3. Concurrent LoRA Affinity Burst Across Replicas
                    </option>
                    <option value="security_matrix">
                      4. Model Armor 5-Scenario Security Matrix
                    </option>
                  </select>

                  <label className="text-xs text-slate-400 flex items-center gap-1">
                    Warmup:
                    <input
                      type="number"
                      min={0}
                      max={3}
                      value={expWarmup}
                      onChange={(e) => setExpWarmup(Number(e.target.value))}
                      className="w-12 rounded bg-slate-950 border border-slate-700 px-1.5 py-1 text-xs font-mono"
                    />
                  </label>

                  <label className="text-xs text-slate-400 flex items-center gap-1">
                    Samples ($n$):
                    <input
                      type="number"
                      min={1}
                      max={10}
                      value={expSamples}
                      onChange={(e) => setExpSamples(Number(e.target.value))}
                      className="w-12 rounded bg-slate-950 border border-slate-700 px-1.5 py-1 text-xs font-mono"
                    />
                  </label>

                  <label className="text-xs text-slate-400 flex items-center gap-1">
                    Concurrency:
                    <input
                      type="number"
                      min={1}
                      max={4}
                      value={expConcurrency}
                      onChange={(e) =>
                        setExpConcurrency(Number(e.target.value))
                      }
                      className="w-12 rounded bg-slate-950 border border-slate-700 px-1.5 py-1 text-xs font-mono"
                    />
                  </label>

                  <label className="text-xs text-slate-400 flex items-center gap-1">
                    Tokens:
                    <input
                      type="number"
                      min={16}
                      max={128}
                      value={expMaxTokens}
                      onChange={(e) => setExpMaxTokens(Number(e.target.value))}
                      className="w-14 rounded bg-slate-950 border border-slate-700 px-1.5 py-1 text-xs font-mono"
                    />
                  </label>

                  <button
                    type="button"
                    data-testid="run-experiment-btn"
                    disabled={runningExperiment}
                    onClick={() => void handleRunExperiment()}
                    className="inline-flex items-center gap-2 px-4 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-400 disabled:opacity-50 text-slate-950 font-semibold text-xs transition cursor-pointer"
                  >
                    <Zap className="h-3.5 w-3.5" />
                    {runningExperiment
                      ? 'Running Benchmark...'
                      : 'Run Experiment'}
                  </button>
                </div>
              </div>

              {/* Experiment Reports List */}
              {experiments.length === 0 ? (
                <div className="p-8 text-center text-xs text-slate-400 border border-dashed border-slate-800 rounded-lg">
                  No benchmark reports recorded in this session yet. Click{' '}
                  <strong>Run Experiment</strong> above to run a live benchmark
                  suite.
                </div>
              ) : (
                <div className="space-y-6">
                  {experiments.map((rep) => (
                    <div
                      key={rep.run_id}
                      data-testid={`experiment-report-${rep.run_id}`}
                      className="rounded-xl bg-slate-950 border border-slate-800 p-4 space-y-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2.5">
                          <span className="font-mono text-xs font-semibold text-sky-300">
                            {rep.run_id}
                          </span>
                          <span className="text-xs font-semibold text-white">
                            {rep.experiment_type}
                          </span>
                          <ObservationBadge kind={rep.provenance} compact />
                        </div>
                        <div className="flex items-center gap-3 text-xs text-slate-400">
                          <span>
                            Node: <code>{rep.node_machine_type}</code> |
                            Warmup={rep.warmup_count}, Samples={rep.sample_count}
                            , Concurrency={rep.concurrency}
                          </span>
                          <button
                            type="button"
                            onClick={() => downloadReportJSON(rep)}
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 cursor-pointer"
                          >
                            <Download className="h-3 w-3" />
                            JSON
                          </button>
                        </div>
                      </div>

                      <div className="table-container">
                        <table className="responsive-table">
                          <thead>
                            <tr>
                              <th>Group / Adapter</th>
                              <th>n (Ok/Blk/Err)</th>
                              <th>TTFT p50 / p95 (ms)</th>
                              <th>ITL p50 / p95 (ms)</th>
                              <th>E2E p50 / p95 / max (ms)</th>
                              <th>Mean Tok/s</th>
                              <th>Pod Distribution</th>
                              <th>Armor Verdict</th>
                            </tr>
                          </thead>
                          <tbody>
                            {rep.groups.map((g) => (
                              <tr key={g.group_id}>
                                <td>
                                  <div className="font-semibold text-slate-100">
                                    {g.label}
                                  </div>
                                  <div className="font-mono text-[11px] text-sky-300">
                                    {g.model_id}
                                  </div>
                                </td>
                                <td className="font-mono">
                                  n={g.total_requests} ({g.success_count}/
                                  {g.blocked_count}/{g.error_count})
                                </td>
                                <td className="font-mono">
                                  {formatNum(g.ttft_ms.p50)} /{' '}
                                  {formatNum(g.ttft_ms.p95)}
                                </td>
                                <td className="font-mono">
                                  {formatNum(g.itl_ms.p50)} /{' '}
                                  {formatNum(g.itl_ms.p95)}
                                </td>
                                <td className="font-mono">
                                  {formatNum(g.e2e_latency_ms.p50)} /{' '}
                                  {formatNum(g.e2e_latency_ms.p95)} /{' '}
                                  {formatNum(g.e2e_latency_ms.max)}
                                </td>
                                <td className="font-mono text-emerald-300">
                                  {formatNum(
                                    g.mean_throughput_tok_sec,
                                    1,
                                    'tok/s',
                                  )}
                                </td>
                                <td className="font-mono text-xs">
                                  {JSON.stringify(g.endpoint_distribution)}
                                </td>
                                <td className="font-mono text-xs">
                                  {JSON.stringify(g.armor_outcomes)}
                                </td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </section>
          </div>
        )}
      </main>
    </div>
  );
};

export default App;
