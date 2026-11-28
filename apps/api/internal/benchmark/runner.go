package benchmark

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/catalog"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/proxy"
)

type ExperimentRequest struct {
	ExperimentType string `json:"experiment_type"` // "adapter_comparison", "model_armor_overhead", "concurrent_lora_affinity", "security_matrix"
	WarmupCount    int    `json:"warmup_count"`
	SampleCount    int    `json:"sample_count"`
	Concurrency    int    `json:"concurrency"`
	MaxTokens      int    `json:"max_tokens"`
}

type PercentileSummary struct {
	SampleSize int                     `json:"sample_size"`
	Min        *float64                `json:"min"`
	P50        *float64                `json:"p50"`
	P95        *float64                `json:"p95"`
	Max        *float64                `json:"max"`
	Mean       *float64                `json:"mean"`
	Unit       string                  `json:"unit"`
	Provenance catalog.ObservationKind `json:"provenance"`
}

type GroupResult struct {
	GroupID              string                `json:"group_id"`
	Label                string                `json:"label"`
	TaskID               string                `json:"task_id"`
	ModelID              string                `json:"model_id"`
	AdapterRevision      string                `json:"adapter_revision"`
	SecurityMode         string                `json:"security_mode"`
	WarmupRequests       int                   `json:"warmup_requests"`
	TotalRequests        int                   `json:"total_requests"`
	SuccessCount         int                   `json:"success_count"`
	BlockedCount         int                   `json:"blocked_count"`
	ErrorCount           int                   `json:"error_count"`
	TTFTMs               PercentileSummary     `json:"ttft_ms"`
	ITLMs                PercentileSummary     `json:"itl_ms"`
	E2ELatencyMs         PercentileSummary     `json:"e2e_latency_ms"`
	MeanThroughputTokSec *float64              `json:"mean_throughput_tok_sec"`
	EndpointDistribution map[string]int        `json:"endpoint_distribution"`
	ArmorOutcomes        map[string]int        `json:"armor_outcomes"`
	Samples              []proxy.RequestRecord `json:"samples"`
}

type ExperimentReport struct {
	RunID           string                  `json:"run_id"`
	ExperimentType  string                  `json:"experiment_type"`
	StartedAt       string                  `json:"started_at"`
	CompletedAt     string                  `json:"completed_at"`
	DurationSeconds float64                 `json:"duration_seconds"`
	Region          string                  `json:"region"`
	NodeMachineType string                  `json:"node_machine_type"`
	BaseModel       string                  `json:"base_model"`
	BaseModelRev    string                  `json:"base_model_revision"`
	WarmupCount     int                     `json:"warmup_count"`
	SampleCount     int                     `json:"sample_count"`
	Concurrency     int                     `json:"concurrency"`
	MaxTokens       int                     `json:"max_tokens"`
	Temperature     float64                 `json:"temperature"`
	Provenance      catalog.ObservationKind `json:"provenance"`
	Groups          []GroupResult           `json:"groups"`
}

type Runner struct {
	client          *proxy.GatewayClient
	region          string
	nodeMachineType string
	mockMode        bool

	mu      sync.RWMutex
	reports []ExperimentReport
}

func NewRunner(client *proxy.GatewayClient, region, nodeMachineType string, mockMode bool) *Runner {
	if region == "" {
		region = "us-west1"
	}
	if nodeMachineType == "" {
		nodeMachineType = "c3-standard-8"
	}
	return &Runner{
		client:          client,
		region:          region,
		nodeMachineType: nodeMachineType,
		mockMode:        mockMode,
		reports:         make([]ExperimentReport, 0, 25),
	}
}

func (r *Runner) ListReports() []ExperimentReport {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ExperimentReport, len(r.reports))
	copy(out, r.reports)
	return out
}

