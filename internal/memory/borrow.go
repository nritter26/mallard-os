package memory

import (
	"errors"
	"sync"
)

var (
	ErrBorrowActive          = errors.New("allocation has active borrows")
	ErrBorrowConflict        = errors.New("borrow conflicts with an active borrow")
	ErrBorrowCapacity        = errors.New("borrow metadata exhausted")
	ErrBorrowExpired         = errors.New("borrow is no longer active")
	ErrBorrowBounds          = errors.New("borrow access is out of bounds")
	ErrInvalidBorrowCallback = errors.New("borrow callback cannot be nil")
	ErrInvalidBorrowCapacity = errors.New("invalid borrow capacity")
)

type borrowMode uint8

const (
	borrowReadOnly borrowMode = iota + 1
	borrowReadWrite
)

// borrowRecord is allocated during pool initialization
// Its mutex protects the lifetime of views referencing this record
type borrowRecord struct {
	mu sync.RWMutex

	generation uint32

	allocationSlot       uint32
	allocationGeneration uint32

	mode    borrowMode
	active  bool
	retired bool
}

// ReadOnlyView provides read-only access during a scoped borrow
//
// A view retained after its callback exits is invalid
type ReadOnlyView struct {
	pool       *Pool
	slot       uint32
	generation uint32
}

// MutableView provides controlled read/write access during a scoped borrow
//
// A view retained after its callback exits is invalid
type MutableView struct {
	pool       *Pool
	slot       uint32
	generation uint32
}

func (p *Pool) beginBorrow(
	handle Handle,
	owner string,
	mode borrowMode,
) (uint32, uint32, error) {
	if p == nil {
		return 0, 0, ErrInvalidPool
	}

	if owner == "" {
		return 0, 0, ErrInvalidOwner
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return 0, 0, ErrPoolClosed
	}

	record, err := p.getRecord(handle)
	if err != nil {
		return 0, 0, err
	}

	if !record.active {
		return 0, 0, ErrUseAfterRelease
	}

	if record.owner != owner {
		return 0, 0, ErrWrongOwner
	}

	// Read-only borrows may coexist
	// A mutable borrow requires exclusive access
	if mode == borrowReadOnly {
		if record.writeBorrow {
			p.stats.BorrowFailures++
			return 0, 0, ErrBorrowConflict
		}
	} else {
		if record.activeBorrows != 0 {
			p.stats.BorrowFailures++
			return 0, 0, ErrBorrowConflict
		}
	}

	slot := -1
	var generation uint32

	for i := range p.borrows {
		borrow := &p.borrows[i]

		borrow.mu.Lock()

		if borrow.active || borrow.retired {
			borrow.mu.Unlock()
			continue
		}

		if borrow.generation == ^uint32(0) {
			borrow.retired = true
			borrow.mu.Unlock()
			continue
		}

		borrow.generation++

		borrow.allocationSlot = handle.slot
		borrow.allocationGeneration = handle.generation
		borrow.mode = mode
		borrow.active = true

		generation = borrow.generation

		borrow.mu.Unlock()

		slot = i
		break
	}

	if slot < 0 {
		p.stats.BorrowFailures++
		return 0, 0, ErrBorrowCapacity
	}

	record.activeBorrows++

	if mode == borrowReadOnly {
		record.readBorrows++
	} else {
		record.writeBorrow = true
	}

	p.stats.ActiveBorrows++
	p.stats.FreeBorrowRecords--

	if p.stats.ActiveBorrows > p.stats.PeakBorrows {
		p.stats.PeakBorrows = p.stats.ActiveBorrows
	}

	return uint32(slot), generation, nil
}

