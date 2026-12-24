package producer

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/korableg/bus/internal/metrics"
)

type metric struct {
	topic     string
	eventType string
	timestamp time.Time
}

const (
	labelTopic     = "topic"
	labelEventType = "event_type"
	labelError     = "error"
)

var sendHistogram = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "kafka_producer_sending_seconds",
	Help:    "Histogram of send kafka events latency (seconds).",
	Buckets: prometheus.DefBuckets,
}, []string{labelTopic, labelEventType, labelError})

type (
	sendSeries struct {
		topic     string
		eventType string
		failed    bool
	}

	// sendObservers caches the series of sendHistogram: looking a series up by its labels costs a map
	// of the labels and a hash of them on every message. The zero value is ready to use.
	// It is not safe for concurrent use: the sends are observed by the goroutine of Producer.readEvents only.
	sendObservers struct {
		series map[sendSeries]prometheus.Observer
	}
)

func (o *sendObservers) observe(m metric, err error) {
	key := sendSeries{topic: m.topic, eventType: m.eventType, failed: err != nil}

	observer, ok := o.series[key]
	if !ok {
		if o.series == nil {
			o.series = make(map[sendSeries]prometheus.Observer)
		}

		observer = sendHistogram.WithLabelValues(m.topic, m.eventType, metrics.ErrToLabel(err))
		o.series[key] = observer
	}

	observer.Observe(time.Since(m.timestamp).Seconds())
}
