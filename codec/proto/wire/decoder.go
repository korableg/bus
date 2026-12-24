package wire

import (
	"bytes"
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/korableg/bus/codec"
)

type decoder[T proto.Message] struct {
	meta
	msgType protoreflect.MessageType // the type of T, resolved once
}

func (d *decoder[T]) Unmarshal(data []byte, headers []codec.Header) (msg T, err error) {
	var (
		typ []byte
		ok  bool
	)
	for _, h := range headers {
		if bytes.Equal(headerType, h.Key) {
			typ = h.Value
			break
		}
	}

	// the conversion inside a comparison doesn't allocate
	if string(typ) != d.typ {
		return msg, codec.ErrWrongType
	}

	protoMsg := d.msgType.New().Interface()

	err = proto.Unmarshal(data, protoMsg)
	if err != nil {
		return msg, fmt.Errorf("unmarshal message: %w", err)
	}

	msg, ok = protoMsg.(T)
	if !ok {
		return msg, errors.New("casting message type error")
	}

	return msg, nil
}

// Decoder returns the decoder of the messages of type T to pass to consumer.NewHandler
// or consumer.NewHandlerBatch, e.g. Decoder[*events.OrderCreated](). It returns codec.ErrWrongType
// for a message whose "type" header is another message.
func Decoder[T proto.Message]() codec.Decoder[T] {
	var zero T
	return &decoder[T]{
		meta:    newMeta(zero),
		msgType: zero.ProtoReflect().Type(),
	}
}