func (p *Pool) endBorrow(slot, generation uint32) {
	if p == nil || int(slot) >= len(p.borrows) {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	borrow := &p.borrows[slot]
	borrow.mu.Lock()
	defer borrow.mu.Unlock()

	if !borrow.active || borrow.generation != generation {
		return
	}

	allocationSlot := borrow.allocationSlot
	allocationGeneration := borrow.allocationGeneration
	mode := borrow.mode

	// Validate the allocation reference before modifying its counters
	valid := int(allocationSlot) < len(p.records)

	var record *allocationRecord

	if valid {
		record = &p.records[allocationSlot]

		valid = record.active &&
		record.generation == allocationGeneration &&
		record.activeBorrows > 0
	}

	if valid {
		valid = p.stats.ActiveBorrows > 0 &&
		p.stats.FreeBorrowRecords < p.stats.BorrowCapacity
	}

	if valid {
		switch mode {
			case borrowReadOnly:
				valid = record.readBorrows > 0
			case borrowReadWrite:
				valid = record.writeBorrow
			default:
				valid = false
		}
	}

	// Retire inconsistent metadata rather than making it reusable
	if !valid {
		borrow.active = false
		borrow.retired = true
		borrow.mode = 0
		borrow.allocationSlot = 0
		borrow.allocationGeneration = 0

		if p.stats.ActiveBorrows > 0 {
			p.stats.ActiveBorrows--
		}

		return
	}

	record.activeBorrows--

	if mode == borrowReadOnly {
		record.readBorrows--
	} else {
		record.writeBorrow = false
	}

	borrow.active = false
	borrow.mode = 0
	borrow.allocationSlot = 0
	borrow.allocationGeneration = 0

	p.stats.ActiveBorrows--
	p.stats.FreeBorrowRecords++
}

// lockBorrow validates a view and keeps its lifetime token locked
// The caller must call borrow.mu.RUnlock()
func (p *Pool) lockBorrow(
	slot uint32,
	generation uint32,
	mode borrowMode,
) (*borrowRecord, *allocationRecord, []byte, error) {
	if p == nil || int(slot) >= len(p.borrows) {
		return nil, nil, nil, ErrBorrowExpired
	}

	borrow := &p.borrows[slot]
	borrow.mu.RLock()

	if !borrow.active ||
		borrow.generation != generation ||
		borrow.mode != mode {
		borrow.mu.RUnlock()
		return nil, nil, nil, ErrBorrowExpired
	}

	if int(borrow.allocationSlot) >= len(p.records) {
		borrow.mu.RUnlock()
		return nil, nil, nil, ErrBorrowExpired
	}

	record := &p.records[borrow.allocationSlot]

	if !record.active ||
		record.generation != borrow.allocationGeneration {
		borrow.mu.RUnlock()
		return nil, nil, nil, ErrBorrowExpired
	}

	start := p.offset + uintptr(record.block)*p.blockSize
	end := start + p.blockSize

	if end > uintptr(len(p.backing)) {
		borrow.mu.RUnlock()
		return nil, nil, nil, ErrBorrowExpired
	}

	data := p.backing[int(start):int(end)]

	return borrow, record, data, nil
}

// WithReadOnly executes fn with read-only access
// Multiple read-only borrows may coexist
func (p *Pool) WithReadOnly(
	handle Handle,
	owner string,
	fn func(ReadOnlyView) error,
) error {
	if fn == nil {
		return ErrInvalidBorrowCallback
	}

	slot, generation, err := p.beginBorrow(
		handle,
		owner,
		borrowReadOnly,
	)
	if err != nil {
		return err
	}

	defer p.endBorrow(slot, generation)

	return fn(ReadOnlyView{
		pool:       p,
		slot:       slot,
		generation: generation,
	})
}

// WithReadWrite executes fn with exclusive mutable access
func (p *Pool) WithReadWrite(
	handle Handle,
	owner string,
	fn func(MutableView) error,
) error {
	if fn == nil {
		return ErrInvalidBorrowCallback
	}

	slot, generation, err := p.beginBorrow(
		handle,
		owner,
		borrowReadWrite,
	)
	if err != nil {
		return err
	}

	defer p.endBorrow(slot, generation)

	return fn(MutableView{
		pool:       p,
		slot:       slot,
		generation: generation,
	})
}

// Len returns the allocation length while the borrow is active
func (v ReadOnlyView) Len() (uintptr, error) {
	borrow, _, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadOnly,
	)
	if err != nil {
		return 0, err
	}

	borrow.mu.RUnlock()

	return uintptr(len(data)), nil
}

