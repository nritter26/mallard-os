package memory

import (
	"errors"
	"sync"
	"unsafe"
)

var (
	ErrPoolEmpty       = errors.New("memory pool exhausted")
	ErrInvalidPool     = errors.New("invalid memory pool configuration")
	ErrPoolClosed      = errors.New("memory pool is closed")
	ErrHandleNotInPool = errors.New("allocation does not belong to this pool")
)

type PoolStats struct {
	Capacity            uint64
	BlockSize           uint64
	TotalBlocks         uint64
	FreeBlocks          uint64
	UsedBlocks          uint64
	Allocations         uint64
	Releases            uint64
	Failures            uint64
	HighWaterBlocks     uint64
	MetadataCapacity    uint64
	FreeMetadataRecords uint64
	MetadataFailures    uint64
}

type allocationRecord struct {
	owner      string
	block      uint32
	generation uint32
	active     bool
	retired    bool
}

type Pool struct {
	mu sync.Mutex

	name      string
	backing   []byte
	offset    uintptr
	blockSize uintptr
	alignment uintptr

	bitmap  []uint64
	records []allocationRecord

	stats  PoolStats
	closed bool
}

// NewPool creates a fixed-capacity memory pool
//
// maxAllocations optionally sets the maximum number of simultaneous
// allocation records. If omitted, it defaults to the number of blocks
//
// All metadata is allocated during initialization, not during Allocate
// or Release
func NewPool(
	name string,
	backing []byte,
	blockSize uintptr,
	alignment uintptr,
	maxAllocations ...uint32,
) (*Pool, error) {
	if name == "" || len(backing) == 0 || blockSize == 0 {
		return nil, ErrInvalidPool
	}

	if alignment == 0 || alignment&(alignment-1) != 0 {
		return nil, ErrInvalidAlignment
	}

	if blockSize%alignment != 0 {
		return nil, ErrInvalidPool
	}

	base := uintptr(unsafe.Pointer(&backing[0]))
	offset := (alignment - base%alignment) % alignment

	if offset >= uintptr(len(backing)) {
		return nil, ErrInvalidPool
	}

	usable := uintptr(len(backing)) - offset
	blockCount := usable / blockSize

	if blockCount == 0 {
		return nil, ErrInvalidPool
	}

	capacity := uint64(blockCount)

	if len(maxAllocations) > 1 {
		return nil, ErrInvalidMetadataCapacity
	}
	if len(maxAllocations) == 1 {
		if maxAllocations[0] == 0 ||
			uint64(maxAllocations[0]) > capacity {
			return nil, ErrInvalidMetadataCapacity
		}
		capacity = uint64(maxAllocations[0])
	}

	bitmapWords := (blockCount + 63) / 64

	p := &Pool{
		name:      name,
		backing:   backing,
		offset:    offset,
		blockSize: blockSize,
		alignment: alignment,
		bitmap:    make([]uint64, int(bitmapWords)),
		records:   make([]allocationRecord, int(capacity)),
	}

	p.stats = PoolStats{
		Capacity:            uint64(blockCount * blockSize),
		BlockSize:           uint64(blockSize),
		TotalBlocks:         uint64(blockCount),
		FreeBlocks:          uint64(blockCount),
		MetadataCapacity:    capacity,
		FreeMetadataRecords: capacity,
	}

	return p, nil
}

func (p *Pool) Allocate(owner string) (Handle, error) {
	if owner == "" {
		return Handle{}, ErrInvalidOwner
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return Handle{}, ErrPoolClosed
	}

	block, found := p.findFreeBlock()
	if !found {
		p.stats.Failures++
		return Handle{}, ErrPoolEmpty
	}

	slot := -1

	for i := range p.records {
		record := &p.records[i]

		if record.active || record.retired {
			continue
		}

		if record.generation == ^uint32(0) {
			record.retired = true
			continue
		}

		slot = i
		break
	}

	if slot < 0 {
		p.stats.Failures++
		p.stats.MetadataFailures++
		return Handle{}, ErrMetadataExhausted
	}

	record := &p.records[slot]
	record.generation++
	record.owner = owner
	record.block = block
	record.active = true

	p.setBlock(block, true)

	p.stats.Allocations++
	p.stats.UsedBlocks++
	p.stats.FreeBlocks--
	p.stats.FreeMetadataRecords--

	if p.stats.UsedBlocks > p.stats.HighWaterBlocks {
		p.stats.HighWaterBlocks = p.stats.UsedBlocks
	}

	return Handle{
		pool:       p,
		slot:       uint32(slot),
		generation: record.generation,
	}, nil
}

func (p *Pool) Release(handle Handle, owner string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrPoolClosed
	}

	record, err := p.getRecord(handle)
	if err != nil {
		return err
	}

	if !record.active {
		return ErrDoubleFree
	}

	if record.owner != owner {
		return ErrWrongOwner
	}

	p.setBlock(record.block, false)

	record.active = false
	record.owner = ""

	p.stats.Releases++
	p.stats.UsedBlocks--
	p.stats.FreeBlocks++
	p.stats.FreeMetadataRecords++

	return nil
}

// WithBytes provides temporary access to an allocation
// The pool lock remains held during the callback to prevent concurrent
// release or reuse. The callback must not retain the slice or call
// methods on this pool, as doing so can cause use-after-release or deadlock
func (p *Pool) WithBytes(
	handle Handle,
	owner string,
	fn func([]byte) error,
) error {
	if fn == nil {
		return ErrInvalidPool
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrPoolClosed
	}

	record, err := p.getRecord(handle)
	if err != nil {
		return err
	}

	if !record.active {
		return ErrUseAfterRelease
	}
	if record.owner != owner {
		return ErrWrongOwner
	}

	start := p.offset + uintptr(record.block)*p.blockSize
	end := start + p.blockSize

	return fn(p.backing[int(start):int(end)])
}

func (p *Pool) getRecord(handle Handle) (*allocationRecord, error) {
	if handle.pool != p || handle.generation == 0 {
		return nil, ErrHandleNotInPool
	}
	if int(handle.slot) >= len(p.records) {
		return nil, ErrInvalidHandle
	}

	record := &p.records[handle.slot]

	if record.generation != handle.generation {
		return nil, ErrUseAfterRelease
	}

	return record, nil
}

func (p *Pool) findFreeBlock() (uint32, bool) {
	for wordIndex, word := range p.bitmap {
		if word == ^uint64(0) {
			continue
		}

		for bit := uint32(0); bit < 64; bit++ {
			block := uint64(wordIndex)*64 + uint64(bit)
			if block >= p.stats.TotalBlocks {
				break
			}

			if word&(uint64(1)<<bit) == 0 {
				return uint32(block), true
			}
		}
	}

	return 0, false
}

func (p *Pool) setBlock(block uint32, allocated bool) {
	word := block / 64
	bit := block % 64
	mask := uint64(1) << bit

	if allocated {
		p.bitmap[word] |= mask
	} else {
		p.bitmap[word] &^= mask
	}
}

func (p *Pool) Stats() PoolStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.stats
}

func (p *Pool) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrPoolClosed
	}

	if p.stats.UsedBlocks != 0 {
		return ErrPoolInUse
	}

	p.closed = true
	return nil
}
