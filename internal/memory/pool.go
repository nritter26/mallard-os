package memory

import (
	"errors"
	"sync"
	"unsafe"
)

var (
	ErrPoolEmpty        = errors.New("memory pool exhausted")
	ErrInvalidPool      = errors.New("invalid memory pool configuration")
	ErrPoolClosed       = errors.New("memory pool is closed")
	ErrHandleNotInPool  = errors.New("allocation does not belong to this pool")
	ErrMemoryCorruption = errors.New("memory corruption detected")
	ErrPoolQuarantined  = errors.New("memory pool has quarantined blocks")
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

	BorrowCapacity      uint64
	FreeBorrowRecords   uint64
	ActiveBorrows       uint64
	PeakBorrows         uint64
	BorrowFailures      uint64

	QuarantinedBlocks   uint64
	CorruptionEvents    uint64

	HistoryCapacity     uint64
	HistoryCount        uint64
	HistoryDropped      uint64
}

type allocationRecord struct {
	owner         string
	block         uint32
	generation    uint32
	active        bool
	retired       bool

	// Protects concurrent operations through a mutable view
	accessMu      sync.RWMutex

	activeBorrows uint32
	readBorrows   uint32
	writeBorrow   bool
}

type Pool struct {
	mu sync.Mutex

	name            string
	backing         []byte
	offset          uintptr
	blockSize       uintptr
	alignment       uintptr

	bitmap          []uint64
	records         []allocationRecord
	borrows         []borrowRecord

	stats           PoolStats
	closed          bool

	poisoned        []uint64
	quarantined     []uint64

	debugPoison     bool
	poisonPattern   byte

	history         []AllocationEvent
	historyNext     uint32
	historySequence uint64
}

// PoolOptions configures fixed-capacity pool metadata
type PoolOptions struct {
	// MaxAllocations limits simultaneous allocations
	// Zero defaults to the number of physical blocks
	MaxAllocations uint32

	// MaxBorrows limits simultaneous borrow scopes
	// Zero defaults to MaxAllocations
	MaxBorrows uint32

	// DebugPoison enables released-memory poisoning and corruption detection
	DebugPoison bool

	// PoisonPattern is the byte used to poison released blocks
	// Zero defaults to 0xDD when DebugPoison is enabled
	PoisonPattern byte

	HistoryCapacity uint32
}

// NewPool preserves the original constructor API
func NewPool(
	name string,
	backing []byte,
	blockSize uintptr,
	alignment uintptr,
	maxAllocations ...uint32,
) (*Pool, error) {
	if len(maxAllocations) > 1 {
		return nil, ErrInvalidMetadataCapacity
	}

	options := PoolOptions{}

	if len(maxAllocations) == 1 {
		if maxAllocations[0] == 0 {
			return nil, ErrInvalidMetadataCapacity
		}
		options.MaxAllocations = maxAllocations[0]
	}

	return NewPoolWithOptions(
		name,
		backing,
		blockSize,
		alignment,
		options,
	)
}

