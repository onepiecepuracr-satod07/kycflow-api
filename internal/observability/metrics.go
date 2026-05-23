package observability

import "github.com/prometheus/client_golang/prometheus"

type Metrics struct {
	ReviewDuration *prometheus.HistogramVec
	RejectionTotal prometheus.Counter
	QueueDepth     *prometheus.GaugeVec
}

func NewMetrics(reg prometheus.Registerer) *Metrics {
	reviewDuration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "kyc_review_duration_seconds",
		Help:    "Duration of KYC review from submit to terminal state.",
		Buckets: []float64{1, 5, 15, 30, 60, 120, 300, 600},
	}, []string{"status"})

	rejectionTotal := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "kyc_rejection_total",
		Help: "Total number of KYC submissions rejected.",
	})

	queueDepth := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "rabbitmq_queue_depth",
		Help: "Current depth of RabbitMQ queues.",
	}, []string{"queue"})

	reg.MustRegister(reviewDuration, rejectionTotal, queueDepth)

	return &Metrics{
		ReviewDuration: reviewDuration,
		RejectionTotal: rejectionTotal,
		QueueDepth:     queueDepth,
	}
}
