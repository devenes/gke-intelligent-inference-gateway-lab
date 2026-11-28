package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerAllowlistAndDynamicLoRABlock(t *testing.T) {
	srv := New(Config{
		MockMode:             true,
		ProjectID:            "your-gcp-project-id",
		Region:               "us-west1",
		Namespace:            "gke-intelligent-inference-gateway-lab",
		GatewayName:          "giigl-inference-gateway",
		InferencePoolName:    "giigl-qwen-pool",
		ModelArmorTemplateID: "projects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety",
	}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Dynamic LoRA runtime endpoint must be forbidden (HTTP 403)
	respLoad, err := http.Post(ts.URL+"/v1/load_lora_adapter", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	respLoad.Body.Close()
	if respLoad.StatusCode != http.StatusForbidden {
		t.Fatalf("expected HTTP 403 for /v1/load_lora_adapter, got %d", respLoad.StatusCode)
	}

	// 2. Unapproved adapter must be rejected by strict allowlist (HTTP 400)
	badReq := map[string]any{
		"model":      "evil-unverified-lora",
		"prompt":     "Hello world",
		"max_tokens": 32,
	}
	b, _ := json.Marshal(badReq)
	respBad, err := http.Post(ts.URL+"/api/infer", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 for unapproved adapter, got %d", respBad.StatusCode)
	}

	// 3. Approved task news_summarization succeeds (HTTP 200)
	goodReq := map[string]any{
		"task_id":    "news_summarization",
		"prompt":     "Summarize grid renewable report.",
		"max_tokens": 32,
	}
	gb, _ := json.Marshal(goodReq)
	respGood, err := http.Post(ts.URL+"/api/infer", "application/json", bytes.NewReader(gb))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer respGood.Body.Close()
	if respGood.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", respGood.StatusCode)
	}
}