// ReadAt reads one byte
func (v ReadOnlyView) ReadAt(offset uintptr) (byte, error) {
	borrow, record, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadOnly,
	)
	if err != nil {
		return 0, err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.RLock()
	defer record.accessMu.RUnlock()

	if offset >= uintptr(len(data)) {
		return 0, ErrBorrowBounds
	}

	return data[int(offset)], nil
}

// CopyTo copies bytes from the allocation into dst
func (v ReadOnlyView) CopyTo(dst []byte, offset uintptr) (int, error) {
	borrow, record, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadOnly,
	)
	if err != nil {
		return 0, err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.RLock()
	defer record.accessMu.RUnlock()

	if offset > uintptr(len(data)) {
		return 0, ErrBorrowBounds
	}

	start := int(offset)

	if len(dst) > len(data)-start {
		return 0, ErrBorrowBounds
	}

	return copy(dst, data[start:start+len(dst)]), nil
}

// Len returns the allocation length while the mutable borrow is active
func (v MutableView) Len() (uintptr, error) {
	borrow, _, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadWrite,
	)
	if err != nil {
		return 0, err
	}

	borrow.mu.RUnlock()

	return uintptr(len(data)), nil
}

// ReadAt reads one byte through a mutable view
func (v MutableView) ReadAt(offset uintptr) (byte, error) {
	borrow, record, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadWrite,
	)
	if err != nil {
		return 0, err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.RLock()
	defer record.accessMu.RUnlock()

	if offset >= uintptr(len(data)) {
		return 0, ErrBorrowBounds
	}

	return data[int(offset)], nil
}

// WriteAt writes one byte
func (v MutableView) WriteAt(offset uintptr, value byte) error {
	borrow, record, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadWrite,
	)
	if err != nil {
		return err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.Lock()
	defer record.accessMu.Unlock()

	if offset >= uintptr(len(data)) {
		return ErrBorrowBounds
	}

	data[int(offset)] = value

	return nil
}

// CopyTo copies bytes from the allocation into dst
func (v MutableView) CopyTo(dst []byte, offset uintptr) (int, error) {
	borrow, record, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadWrite,
	)
	if err != nil {
		return 0, err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.RLock()
	defer record.accessMu.RUnlock()

	if offset > uintptr(len(data)) {
		return 0, ErrBorrowBounds
	}

	start := int(offset)

	if len(dst) > len(data)-start {
		return 0, ErrBorrowBounds
	}

	return copy(dst, data[start:start+len(dst)]), nil
}

// CopyFrom copies src into the allocation
func (v MutableView) CopyFrom(src []byte, offset uintptr) (int, error) {
	borrow, record, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadWrite,
	)
	if err != nil {
		return 0, err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.Lock()
	defer record.accessMu.Unlock()

	if offset > uintptr(len(data)) {
		return 0, ErrBorrowBounds
	}

	start := int(offset)

	if len(src) > len(data)-start {
		return 0, ErrBorrowBounds
	}

	return copy(data[start:start+len(src)], src), nil
}

// Fill sets every byte in the allocation to value
func (v MutableView) Fill(value byte) error {
	borrow, record, data, err := v.pool.lockBorrow(
		v.slot,
		v.generation,
		borrowReadWrite,
	)
	if err != nil {
		return err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.Lock()
	defer record.accessMu.Unlock()

	for i := range data {
		data[i] = value
	}

	return nil
}

// WithBytes provides legacy raw-slice access
//
// Deprecated: use WithReadOnly or WithReadWrite
// A retained []byte cannot be invalidated after the callback exits
func (p *Pool) WithBytes(
	handle Handle,
	owner string,
	fn func([]byte) error,
) error {
	if fn == nil {
		return ErrInvalidBorrowCallback
	}

	slot, generation, err := p.beginBorrow(
		handle,
		owner,
		borrowReadWrite,
	)
	if err != nil {
		return err
	}
	defer p.endBorrow(slot, generation)

	borrow, record, data, err := p.lockBorrow(
		slot,
		generation,
		borrowReadWrite,
	)
	if err != nil {
		return err
	}
	defer borrow.mu.RUnlock()

	record.accessMu.Lock()
	defer record.accessMu.Unlock()

	return fn(data)
}
