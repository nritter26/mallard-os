package memory

// AllocationEventType identifies an event in the allocation history
type AllocationEventType uint8

const (
	EventAllocation AllocationEventType = iota
	EventRelease
	EventAllocationFailure
	EventCorruption
	EventQuarantine
	EventMetadataExhausted
)

// AllocationFailureReason identifies why an allocation failed
type AllocationFailureReason uint8

const (
	FailureNone AllocationFailureReason = iota
	FailurePoolEmpty
	FailurePoolQuarantined
	FailureMemoryCorruption
	FailureMetadataExhausted
	FailurePoolClosed
	FailureInvalidOwner
)

// AllocationEvent describes a memory allocation lifecycle event
type AllocationEvent struct {
	Sequence   uint64
	Type       AllocationEventType
	Owner      string
	Block      uint32
	HasBlock   bool
	Generation uint32
	Failure    AllocationFailureReason
}

// recordEvent appends an event to the fixed-capacity history
// The caller must already hold p.mu
func (p *Pool) recordEvent(event AllocationEvent) {
	if len(p.history) == 0 {
		return
	}

	// Never allow the sequence number to wrap.
	if p.historySequence == ^uint64(0) {
		return
	}

	p.historySequence++
	event.Sequence = p.historySequence

	p.history[p.historyNext] = event

	p.historyNext++
	if p.historyNext == uint32(len(p.history)) {
		p.historyNext = 0
	}

	if p.stats.HistoryCount < uint64(len(p.history)) {
		p.stats.HistoryCount++
	} else {
		p.stats.HistoryDropped++
	}
}

// SnapshotHistory copies retained events into dst in chronological order
// It returns the number copied and the total number retained
func (p *Pool) SnapshotHistory(
	dst []AllocationEvent,
) (written int, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	total = int(p.stats.HistoryCount)

	if total == 0 || len(dst) == 0 {
		return 0, total
	}

	start := p.historyNext - uint32(total)
	capacity := uint32(len(p.history))

	if p.historyNext < uint32(total) {
		start += capacity
	}

	for i := 0; i < total && written < len(dst); i++ {
		index := (start + uint32(i)) % capacity
		dst[written] = p.history[index]
		written++
	}

	return written, total
}
