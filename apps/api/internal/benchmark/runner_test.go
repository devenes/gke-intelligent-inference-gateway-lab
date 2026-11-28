package benchmark

import (
	"context"
	"testing"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/proxy"
)

func TestRunnerAdapterComparisonAndSecurityMatrix(t *testing.T) {
	client := proxy.NewGatewayClient(proxy.ClientConfig{MockMode: true})
	runner := NewRunner(client, "us-west1", "c3-standard-8", true)

	rep, err := runner.Run(context.Background(), ExperimentRequest{
		ExperimentType: "adapter_comparison",
		WarmupCount:    1,
		SampleCount:    2,
		Concurrency:    1,
		MaxTokens:      32,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rep.Groups) != 3 {
		t.Fatalf("expected 3 adapter comparison groups, got %d", len(rep.Groups))
	}
	for _, g := range rep.Groups {
		if g.SuccessCount != 2 {
			t.Errorf("expected 2 successes in group %s, got %d", g.GroupID, g.SuccessCount)
		}
		if g.TTFTMs.P50 == nil || g.E2ELatencyMs.P95 == nil {
			t.Errorf("expected non-nil p50/p95 in group %s", g.GroupID)
		}
	}

	secRep, err := runner.Run(context.Background(), ExperimentRequest{
		ExperimentType: "security_matrix",
		MaxTokens:      32,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(secRep.Groups) != 6 {
		t.Fatalf("expected 6 security matrix groups, got %d", len(secRep.Groups))
	}
	if err := ValidateReport(rep); err != nil {
		t.Fatalf("expected valid adapter_comparison report, got: %v", err)
	}
	if err := ValidateReport(secRep); err != nil {
		t.Fatalf("expected valid security_matrix report, got: %v", err)
	}
}

func TestValidateReportRejectsFailedOrMismatchedGroups(t *testing.T) {
	p50 := 100.0
	p95 := 150.0
	validGroup := GroupResult{
		GroupID:       "g1",
		TotalRequests: 2,
		SuccessCount:  1,
		ErrorCount:    1,
		Samples:       make([]proxy.RequestRecord, 2),
		E2ELatencyMs:  PercentileSummary{P50: &p50, P95: &p95},
	}
	err := ValidateReport(ExperimentReport{
		ExperimentType: "adapter_comparison",
		Groups:         []GroupResult{validGroup},
	})
	if err == nil {
		t.Fatal("expected ValidateReport to fail when ErrorCount > 0")
	}
}
