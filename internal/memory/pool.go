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
	Capacity        uint64
	BlockSize       uint64
	TotalBlocks     uint64
	FreeBlocks      uint64
	UsedBlocks      uint64
	Allocations     uint64
	Releases        uint64
	Failures        uint64
	HighWaterBlocks uint64
}

type poolAllocation struct {
	block int
}

type Pool struct {
	mu sync.Mutex

	name      string
	backing   []byte
	offset    uintptr
	blockSize uintptr
	alignment uintptr

	blocks []bool

	allocations map[uint64]poolAllocation
	tracker     *OwnershipTracker

	stats  PoolStats
	closed bool
}

// NewPool creates a fixed-size memory pool.
//
// The caller owns the backing memory and must not modify or reuse it
// while the pool is active.
//
// The backing memory must be large enough to hold at least one block.
// Block size must be a multiple of alignment.
func NewPool(
	name string,
	backing []byte,
	blockSize uintptr,
	alignment uintptr,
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

	// Find the first aligned address inside the supplied backing memory.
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

	p := &Pool{
		name:        name,
		backing:     backing,
		offset:      offset,
		blockSize:   blockSize,
		alignment:   alignment,
		blocks:      make([]bool, int(blockCount)),
		allocations: make(map[uint64]poolAllocation),
		tracker:     NewOwnershipTracker(),
	}

	p.stats = PoolStats{
		Capacity:    uint64(blockCount * blockSize),
		BlockSize:   uint64(blockSize),
		TotalBlocks: uint64(blockCount),
		FreeBlocks:  uint64(blockCount),
	}

	return p, nil
}

// Allocate reserves one block for the specified owner.
//
// This operation does not allocate backing memory.
func (p *Pool) Allocate(owner string) (*Handle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return nil, ErrPoolClosed
	}

	for index, allocated := range p.blocks {
		if allocated {
			continue
		}

		handle, err := p.tracker.Track(
			p.name,
			owner,
			p.blockSize,
			p.alignment,
		)
		if err != nil {
			return nil, err
		}

		p.blocks[index] = true
		p.allocations[handle.ID()] = poolAllocation{
			block: index,
		}

		p.stats.Allocations++
		p.stats.UsedBlocks++
		p.stats.FreeBlocks--

		if p.stats.UsedBlocks > p.stats.HighWaterBlocks {
			p.stats.HighWaterBlocks = p.stats.UsedBlocks
		}

		return handle, nil
	}

	p.stats.Failures++
	return nil, ErrPoolEmpty
}

// Release returns an allocated block to the pool
func (p *Pool) Release(handle *Handle, owner string) error {
	if handle == nil {
		return ErrInvalidHandle
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrPoolClosed
	}

	if handle.State() == AllocationReleased {
		return ErrDoubleFree
	}

	allocation, exists := p.allocations[handle.ID()]
	if !exists {
		return ErrHandleNotInPool
	}

	if err := p.tracker.Release(handle, owner); err != nil {
		return err
	}

	p.blocks[allocation.block] = false
	delete(p.allocations, handle.ID())

	p.stats.Releases++
	p.stats.UsedBlocks--
	p.stats.FreeBlocks++

	return nil
}

// WithBytes provides temporary access to an allocation
// The pool lock remains held during the callback, preventing concurrent
// release or reuse of this block
//
// The callback must not retain the supplied slice
func (p *Pool) WithBytes(
	handle *Handle,
	owner string,
	fn func([]byte) error,
) error {
	if handle == nil {
		return ErrInvalidHandle
	}

	if fn == nil {
		return ErrInvalidPool
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return ErrPoolClosed
	}

	allocation, exists := p.allocations[handle.ID()]
	if !exists {
		return ErrHandleNotInPool
	}

	if err := p.tracker.Validate(handle, owner); err != nil {
		return err
	}

	start := p.offset + uintptr(allocation.block)*p.blockSize
	end := start + p.blockSize

	return fn(p.backing[int(start):int(end)])
}

// Stats returns a snapshot of pool statistics
func (p *Pool) Stats() PoolStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.stats
}

// Close closes the pool if no allocations remain
//
// The caller remains responsible for the backing memory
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
