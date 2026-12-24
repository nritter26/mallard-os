package memory

// AllocationState describes the lifecycle of an allocation no eligibilities yaaa
type AllocationState uint8

const (
	AllocationActive AllocationState = iota
	AllocationReleased
)

// Handle is an opaque reference to an allocation
//
// Its fields are intentionally private so consumers cannot modify
// allocation identity or ownership
type Handle struct {
	id        uint64
	region    string
	owner     string
	size      uintptr
	alignment uintptr
	state     AllocationState
}

// ID returns the unique allocation identifier
func (h *Handle) ID() uint64 {
	if h == nil {
		return 0
	}
	return h.id
}

// Region returns the name of the owning memory region
func (h *Handle) Region() string {
	if h == nil {
		return ""
	}
	return h.region
}

// Owner returns the allocation owner
func (h *Handle) Owner() string {
	if h == nil {
		return ""
	}
	return h.owner
}

// Size returns the allocation size
func (h *Handle) Size() uintptr {
	if h == nil {
		return 0
	}
	return h.size
}

// Alignment returns the requested alignment
func (h *Handle) Alignment() uintptr {
	if h == nil {
		return 0
	}
	return h.alignment
}

// State returns the allocation lifecycle state
func (h *Handle) State() AllocationState {
	if h == nil {
		return AllocationReleased
	}
	return h.state
}
