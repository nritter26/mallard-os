package memory

type AllocationState uint8

const (
	AllocationActive AllocationState = iota
	AllocationReleased
)

// Handle is an opaque, value-based reference to an allocation.
type Handle struct {
	pool       *Pool
	tracker    *OwnershipTracker
	slot       uint32
	generation uint32
}

func (h Handle) ID() uint64 {
	if h.pool == nil && h.tracker == nil {
		return 0
	}
	return uint64(h.generation)<<32 | uint64(h.slot+1)
}

func (h Handle) State() AllocationState {
	if h.pool != nil {
		h.pool.mu.Lock()
		defer h.pool.mu.Unlock()

		if int(h.slot) >= len(h.pool.records) {
			return AllocationReleased
		}

		record := &h.pool.records[h.slot]
		if !record.active || record.generation != h.generation {
			return AllocationReleased
		}
		return AllocationActive
	}

	if h.tracker != nil {
		h.tracker.mu.Lock()
		defer h.tracker.mu.Unlock()

		if int(h.slot) >= len(h.tracker.records) {
			return AllocationReleased
		}

		record := &h.tracker.records[h.slot]
		if !record.active || record.generation != h.generation {
			return AllocationReleased
		}
		return AllocationActive
	}

	return AllocationReleased
}

func (h Handle) Region() string {
	if h.pool != nil {
		return h.pool.name
	}

	if h.tracker != nil {
		h.tracker.mu.Lock()
		defer h.tracker.mu.Unlock()

		if int(h.slot) < len(h.tracker.records) {
			return h.tracker.records[h.slot].region
		}
	}

	return ""
}

func (h Handle) Owner() string {
	if h.pool != nil {
		h.pool.mu.Lock()
		defer h.pool.mu.Unlock()

		if int(h.slot) < len(h.pool.records) {
			record := &h.pool.records[h.slot]
			if record.generation == h.generation && record.active {
				return record.owner
			}
		}
	}

	if h.tracker != nil {
		h.tracker.mu.Lock()
		defer h.tracker.mu.Unlock()

		if int(h.slot) < len(h.tracker.records) {
			record := &h.tracker.records[h.slot]
			if record.generation == h.generation && record.active {
				return record.owner
			}
		}
	}

	return ""
}

func (h Handle) Size() uintptr {
	if h.pool != nil {
		return h.pool.blockSize
	}

	if h.tracker != nil {
		h.tracker.mu.Lock()
		defer h.tracker.mu.Unlock()

		if int(h.slot) < len(h.tracker.records) {
			return h.tracker.records[h.slot].size
		}
	}

	return 0
}

func (h Handle) Alignment() uintptr {
	if h.pool != nil {
		return h.pool.alignment
	}

	if h.tracker != nil {
		h.tracker.mu.Lock()
		defer h.tracker.mu.Unlock()

		if int(h.slot) < len(h.tracker.records) {
			return h.tracker.records[h.slot].alignment
		}
	}

	return 0
}
