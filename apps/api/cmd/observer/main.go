package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/devenes/gke-intelligent-inference-gateway-lab/apps/api/internal/server"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	cfg := server.Config{
		ListenAddr:           envOrDefault("OBSERVER_LISTEN_ADDR", ":8080"),
		MockMode:             strings.EqualFold(os.Getenv("OBSERVER_MOCK_MODE"), "true"),
		ProjectID:            envOrDefault("GCP_PROJECT_ID", "your-gcp-project-id"),
		Region:               envOrDefault("GCP_REGION", "us-west1"),
		Namespace:            envOrDefault("K8S_NAMESPACE", "gke-intelligent-inference-gateway-lab"),
		GatewayName:          envOrDefault("OBSERVER_GATEWAY_NAME", "giigl-inference-gateway"),
		InferencePoolName:    envOrDefault("OBSERVER_INFERENCE_POOL_NAME", "giigl-qwen-pool"),
		GatewayBaseURL:       os.Getenv("OBSERVER_GATEWAY_BASE_URL"),
		ModelArmorTemplateID: envOrDefault("OBSERVER_MODEL_ARMOR_TEMPLATE_ID", "projects/your-gcp-project-id/locations/us-west1/templates/giigl-llm-safety"),
		VLLMPodAURL:          envOrDefault("OBSERVER_VLLM_POD_A_URL", "http://giigl-vllm-a.gke-intelligent-inference-gateway-lab.svc.cluster.local:8000"),
		VLLMPodBURL:          envOrDefault("OBSERVER_VLLM_POD_B_URL", "http://giigl-vllm-b.gke-intelligent-inference-gateway-lab.svc.cluster.local:8000"),
		EPPMetricsURL:        envOrDefault("OBSERVER_EPP_METRICS_URL", "http://giigl-qwen-pool-epp.gke-intelligent-inference-gateway-lab.svc.cluster.local:9090/metrics"),
		PrometheusURL:        envOrDefault("OBSERVER_PROMETHEUS_URL", "http://prometheus.gke-intelligent-inference-gateway-lab.svc.cluster.local:9090"),
		JaegerURL:            envOrDefault("OBSERVER_JAEGER_URL", "http://jaeger.gke-intelligent-inference-gateway-lab.svc.cluster.local:16686"),
		OTLPEndpoint:         os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
	}

	srv := server.New(cfg, logger)
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      600 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("starting giigl-observer-api",
			slog.String("addr", cfg.ListenAddr),
			slog.Bool("mock_mode", cfg.MockMode),
			slog.String("region", cfg.Region),
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server listen failed", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
