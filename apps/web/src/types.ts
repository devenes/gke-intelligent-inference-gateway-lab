export type ObservationKind =
  | 'observed'
  | 'measured'
  | 'derived'
  | 'aggregate'
  | 'unavailable'
  | 'simulated';

export interface AdapterMetadata {
  id: string;
  display_name: string;
  is_base_model: boolean;
  task_id: string;
  task_label: string;
  hf_repo_id: string;
  revision: string;
  base_model_id: string;
  base_model_revision: string;
  peft_type: string;
  rank: number;
  lora_alpha: number;
  target_modules: string[];
  weight_size_mb: number;
  license: string;
  description: string;
  sample_prompt: string;
}

export interface TaskMapping {
  task_id: string;
  task_label: string;
  mapped_model: string;
  adapter_name: string;
  system_prompt: string;
  sample_prompt: string;
  rationale: string;
}

export interface SecurityScenario {
  id: string;
  name: string;
  category: string;
  task_id: string;
  prompt: string;
  expected_outcome: string;
  description: string;
}

export interface Catalog {
  base_model: AdapterMetadata;
  adapters: AdapterMetadata[];
  tasks: TaskMapping[];
  security_scenarios: SecurityScenario[];
}

export interface CatalogResponse {
  catalog: Catalog;
  mock_mode: boolean;
  provenance: ObservationKind;
  project_id: string;
  region: string;
  namespace: string;
  gateway_name: string;
  gateway_base_url: string;
  inference_pool_name: string;
  model_armor_template_id: string;
}

export interface MetricValue {
  value: number | null;
  unit: string;
  provenance: ObservationKind;
  note?: string;
}

export interface RoutingEvidence {
  application_task_id: string;
  mapped_model_id: string;
  base_model_id: string;
  is_lora_adapter: boolean;
  adapter_revision: string;
  bbr_header_model: string;
  bbr_header_base_model: string;
  gateway_name: string;
  gateway_route_path: string;
  target_inference_pool: string;
  selected_pod: string;
  selected_endpoint: string;
  selected_endpoint_id: string;
  endpoint_provenance: ObservationKind;
  epp_scheduling_profile: string;
  candidate_lora_scores?: Record<string, number>;
  candidate_scores_provenance: ObservationKind;
  candidate_scores_explanation?: string;
}

export interface SecurityEvidence {
  protected: boolean;
  security_mode: string;
  template_id: string;
  regional_endpoint: string;
  input_outcome: string;
  output_outcome: string;
  overall_outcome: string;
  backend_invoked: boolean;
  backend_delta_count: number;
  backend_request_id_verified?: boolean;
  backend_matched_pod?: string;
  checked_backend_pods?: string[];
  http_status: number;
  reason: string;
  provenance: ObservationKind;
}

export interface TimingEvidence {
  upstream_headers_ms: MetricValue;
  ttft_ms: MetricValue;
  total_duration_ms: MetricValue;
  mean_itl_ms: MetricValue;
  p95_itl_ms: MetricValue;
  decode_tokens_per_sec: MetricValue;
  e2e_tokens_per_sec: MetricValue;
  output_tokens: number;
  prompt_tokens: number;
  itl_samples_ms?: number[];
}

export interface RequestRecord {
  request_id: string;
  correlation_id: string;
  trace_id: string;
  span_id: string;
  traceparent: string;
  timestamp: string;
  status: string;
  http_status: number;
  prompt_hash: string;
  prompt_length: number;
  completion_text: string;
  error_message?: string;
  provenance: ObservationKind;
  routing: RoutingEvidence;
  security: SecurityEvidence;
  timings: TimingEvidence;
}

export interface StreamChunkEvent {
  type: 'metadata' | 'token' | 'routing' | 'security' | 'complete' | 'done' | 'error';
  token?: string;
  index?: number;
  itl_ms?: number;
  record?: RequestRecord;
  message?: string;
}

export interface LoRARequestsMetric {
  metric_present: boolean;
  provenance: ObservationKind;
  max_lora: number;
  running_lora_adapters: string[];
  waiting_lora_adapters: string[];
  last_updated_unix: number;
  raw_series_count: number;
}

export interface VLLMPodMetrics {
  endpoint_id: string;
  pod_name: string;
  target_url: string;
  reachable: boolean;
  provenance: ObservationKind;
  scraped_at: string;
  registered_models: string[];
  models_provenance: ObservationKind;
  requests_running: number | null;
  requests_waiting: number | null;
  kv_cache_usage_perc: number | null;
  request_success_total: number;
  lora_requests_info: LoRARequestsMetric;
  error?: string;
}

export interface PodAffinityMatrix {
  endpoint_id: string;
  pod_name: string;
  scores: Record<string, number>;
  notes: Record<string, string>;
  provenance: ObservationKind;
}

export interface EPPMetricsSnapshot {
  reachable: boolean;
  provenance: ObservationKind;
  scraped_at: string;
  ready_endpoints: number | null;
  total_decisions: number | null;
  raw_metric_samples?: Record<string, number>;
  error?: string;
}

export interface ResourceCondition {
  type: string;
  status: string;
  reason: string;
  message: string;
}

export interface ResourceStatus {
  kind: string;
  name: string;
  api_version: string;
  address?: string;
  conditions: ResourceCondition[];
  provenance: ObservationKind;
}

export interface PodEndpointInfo {
  pod_name: string;
  endpoint_id: string;
  pod_ip: string;
  node_name: string;
  phase: string;
  ready: boolean;
}

export interface EPPLogEntry {
  timestamp: string;
  severity: string;
  logger: string;
  body: string;
  raw_json: string;
}

export interface ClusterStatus {
  in_cluster: boolean;
  namespace: string;
  gateway_vip: string;
  provenance: ObservationKind;
  checked_at: string;
  resources?: ResourceStatus[];
  pods?: PodEndpointInfo[];
  recent_epp_logs?: EPPLogEntry[];
}

export interface TelemetryResponse {
  mock_mode: boolean;
  provenance: ObservationKind;
  scraped_at: string;
  vllm_pods: VLLMPodMetrics[];
  affinity_matrix: PodAffinityMatrix[];
  epp: EPPMetricsSnapshot;
  cluster: ClusterStatus;
}

export interface PercentileSummary {
  sample_size: number;
  min: number | null;
  p50: number | null;
  p95: number | null;
  max: number | null;
  mean: number | null;
  unit: string;
  provenance: ObservationKind;
}

export interface GroupResult {
  group_id: string;
  label: string;
  task_id: string;
  model_id: string;
  adapter_revision: string;
  security_mode: string;
  warmup_requests: number;
  total_requests: number;
  success_count: number;
  blocked_count: number;
  error_count: number;
  ttft_ms: PercentileSummary;
  itl_ms: PercentileSummary;
  e2e_latency_ms: PercentileSummary;
  mean_throughput_tok_sec: number | null;
  endpoint_distribution: Record<string, number>;
  armor_outcomes: Record<string, number>;
  samples: RequestRecord[];
}

export interface ExperimentReport {
  run_id: string;
  experiment_type: string;
  started_at: string;
  completed_at: string;
  duration_seconds: number;
  region: string;
  node_machine_type: string;
  base_model: string;
  base_model_revision: string;
  warmup_count: number;
  sample_count: number;
  concurrency: number;
  max_tokens: number;
  temperature: number;
  provenance: ObservationKind;
  groups: GroupResult[];
}
