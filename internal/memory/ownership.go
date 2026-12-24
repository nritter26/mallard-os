package memory

import (
	"errors"
	"sync"
)

var (
	ErrInvalidHandle           = errors.New("invalid allocation handle")
	ErrDoubleFree              = errors.New("allocation already released")
	ErrUseAfterRelease         = errors.New("allocation used after release")
	ErrWrongOwner              = errors.New("allocation owner mismatch")
	ErrInvalidOwner            = errors.New("allocation owner cannot be empty")
	ErrInvalidAllocation       = errors.New("invalid allocation parameters")
	ErrMetadataExhausted       = errors.New("allocation metadata exhausted")
	ErrInvalidMetadataCapacity = errors.New("invalid metadata capacity")
	ErrGenerationExhausted     = errors.New("allocation generation exhausted")
)

type ownershipRecord struct {
	region     string
	owner      string
	size       uintptr
	alignment  uintptr
	generation uint32
	active     bool
	retired    bool
}

type OwnershipTracker struct {
	mu      sync.Mutex
	records []ownershipRecord
}

func NewOwnershipTracker(capacity ...uint32) *OwnershipTracker {
	size := uint32(64)
	if len(capacity) > 0 {
		size = capacity[0]
	}
	if size == 0 {
		size = 1
	}

	return &OwnershipTracker{
		records: make([]ownershipRecord, size),
	}
}

func (t *OwnershipTracker) Track(
	region string,
	owner string,
	size uintptr,
	alignment uintptr,
) (Handle, error) {
	if region == "" || size == 0 {
		return Handle{}, ErrInvalidAllocation
	}
	if owner == "" {
		return Handle{}, ErrInvalidOwner
	}
	if alignment == 0 || alignment&(alignment-1) != 0 {
		return Handle{}, ErrInvalidAlignment
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	for i := range t.records {
		record := &t.records[i]

		if record.active || record.retired {
			continue
		}

		if record.generation == ^uint32(0) {
			record.retired = true
			continue
		}

		record.generation++
		if record.generation == 0 {
			record.retired = true
			continue
		}

		record.region = region
		record.owner = owner
		record.size = size
		record.alignment = alignment
		record.active = true

		return Handle{
			tracker:    t,
			slot:       uint32(i),
			generation: record.generation,
		}, nil
	}

	return Handle{}, ErrMetadataExhausted
}

func (t *OwnershipTracker) Validate(handle Handle, owner string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	record, err := t.getRecord(handle)
	if err != nil {
		return err
	}

	if !record.active {
		return ErrUseAfterRelease
	}
	if record.owner != owner {
		return ErrWrongOwner
	}

	return nil
}

func (t *OwnershipTracker) Release(handle Handle, owner string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	record, err := t.getRecord(handle)
	if err != nil {
		return err
	}

	if !record.active {
		return ErrDoubleFree
	}
	if record.owner != owner {
		return ErrWrongOwner
	}

	record.active = false
	record.owner = ""
	record.region = ""
	record.size = 0
	record.alignment = 0

	return nil
}

func (t *OwnershipTracker) getRecord(handle Handle) (*ownershipRecord, error) {
	if handle.tracker != t || handle.generation == 0 {
		return nil, ErrInvalidHandle
	}
	if int(handle.slot) >= len(t.records) {
		return nil, ErrInvalidHandle
	}

	record := &t.records[handle.slot]
	if record.generation != handle.generation {
		return nil, ErrUseAfterRelease
	}

	return record, nil
}

func (t *OwnershipTracker) ActiveCount() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()

	var count uint64
	for i := range t.records {
		if t.records[i].active {
			count++
		}
	}
	return count
}
