package wire

import (
	"sync"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/korableg/bus/codec"
	"github.com/korableg/bus/codec/proto/event"
)

// typeInfo is what the encoder needs to know about a message type. It is the same for all the messages
// of the type, so it is built once: reading an option of a descriptor (proto.GetExtension) allocates
// and is the most expensive part of encoding a small message.
type typeInfo struct {
	meta
	key     protoreflect.FieldDescriptor // the field with the key option, nil if there is none
	headers []codec.Header               // shared by all the messages of the type, read-only
}

var (
	typeInfos sync.Map // protoreflect.MessageDescriptor -> *typeInfo, a lock-free read
	noType    = new(typeInfo)
)

func typeInfoOf(msg proto.Message) *typeInfo {
	var descr = msg.ProtoReflect().Descriptor()

	if info, ok := typeInfos.Load(descr); ok {
		return info.(*typeInfo) //nolint: errcheck
	}

	var (
		m    = newMeta(msg)
		info = &typeInfo{
			meta:    m,
			key:     keyFieldLong(msg),
			headers: []codec.Header{{Key: headerType, Value: []byte(m.typ)}},
		}
	)

	actual, _ := typeInfos.LoadOrStore(descr, info)

	return actual.(*typeInfo) //nolint: errcheck
}

func keyFieldLong(msg proto.Message) protoreflect.FieldDescriptor {
	if msg == nil {
		return nil
	}

	var (
		fields  = msg.ProtoReflect().Descriptor().Fields()
		field   protoreflect.FieldDescriptor
		keyExt  any
		key, ok bool
	)

	for i := 0; i < fields.Len(); i++ {
		field = fields.Get(i)
		keyExt = proto.GetExtension(field.Options(), event.E_Key)

		if key, ok = keyExt.(bool); ok && key {
			return field
		}
	}

	return nil
}
