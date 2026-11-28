package telemetry

import (
	"testing"
)

func TestParseVLLMMetricsSelectsLatestLoRARequestsInfo(t *testing.T) {
	sample := `# HELP vllm:num_requests_running Number of requests in model execution batches.
# TYPE vllm:num_requests_running gauge
vllm:num_requests_running{engine="0",model_name="Qwen/Qwen2.5-0.5B-Instruct"} 1.0
# HELP vllm:num_requests_waiting Number of requests waiting to be processed.
# TYPE vllm:num_requests_waiting gauge
vllm:num_requests_waiting{engine="0",model_name="Qwen/Qwen2.5-0.5B-Instruct"} 0.0
# HELP vllm:kv_cache_usage_perc KV-cache usage. 1 means 100 percent usage.
# TYPE vllm:kv_cache_usage_perc gauge
vllm:kv_cache_usage_perc{engine="0",model_name="Qwen/Qwen2.5-0.5B-Instruct"} 0.125
# HELP vllm:request_success_total Count of successfully processed requests.
# TYPE vllm:request_success_total counter
vllm:request_success_total{finished_reason="stop",model_name="xsum-lora"} 5.0
vllm:request_success_total{finished_reason="length",model_name="receipt-extractor"} 3.0
# HELP vllm:lora_requests_info Running stats on lora requests.
# TYPE vllm:lora_requests_info gauge
vllm:lora_requests_info{max_lora="1",running_lora_adapters="",waiting_lora_adapters=""} 1761570000.10
vllm:lora_requests_info{max_lora="1",running_lora_adapters="xsum-lora",waiting_lora_adapters=""} 1761570005.50
`
	m := ParseVLLMMetrics(sample)
	if !m.LoRARequestsInfo.MetricPresent {
		t.Fatalf("expected vllm:lora_requests_info to be present")
	}
	if m.LoRARequestsInfo.MaxLoRA != 1 {
		t.Fatalf("expected MaxLoRA=1, got %d", m.LoRARequestsInfo.MaxLoRA)
	}
	if len(m.LoRARequestsInfo.RunningLoRAAdapters) != 1 || m.LoRARequestsInfo.RunningLoRAAdapters[0] != "xsum-lora" {
		t.Fatalf("expected latest series running_lora_adapters=[xsum-lora], got %v", m.LoRARequestsInfo.RunningLoRAAdapters)
	}
	if m.RequestSuccessTotal != 8.0 {
		t.Fatalf("expected RequestSuccessTotal=8.0, got %f", m.RequestSuccessTotal)
	}

	// Score for xsum-lora on this pod (active match -> 1.0)
	scoreXSum, _, _ := ComputeLoRAAffinityScore(m.LoRARequestsInfo, "xsum-lora")
	if scoreXSum != 1.0 {
		t.Errorf("expected score 1.0 for active xsum-lora, got %f", scoreXSum)
	}

	// Score for receipt-extractor on this pod when max_lora=1 slot is occupied -> 0.0
	scoreReceipt, _, _ := ComputeLoRAAffinityScore(m.LoRARequestsInfo, "receipt-extractor")
	if scoreReceipt != 0.0 {
		t.Errorf("expected score 0.0 for receipt-extractor when max_lora=1 slot is full, got %f", scoreReceipt)
	}
}