// NewPoolWithOptions creates a fixed-capacity memory pool
func NewPoolWithOptions(
	name string,
	backing []byte,
	blockSize uintptr,
	alignment uintptr,
	options PoolOptions,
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

	// Block indexes are uint32 throughout the allocator
	if uint64(blockCount) > uint64(^uint32(0)) {
		return nil, ErrInvalidPool
	}

	capacity := uint64(blockCount)

	if options.MaxAllocations != 0 {
		if uint64(options.MaxAllocations) > capacity {
			return nil, ErrInvalidMetadataCapacity
		}
		capacity = uint64(options.MaxAllocations)
	}

	maxInt := uint64(^uint(0) >> 1)
	if capacity > maxInt {
		return nil, ErrInvalidMetadataCapacity
	}

	borrowCapacity := capacity

	if options.MaxBorrows != 0 {
		borrowCapacity = uint64(options.MaxBorrows)
	}

	if borrowCapacity == 0 || borrowCapacity > maxInt {
		return nil, ErrInvalidBorrowCapacity
	}

	historyCapacity := uint64(options.HistoryCapacity)

	if historyCapacity > maxInt {
		return nil, ErrInvalidMetadataCapacity
	}

	bitmapWords := (blockCount + 63) / 64

	poisonPattern := options.PoisonPattern
	if options.DebugPoison && poisonPattern == 0 {
		poisonPattern = 0xDD
	}

	p := &Pool{
		name:      name,
		backing:   backing,
		offset:    offset,
		blockSize: blockSize,
		alignment: alignment,

		bitmap:        make([]uint64, int(bitmapWords)),
		records:       make([]allocationRecord, int(capacity)),
		borrows:       make([]borrowRecord, int(borrowCapacity)),

		poisoned:      make([]uint64, int(bitmapWords)),
		quarantined:   make([]uint64, int(bitmapWords)),

		debugPoison:   options.DebugPoison,
		poisonPattern: poisonPattern,

		history:       make([]AllocationEvent, int(historyCapacity)),
	}

	p.stats = PoolStats{
		Capacity:            uint64(blockCount * blockSize),
		BlockSize:           uint64(blockSize),
		TotalBlocks:         uint64(blockCount),
		FreeBlocks:          uint64(blockCount),
		MetadataCapacity:    capacity,
		FreeMetadataRecords: capacity,
		BorrowCapacity:      borrowCapacity,
		FreeBorrowRecords:   borrowCapacity,
		HistoryCapacity:     historyCapacity,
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
		p.recordEvent(AllocationEvent{
			Type: EventAllocationFailure,
			Owner: owner,
			Failure: FailurePoolClosed,
		})
		return Handle{}, ErrPoolClosed
	}

	block, found, err := p.findFreeBlock()

	if err != nil {
		p.stats.Failures++

		reason := FailurePoolEmpty

		switch err {
			case ErrPoolQuarantined:
				reason = FailurePoolQuarantined
			case ErrMemoryCorruption:
				reason = FailureMemoryCorruption
		}

		p.recordEvent(AllocationEvent{
			Type:    EventAllocationFailure,
			Owner:   owner,
			Failure: reason,
		})

		if err == ErrMemoryCorruption {
			p.recordEvent(AllocationEvent{
				Type:    EventCorruption,
				Failure: FailureMemoryCorruption,
			})

			p.recordEvent(AllocationEvent{
				Type:    EventQuarantine,
				Failure: FailureMemoryCorruption,
			})
		}

		return Handle{}, err
	}

	if !found {
		p.stats.Failures++

		p.recordEvent(AllocationEvent{
			Type: EventAllocationFailure,
			Owner: owner,
			Failure: FailurePoolEmpty,
		})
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
		p.recordEvent(AllocationEvent{
			Type: EventMetadataExhausted,
			Owner: owner,
			Block: block,
			HasBlock: true,
			Failure: FailureMetadataExhausted,
		})
		return Handle{}, ErrMetadataExhausted
	}

	// Metadata is secured. The verified block can now be reused
	bitmapSet(p.poisoned, block, false)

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

	p.recordEvent(AllocationEvent{
		Type:       EventAllocation,
		Owner:      owner,
		Block:      block,
		HasBlock:   true,
		Generation: record.generation,
	})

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

	if record.activeBorrows != 0 {
		return ErrBorrowActive
	}
	p.poisonBlock(record.block)
	p.setBlock(record.block, false)

	p.recordEvent(AllocationEvent{
		Type:       EventRelease,
		Owner:      record.owner,
		Block:      record.block,
		HasBlock:   true,
		Generation: record.generation,
	})

	record.active = false
	record.owner = ""

	p.stats.Releases++
	p.stats.UsedBlocks--
	p.stats.FreeBlocks++
	p.stats.FreeMetadataRecords++

	return nil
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

func (p *Pool) findFreeBlock() (uint32, bool, error) {
	for wordIndex, word := range p.bitmap {
		for bit := uint32(0); bit < 64; bit++ {
			block := uint64(wordIndex)*64 + uint64(bit)

			if block >= p.stats.TotalBlocks {
				break
			}

			mask := uint64(1) << bit

			// Allocated blocks are unavailable
			if word&mask != 0 {
				continue
			}

			blockIndex := uint32(block)

			// Quarantined blocks must never be reused
			if bitmapHas(p.quarantined, blockIndex) {
				continue
			}

			// Verify previously released memory before reuse
			if !p.verifyPoison(blockIndex) {
				bitmapSet(p.poisoned, blockIndex, false)
				bitmapSet(p.quarantined, blockIndex, true)

				p.stats.FreeBlocks--
				p.stats.QuarantinedBlocks++
				p.stats.CorruptionEvents++

				p.recordEvent(AllocationEvent{
					Type:     EventCorruption,
					Block:    blockIndex,
					HasBlock: true,
					Failure:  FailureMemoryCorruption,
				})

				p.recordEvent(AllocationEvent{
					Type:     EventQuarantine,
					Block:    blockIndex,
					HasBlock: true,
					Failure:  FailureMemoryCorruption,
				})

				return 0, false, ErrMemoryCorruption
			}

			return blockIndex, true, nil
		}
	}

	if p.stats.FreeBlocks == 0 {
		if p.stats.QuarantinedBlocks > 0 {
			return 0, false, ErrPoolQuarantined
		}

		return 0, false, ErrPoolEmpty
	}

	return 0, false, nil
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

func bitmapHas(bitmap []uint64, block uint32) bool {
	word := block / 64
	bit := block % 64

	if int(word) >= len(bitmap) {
		return false
	}

	return bitmap[word]&(uint64(1)<<bit) != 0
}

func bitmapSet(bitmap []uint64, block uint32, value bool) {
	word := block / 64
	bit := block % 64
	mask := uint64(1) << bit

	if value {
		bitmap[word] |= mask
	} else {
		bitmap[word] &^= mask
	}
}

func (p *Pool) blockBytes(block uint32) []byte {
	start := p.offset + uintptr(block)*p.blockSize
	end := start + p.blockSize

	return p.backing[int(start):int(end)]
}

func (p *Pool) poisonBlock(block uint32) {
	if !p.debugPoison {
		return
	}

	data := p.blockBytes(block)

	for i := range data {
		data[i] = p.poisonPattern
	}

	bitmapSet(p.poisoned, block, true)
}

func (p *Pool) verifyPoison(block uint32) bool {
	if !bitmapHas(p.poisoned, block) {
		return true
	}

	data := p.blockBytes(block)

	for i := range data {
		if data[i] != p.poisonPattern {
			return false
		}
	}

	return true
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
