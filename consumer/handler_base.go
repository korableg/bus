package consumer

import (
	"context"
	"fmt"
	"iter"
	"log/slog"
	"time"

	"github.com/cenkalti/backoff/v7"

	"github.com/korableg/bus/codec"
)

type (
	// Message is a received Kafka message.
	Message struct {
		Key       []byte
		Value     []byte
		ID        string // Value of the "id" header
		Group     string // Consumer group
		Topic     string
		TraceID   string // Value of the "trace-id" header
		Partition int32
		Offset    int64
		Timestamp time.Time
		Headers   []codec.Header // All the headers, "id" and "trace-id" included
	}

	// Offset maps a partition to an offset.
	Offset map[int32]int64

	// OffsetSeq is a sequence of partitions and offsets.
	OffsetSeq = iter.Seq2[int32, int64]

	// Handler handles the messages of one topic. HandlerProto and HandlerBatch implement it,
	// implement it yourself for a custom handling.
	Handler interface {
		codec.Meta
		// Handle handles the message. The calls for one partition are sequential, the calls for
		// different partitions are concurrent.
		Handle(context.Context, Message)
		// Offset returns the offset of the last handled message of the partition, 0 if there is none.
		// The group commits a partition up to the minimum offset among the handlers of the topic.
		Offset(partition int32) int64
	}

	handler[T any] struct {
		logger *slog.Logger

		offsets partitionOffsets

		timeoutHandler time.Duration

		retry                bool
		retryInitialInterval time.Duration
		retryMaxInterval     time.Duration
		retryMaxTime         time.Duration

		decoder   codec.Decoder[T]
		observers handlerObservers
	}
)

func newHandler[T any](decoder codec.Decoder[T], o HandlerOptions) handler[T] {
	return handler[T]{
		logger: o.Logger,

		timeoutHandler: o.Timeout,

		retry:                o.Retry,
		retryInitialInterval: o.RetryInitialInterval,
		retryMaxInterval:     o.RetryMaxInterval,
		retryMaxTime:         o.RetryMaxTime,

		decoder:   decoder,
		observers: newHandlerObservers(decoder),
	}
}

// Type returns the event type of the decoder.
func (p *handler[T]) Type() string {
	return p.decoder.Type()
}

// Topic returns the topic of the decoder.
func (p *handler[T]) Topic() string {
	return p.decoder.Topic()
}

// Offset returns the offset of the last handled message of the partition, 0 if there is none.
func (h *handler[T]) Offset(part int32) (off int64) {
	return h.offsets.get(part)
}

func (h *handler[T]) updateOffset(offset Offset) {
	for part, off := range offset {
		h.offsets.set(part, off)
	}
}

func (h *handler[T]) handle(ctx context.Context, f func(ctx context.Context) error) (err error) {
	if !h.retry {
		return h.handleCtx(ctx, f)
	}

	var startedAt time.Time
	if h.retryMaxTime > 0 {
		startedAt = time.Now()
	}

	// The first attempt is made without the retry machinery: nearly every message is handled at once,
	// and building the backoff and its options costs several allocations.
	if err = h.handleCtx(ctx, f); err == nil {
		return nil
	}

	return h.retryHandle(ctx, f, err, startedAt)
}

// retryHandle retries f after its first attempt, made at startedAt, has failed with firstErr.
func (h *handler[T]) retryHandle(
	ctx context.Context, f func(ctx context.Context) error, firstErr error, startedAt time.Time,
) error {
	// zero disables the limit, the backoff default is 15 minutes
	maxTime := h.retryMaxTime
	if maxTime > 0 {
		// the limit includes the first attempt; a non-positive rest must not disable the limit
		maxTime = max(maxTime-time.Since(startedAt), 1)
	}

	bo := backoff.NewExponentialBackOff()
	bo.InitialInterval = h.retryInitialInterval
	bo.MaxInterval = h.retryMaxInterval

	first := true

	// The retries don't stop on the cancellation of ctx, otherwise the message would be dropped
	// on a rebalance. The handler function still gets ctx.
	_, err := backoff.Retry(context.WithoutCancel(ctx), func() (struct{}, error) {
		if first {
			// the result of the attempt already made: the backoff decides what to do with it
			// (a permanent error, the notification, the wait) as with any other attempt
			first = false
			return struct{}{}, firstErr
		}

		return struct{}{}, h.handleCtx(ctx, f)
	},
		backoff.WithBackOff(bo),
		backoff.WithMaxElapsedTime(maxTime),
		backoff.WithNotify(func(err error, d time.Duration) {
			h.logger.ErrorContext(ctx, "scheduled retry on the consumer handler",
				"interval", d,
				"err", err,
				"topic", h.decoder.Topic())
		}),
	)

	return err
}

func (h *handler[T]) handleCtx(ctx context.Context, f func(ctx context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()

	var cancel context.CancelFunc
	if h.timeoutHandler > 0 {
		ctx, cancel = context.WithTimeout(ctx, h.timeoutHandler)
		defer cancel()
	}

	start := time.Now()

	err = f(ctx)
	h.observers.observe(start, err)

	return err
}
