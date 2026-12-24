package consumer

import (
	"maps"
	"sync"
	"sync/atomic"
)

type (
	// partitionOffsets holds the offset of the last handled message by partition.
	//
	// Every message sets the offset of its partition, and the partitions are handled concurrently,
	// so the offsets have no common lock: a partition has its own atomic, and the map of them
	// is replaced (under mu) only when a new partition appears.
	partitionOffsets struct {
		parts atomic.Pointer[map[int32]*partitionOffset]
		mu    sync.Mutex
	}

	partitionOffset struct {
		value atomic.Int64
	}
)

// get returns the offset of the partition, 0 if there is none.
func (o *partitionOffsets) get(partition int32) int64 {
	if parts := o.parts.Load(); parts != nil {
		if p, ok := (*parts)[partition]; ok {
			return p.value.Load()
		}
	}

	return 0
}

func (o *partitionOffsets) set(partition int32, offset int64) {
	if parts := o.parts.Load(); parts != nil {
		if p, ok := (*parts)[partition]; ok {
			p.value.Store(offset)
			return
		}
	}

	o.add(partition, offset)
}

func (o *partitionOffsets) add(partition int32, offset int64) {
	o.mu.Lock()
	defer o.mu.Unlock()

	var parts map[int32]*partitionOffset
	if p := o.parts.Load(); p != nil {
		parts = *p
	}

	if p, ok := parts[partition]; ok {
		p.value.Store(offset)
		return
	}

	var (
		next = make(map[int32]*partitionOffset, len(parts)+1)
		p    = new(partitionOffset)
	)

	maps.Copy(next, parts)
	p.value.Store(offset)
	next[partition] = p

	o.parts.Store(&next)
}
