package scheduler

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Forgetting one site's endpoint keeps the series of another site's endpoint
// with the same key.
func TestForgetMetricsKeepsOtherSites(t *testing.T) {
	const key = "metrics-test"
	for _, site := range []string{"a", "b"} {
		checksTotal.WithLabelValues(key, site, "true").Inc()
		endpointUp.WithLabelValues(key, site).Set(1)
	}
	forgetMetrics(key, "a")
	if n := checksTotal.DeletePartialMatch(prometheus.Labels{"key": key, "site": "a"}); n != 0 {
		t.Errorf("%d of a's check counters left", n)
	}
	if n := checksTotal.DeletePartialMatch(prometheus.Labels{"key": key, "site": "b"}); n != 1 {
		t.Errorf("%d of b's check counters left, want 1", n)
	}
	if !endpointUp.DeleteLabelValues(key, "b") {
		t.Error("b's up gauge was deleted")
	}
}