func (r *Runner) Run(ctx context.Context, req ExperimentRequest) (ExperimentReport, error) {
	if req.ExperimentType == "" {
		req.ExperimentType = "adapter_comparison"
	}
	if req.WarmupCount < 0 {
		req.WarmupCount = 1
	}
	if req.SampleCount <= 0 {
		req.SampleCount = 4
	}
	if req.SampleCount > 50 {
		req.SampleCount = 50
	}
	if req.Concurrency <= 0 {
		req.Concurrency = 1
	}
	if req.Concurrency > 8 {
		req.Concurrency = 8
	}
	if req.MaxTokens <= 0 || req.MaxTokens > 256 {
		req.MaxTokens = 48
	}

	start := time.Now().UTC()
	cat := catalog.DefaultCatalog()
	prov := catalog.KindMeasured
	if r.mockMode {
		prov = catalog.KindSimulated
	}

	report := ExperimentReport{
		RunID:           "exp-" + start.Format("20060102-150405"),
		ExperimentType:  req.ExperimentType,
		StartedAt:       start.Format(time.RFC3339),
		Region:          r.region,
		NodeMachineType: r.nodeMachineType,
		BaseModel:       catalog.BaseModelID,
		BaseModelRev:    catalog.BaseModelRevision,
		WarmupCount:     req.WarmupCount,
		SampleCount:     req.SampleCount,
		Concurrency:     req.Concurrency,
		MaxTokens:       req.MaxTokens,
		Temperature:     0.0,
		Provenance:      prov,
		Groups:          []GroupResult{},
	}

	switch req.ExperimentType {
	case "model_armor_overhead":
		prompt := cat.Adapters[0].SamplePrompt
		gProtected := r.runGroup(ctx, "protected_model_armor", "With Model Armor Inspection (/v1/chat/completions)", catalog.TaskNewsSummarization, catalog.AdapterXSumID, catalog.AdapterXSumRev, prompt, req.WarmupCount, req.SampleCount, req.Concurrency, req.MaxTokens, false)
		gBypass := r.runGroup(ctx, "uninspected_benchmark", "Controlled Benchmark Path Without Model Armor (/benchmark-no-armor/v1)", catalog.TaskNewsSummarization, catalog.AdapterXSumID, catalog.AdapterXSumRev, prompt, req.WarmupCount, req.SampleCount, req.Concurrency, req.MaxTokens, true)
		report.Groups = append(report.Groups, gProtected, gBypass)

	case "concurrent_lora_affinity":
		concurrency := req.Concurrency
		if concurrency < 2 {
			concurrency = 2
		}
		report.Concurrency = concurrency
		var gXSum, gReceipt GroupResult
		var affinityWG sync.WaitGroup
		affinityWG.Add(2)
		go func() {
			defer affinityWG.Done()
			gXSum = r.runGroup(ctx, "concurrent_xsum_lora", "Concurrent XSum LoRA Affinity Burst", catalog.TaskNewsSummarization, catalog.AdapterXSumID, catalog.AdapterXSumRev, cat.Adapters[0].SamplePrompt, req.WarmupCount, req.SampleCount, concurrency, req.MaxTokens, false)
		}()
		go func() {
			defer affinityWG.Done()
			gReceipt = r.runGroup(ctx, "concurrent_receipt_lora", "Concurrent Receipt Extractor LoRA Affinity Burst", catalog.TaskReceiptExtraction, catalog.AdapterReceiptID, catalog.AdapterReceiptRev, cat.Adapters[1].SamplePrompt, req.WarmupCount, req.SampleCount, concurrency, req.MaxTokens, false)
		}()
		affinityWG.Wait()
		report.Groups = append(report.Groups, gXSum, gReceipt)

	case "security_matrix":
		for _, sc := range cat.SecurityScenarios {
			g := r.runGroup(ctx, sc.ID, sc.Name, sc.TaskID, "", "", sc.Prompt, 0, 1, 1, req.MaxTokens, false)
			report.Groups = append(report.Groups, g)
		}

	default: // "adapter_comparison"
		gBase := r.runGroup(ctx, "base_qwen", "Base Model (Qwen2.5-0.5B-Instruct)", catalog.TaskGeneralChat, catalog.BaseModelID, catalog.BaseModelRevision, cat.BaseModel.SamplePrompt, req.WarmupCount, req.SampleCount, req.Concurrency, req.MaxTokens, false)
		gXSum := r.runGroup(ctx, "adapter_xsum", "LoRA Adapter A: xsum-lora (r=4)", catalog.TaskNewsSummarization, catalog.AdapterXSumID, catalog.AdapterXSumRev, cat.Adapters[0].SamplePrompt, req.WarmupCount, req.SampleCount, req.Concurrency, req.MaxTokens, false)
		gReceipt := r.runGroup(ctx, "adapter_receipt", "LoRA Adapter B: receipt-extractor (r=16)", catalog.TaskReceiptExtraction, catalog.AdapterReceiptID, catalog.AdapterReceiptRev, cat.Adapters[1].SamplePrompt, req.WarmupCount, req.SampleCount, req.Concurrency, req.MaxTokens, false)
		report.Groups = append(report.Groups, gBase, gXSum, gReceipt)
	}

	end := time.Now().UTC()
	report.CompletedAt = end.Format(time.RFC3339)
	report.DurationSeconds = math.Round(end.Sub(start).Seconds()*100) / 100

	r.mu.Lock()
	r.reports = append([]ExperimentReport{report}, r.reports...)
	if len(r.reports) > 25 {
		r.reports = r.reports[:25]
	}
	r.mu.Unlock()

	return report, nil
}

