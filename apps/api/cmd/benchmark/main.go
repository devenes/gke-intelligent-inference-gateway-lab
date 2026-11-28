package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/benchmark"
	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/proxy"
)

func main() {
	var (
		apiURL     = flag.String("api-url", "", "Observer API base URL (e.g. http://127.0.0.1:18080); if empty, runs in-process")
		mockMode   = flag.Bool("mock", false, "Run against deterministic in-process simulator (for local tests only)")
		gatewayURL = flag.String("gateway-url", os.Getenv("OBSERVER_GATEWAY_BASE_URL"), "Direct Gateway base URL if running in-process")
		expType    = flag.String("type", "all", "Experiment type: adapter_comparison, model_armor_overhead, concurrent_lora_affinity, security_matrix, or all")
		warmup     = flag.Int("warmup", 1, "Warmup requests per group")
		samples    = flag.Int("samples", 4, "Measured requests per group")
		conc       = flag.Int("concurrency", 1, "Concurrency per group")
		maxTokens  = flag.Int("max-tokens", 48, "Max output tokens per request")
		outDir     = flag.String("out-dir", "../../artifacts/benchmarks/latest", "Directory to save JSON and CSV benchmark artifacts")
	)
	flag.Parse()

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "failed to create out-dir: %v\n", err)
		os.Exit(1)
	}

	types := []string{*expType}
	if *expType == "all" {
		types = []string{
			"adapter_comparison",
			"model_armor_overhead",
			"concurrent_lora_affinity",
			"security_matrix",
		}
	}

	var allReports []benchmark.ExperimentReport
	var validationErrors []error
	ctx := context.Background()

	for _, t := range types {
		req := benchmark.ExperimentRequest{
			ExperimentType: t,
			WarmupCount:    *warmup,
			SampleCount:    *samples,
			Concurrency:    *conc,
			MaxTokens:      *maxTokens,
		}
		var rep benchmark.ExperimentReport
		var err error
		if *apiURL != "" {
			rep, err = runViaHTTP(ctx, *apiURL, req)
		} else {
			client := proxy.NewGatewayClient(proxy.ClientConfig{
				MockMode:       *mockMode,
				GatewayBaseURL: *gatewayURL,
				Region:         "us-west1",
			})
			runner := benchmark.NewRunner(client, "us-west1", "c3-standard-8", *mockMode)
			rep, err = runner.Run(ctx, req)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "benchmark %s failed: %v\n", t, err)
			os.Exit(1)
		}
		if valErr := benchmark.ValidateReport(rep); valErr != nil {
			validationErrors = append(validationErrors, valErr)
		}
		allReports = append(allReports, rep)

		jsonPath := filepath.Join(*outDir, fmt.Sprintf("%s.json", t))
		b, _ := json.MarshalIndent(rep, "", "  ")
		_ = os.WriteFile(jsonPath, b, 0o644)
		fmt.Printf("[benchmark] Saved %s (%d groups)\n", jsonPath, len(rep.Groups))
	}

	summaryPath := filepath.Join(*outDir, "benchmark-suite-summary.json")
	sb, _ := json.MarshalIndent(map[string]any{
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"reports":      allReports,
	}, "", "  ")
	_ = os.WriteFile(summaryPath, sb, 0o644)

	csvPath := filepath.Join(*outDir, "samples.csv")
	_ = writeCSV(csvPath, allReports)
	fmt.Printf("[benchmark] Suite complete. Summary: %s, CSV: %s\n", summaryPath, csvPath)

	if len(validationErrors) > 0 {
		for _, verr := range validationErrors {
			fmt.Fprintf(os.Stderr, "[benchmark] VALIDATION ERROR: %v\n", verr)
		}
		os.Exit(1)
	}
}

func runViaHTTP(ctx context.Context, baseURL string, req benchmark.ExperimentRequest) (benchmark.ExperimentReport, error) {
	b, _ := json.Marshal(req)
	httpClient := &http.Client{Timeout: 10 * time.Minute}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/experiments/run", bytes.NewReader(b))
	if err != nil {
		return benchmark.ExperimentReport{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return benchmark.ExperimentReport{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return benchmark.ExperimentReport{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	var rep benchmark.ExperimentReport
	if err := json.Unmarshal(body, &rep); err != nil {
		return benchmark.ExperimentReport{}, err
	}
	return rep, nil
}

func writeCSV(path string, reports []benchmark.ExperimentReport) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()

	_ = w.Write([]string{
		"experiment_type", "group_id", "request_id", "task_id", "model_id",
		"selected_pod", "security_mode", "armor_outcome", "backend_invoked",
		"http_status", "ttft_ms", "mean_itl_ms", "total_duration_ms", "output_tokens", "provenance",
	})

	for _, rep := range reports {
		for _, g := range rep.Groups {
			for _, s := range g.Samples {
				_ = w.Write([]string{
					rep.ExperimentType,
					g.GroupID,
					s.RequestID,
					s.Routing.ApplicationTaskID,
					s.Routing.MappedModelID,
					s.Routing.SelectedPod,
					s.Security.SecurityMode,
					s.Security.OverallOutcome,
					strconv.FormatBool(s.Security.BackendInvoked),
					strconv.Itoa(s.HTTPStatus),
					fmtFloatPtr(s.Timings.TTFTMs.Value),
					fmtFloatPtr(s.Timings.MeanITLMs.Value),
					fmtFloatPtr(s.Timings.TotalDurationMs.Value),
					strconv.Itoa(s.Timings.OutputTokens),
					string(s.Provenance),
				})
			}
		}
	}
	return nil
}

func fmtFloatPtr(v *float64) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%.2f", *v)
}
