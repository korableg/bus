package consumer

import (
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/korableg/bus/codec"
)

const (
	labelTopic     = "topic"
	labelEventType = "event_type"
	labelError     = "error"
	labelPartition = "partition"
)

var (
	handlerHistogram = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "kafka_consumer_handler_seconds",
		Help:    "Histogram of the handling kafka events latency (seconds).",
		Buckets: prometheus.DefBuckets,
	}, []string{labelTopic, labelEventType, labelError})

	// committedOffset is the committed offset by partition. After a rebalance the previous owner keeps
	// exporting the last value of the partition, so use max by (topic, partition) in the queries.
	committedOffset = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "kafka_consumer_committed_offset",
		Help: "Committed offset (the next offset to consume) by partition.",
	}, []string{labelTopic, labelPartition})
)

// handlerObservers are the series of handlerHistogram of one handler, by the "error" label.
// The topic and the event type of a handler never change, so the series are looked up once instead of
// building the map of the labels and hashing them on every message. They are looked up on the first use:
// a handler exports no series before its first message.
type handlerObservers struct {
	handled, failed func() prometheus.Observer
}

func newHandlerObservers(meta codec.Meta) handlerObservers {
	observer := func(failed bool) func() prometheus.Observer {
		return sync.OnceValue(func() prometheus.Observer {
			// the values of the "error" label are the ones of metrics.ErrToLabel
			return handlerHistogram.WithLabelValues(meta.Topic(), meta.Type(), strconv.FormatBool(failed))
		})
	}

	return handlerObservers{
		handled: observer(false),
		failed:  observer(true),
	}
}

// observe records the time since start for a call which has returned err.
func (o handlerObservers) observe(start time.Time, err error) {
	observer := o.handled
	if err != nil {
		observer = o.failed
	}

	observer().Observe(time.Since(start).Seconds())
}

func setCommitted(topic string, partition int32, offset int64) {
	committedOffset.With(prometheus.Labels{
		labelTopic:     topic,
		labelPartition: strconv.Itoa(int(partition)),
	}).Set(float64(offset))
}
