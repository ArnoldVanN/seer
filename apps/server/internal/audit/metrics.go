package audit

import "github.com/prometheus/client_golang/prometheus"

// Stages of recording an admin API write that can fail. A failed StageBefore
// still records the write, without its fields. The others lose the entry.
const (
	StageBefore = "load_before"
	StageAfter  = "load_after"
	StageWrite  = "write"
)

var recordFailures = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "argus_audit_record_failures_total",
	Help: "Admin API writes whose audit entry failed, by stage: load_before records the entry without its fields, load_after and write lose it.",
}, []string{"stage"})

func init() {
	prometheus.MustRegister(recordFailures)
	for _, s := range []string{StageBefore, StageAfter, StageWrite} {
		recordFailures.WithLabelValues(s)
	}
}

// Failed counts a failure at stage.
func Failed(stage string) { recordFailures.WithLabelValues(stage).Inc() }
