package memory

// AllocationInfo describes an active allocation at the time of a snapshot
type AllocationInfo struct {
	Handle     Handle
	Owner      string
	Block      uint32
	Size       uint64
	Generation uint32
}

// SnapshotAllocations copies active allocation information into dst
//
// The caller owns dst. No memory is allocated internally
// written is the number of entries copied
// total is the total number of active allocations
func (p *Pool) SnapshotAllocations(
	dst []AllocationInfo,
) (written int, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for i := range p.records {
		record := &p.records[i]

		if !record.active {
			continue
		}

		if written < len(dst) {
			dst[written] = AllocationInfo{
				Handle: Handle{
					pool:       p,
					slot:       uint32(i),
					generation: record.generation,
				},
				Owner:      record.owner,
				Block:      record.block,
				Size:       uint64(p.blockSize),
				Generation: record.generation,
			}

			written++
		}

		total++
	}

	return written, total
}
