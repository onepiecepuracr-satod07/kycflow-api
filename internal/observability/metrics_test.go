package observability_test

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/observability"
)

func TestNewMetrics_registersWithoutPanic(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := observability.NewMetrics(reg)

	if m.ReviewDuration == nil {
		t.Fatal("ReviewDuration histogram is nil")
	}
	if m.RejectionTotal == nil {
		t.Fatal("RejectionTotal counter is nil")
	}
	if m.QueueDepth == nil {
		t.Fatal("QueueDepth gauge is nil")
	}
}

func TestNewMetrics_metricsAreRegistered(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := observability.NewMetrics(reg)

	m.ReviewDuration.WithLabelValues("approved").Observe(1.5)
	m.RejectionTotal.Inc()
	m.QueueDepth.WithLabelValues("kyc.submissions").Set(42)

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather failed: %v", err)
	}

	names := make(map[string]struct{}, len(mfs))
	for _, mf := range mfs {
		names[mf.GetName()] = struct{}{}
	}

	for _, want := range []string{
		"kyc_review_duration_seconds",
		"kyc_rejection_total",
		"rabbitmq_queue_depth",
	} {
		if _, ok := names[want]; !ok {
			t.Errorf("metric %q not found in registry", want)
		}
	}
}