func (r *Runner) runGroup(
	ctx context.Context,
	groupID, label, taskID, modelID, rev, prompt string,
	warmup, count, concurrency, maxTokens int,
	bypassArmor bool,
) GroupResult {
	// Warmup phase (not included in measured distribution)
	for w := 0; w < warmup; w++ {
		if ctx.Err() != nil {
			break
		}
		_, _ = r.client.Execute(ctx, proxy.InferRequest{
			TaskID:                  taskID,
			Model:                   modelID,
			Prompt:                  prompt,
			MaxTokens:               maxTokens,
			Temperature:             0.0,
			Stream:                  true,
			BypassArmorForBenchmark: bypassArmor,
		}, nil)
	}

	samples := make([]proxy.RequestRecord, count)
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for idx := 0; idx < count; idx++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			rec, _ := r.client.Execute(ctx, proxy.InferRequest{
				TaskID:                  taskID,
				Model:                   modelID,
				Prompt:                  prompt,
				MaxTokens:               maxTokens,
				Temperature:             0.0,
				Stream:                  true,
				BypassArmorForBenchmark: bypassArmor,
			}, nil)
			samples[i] = rec
		}(idx)
	}
	wg.Wait()

	secMode := "model_armor_enforced"
	if bypassArmor {
		secMode = "disabled_benchmark_comparison"
	}

	res := GroupResult{
		GroupID:              groupID,
		Label:                label,
		TaskID:               taskID,
		ModelID:              modelID,
		AdapterRevision:      rev,
		SecurityMode:         secMode,
		WarmupRequests:       warmup,
		TotalRequests:        count,
		EndpointDistribution: make(map[string]int),
		ArmorOutcomes:        make(map[string]int),
		Samples:              samples,
	}

	var ttfts, itls, e2es, throughputs []float64
	for _, s := range samples {
		if res.ModelID == "" {
			res.ModelID = s.Routing.MappedModelID
			res.AdapterRevision = s.Routing.AdapterRevision
		}
		switch s.Status {
		case "completed":
			res.SuccessCount++
		case "blocked", "blocked_output":
			res.BlockedCount++
		default:
			res.ErrorCount++
		}
		if s.Routing.SelectedPod != "" {
			res.EndpointDistribution[s.Routing.SelectedPod]++
		} else if s.Routing.SelectedEndpoint != "" {
			res.EndpointDistribution[s.Routing.SelectedEndpoint]++
		} else {
			res.EndpointDistribution["none (blocked/unrouted)"]++
		}
		if s.Security.OverallOutcome != "" {
			res.ArmorOutcomes[s.Security.OverallOutcome]++
		}
		if s.Timings.TTFTMs.Value != nil {
			ttfts = append(ttfts, *s.Timings.TTFTMs.Value)
		}
		if s.Timings.MeanITLMs.Value != nil {
			itls = append(itls, *s.Timings.MeanITLMs.Value)
		}
		if s.Timings.TotalDurationMs.Value != nil {
			e2es = append(e2es, *s.Timings.TotalDurationMs.Value)
		}
		if s.Timings.EndToEndTokensPerSec.Value != nil {
			throughputs = append(throughputs, *s.Timings.EndToEndTokensPerSec.Value)
		}
	}

	prov := catalog.KindMeasured
	if r.mockMode {
		prov = catalog.KindSimulated
	}
	res.TTFTMs = summarizeDistribution(ttfts, "ms", prov)
	res.ITLMs = summarizeDistribution(itls, "ms", prov)
	res.E2ELatencyMs = summarizeDistribution(e2es, "ms", prov)
	if len(throughputs) > 0 {
		m := mean(throughputs)
		res.MeanThroughputTokSec = &m
	}
	return res
}

