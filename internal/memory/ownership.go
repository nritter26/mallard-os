package memory

import (
	"errors"
	"sync"
)

var (
	ErrInvalidHandle     = errors.New("invalid allocation handle")
	ErrDoubleFree        = errors.New("allocation already released")
	ErrUseAfterRelease   = errors.New("allocation used after release")
	ErrWrongOwner        = errors.New("allocation owner mismatch")
	ErrInvalidOwner      = errors.New("allocation owner cannot be empty")
	ErrInvalidAllocation = errors.New("invalid allocation parameters")
)

type OwnershipTracker struct {
	mu      sync.RWMutex
	nextID  uint64
	records map[uint64]*Handle
}

func NewOwnershipTracker() *OwnershipTracker {
	return &OwnershipTracker{
		records: make(map[uint64]*Handle),
	}
}

// Track registers a new allocation record
//
// This method records ownership metadata only, it does not allocate
// physical memory or reserve region capacity
func (t *OwnershipTracker) Track(
	region string,
	owner string,
	size uintptr,
	alignment uintptr,
) (*Handle, error) {
	if region == "" || size == 0 {
		return nil, ErrInvalidAllocation
	}

	if owner == "" {
		return nil, ErrInvalidOwner
	}

	if alignment == 0 || alignment&(alignment-1) != 0 {
		return nil, ErrInvalidAlignment
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.nextID++

	handle := &Handle{
		id:        t.nextID,
		region:    region,
		owner:     owner,
		size:      size,
		alignment: alignment,
		state:     AllocationActive,
	}

	t.records[handle.id] = handle

	return handle, nil
}

// Validate verifies that a handle is active and belongs to the caller
func (t *OwnershipTracker) Validate(
	handle *Handle,
	owner string,
) error {
	if handle == nil || handle.id == 0 {
		return ErrInvalidHandle
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	record, exists := t.records[handle.id]
	if !exists {
		return ErrInvalidHandle
	}

	if record.state == AllocationReleased {
		return ErrUseAfterRelease
	}

	if record.owner != owner {
		return ErrWrongOwner
	}

	return nil
}

// Release marks an allocation as released
//
// Physical memory reclamation will be connected through the allocator
// backend in MSM-03
func (t *OwnershipTracker) Release(
	handle *Handle,
	owner string,
) error {
	if handle == nil || handle.id == 0 {
		return ErrInvalidHandle
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	record, exists := t.records[handle.id]
	if !exists {
		return ErrInvalidHandle
	}

	if record.state == AllocationReleased {
		return ErrDoubleFree
	}

	if record.owner != owner {
		return ErrWrongOwner
	}

	record.state = AllocationReleased
	return nil
}

// ActiveCount returns the number of active allocation records
func (t *OwnershipTracker) ActiveCount() uint64 {
	t.mu.RLock()
	defer t.mu.RUnlock()

	var count uint64

	for _, record := range t.records {
		if record.state == AllocationActive {
			count++
		}
	}

	return count
}