func summarizeDistribution(vals []float64, unit string, prov catalog.ObservationKind) PercentileSummary {
	if len(vals) == 0 {
		return PercentileSummary{
			SampleSize: 0,
			Unit:       unit,
			Provenance: catalog.KindUnavailable,
		}
	}
	sorted := make([]float64, len(vals))
	copy(sorted, vals)
	sort.Float64s(sorted)
	minVal := math.Round(sorted[0]*100) / 100
	maxVal := math.Round(sorted[len(sorted)-1]*100) / 100
	p50Val := pct(sorted, 50)
	p95Val := pct(sorted, 95)
	meanVal := mean(sorted)
	return PercentileSummary{
		SampleSize: len(vals),
		Min:        &minVal,
		P50:        &p50Val,
		P95:        &p95Val,
		Max:        &maxVal,
		Mean:       &meanVal,
		Unit:       unit,
		Provenance: prov,
	}
}

func pct(sorted []float64, p float64) float64 {
	idx := int(math.Ceil((p/100.0)*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return math.Round(sorted[idx]*100) / 100
}

func mean(vals []float64) float64 {
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return math.Round((sum/float64(len(vals)))*100) / 100
}

// ValidateReport verifies that all measured requests are accounted for, no unexpected
// request errors occurred, and expected outcomes/percentiles are present.
func ValidateReport(rep ExperimentReport) error {
	if len(rep.Groups) == 0 {
		return fmt.Errorf("experiment %q produced 0 groups", rep.ExperimentType)
	}
	for _, g := range rep.Groups {
		if len(g.Samples) != g.TotalRequests {
			return fmt.Errorf("group %q in %q sample count mismatch: len(Samples)=%d vs TotalRequests=%d",
				g.GroupID, rep.ExperimentType, len(g.Samples), g.TotalRequests)
		}
		if g.SuccessCount+g.BlockedCount+g.ErrorCount != g.TotalRequests {
			return fmt.Errorf("group %q in %q outcome sum mismatch: success(%d)+blocked(%d)+error(%d) != total(%d)",
				g.GroupID, rep.ExperimentType, g.SuccessCount, g.BlockedCount, g.ErrorCount, g.TotalRequests)
		}
		if g.ErrorCount > 0 {
			return fmt.Errorf("group %q in %q recorded %d failed/error requests",
				g.GroupID, rep.ExperimentType, g.ErrorCount)
		}
		if rep.ExperimentType == "security_matrix" {
			isSafe := g.GroupID == "safe-summarization" || g.GroupID == "safe-receipt"
			if isSafe && g.SuccessCount != g.TotalRequests {
				return fmt.Errorf("safe security group %q expected %d successes, got %d",
					g.GroupID, g.TotalRequests, g.SuccessCount)
			}
			if !isSafe && g.BlockedCount != g.TotalRequests {
				return fmt.Errorf("threat security group %q expected %d blocked outcomes, got %d",
					g.GroupID, g.TotalRequests, g.BlockedCount)
			}
		} else {
			if g.SuccessCount != g.TotalRequests {
				return fmt.Errorf("performance group %q in %q expected %d successful requests, got %d (blocked=%d, error=%d)",
					g.GroupID, rep.ExperimentType, g.TotalRequests, g.SuccessCount, g.BlockedCount, g.ErrorCount)
			}
			if g.E2ELatencyMs.P50 == nil || g.E2ELatencyMs.P95 == nil {
				return fmt.Errorf("performance group %q in %q missing E2E p50/p95 statistics",
					g.GroupID, rep.ExperimentType)
			}
		}
	}
	return nil
}
