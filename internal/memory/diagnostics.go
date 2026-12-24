package memory

// AllocationInfo describes an active allocation at the time of a snapshot
type AllocationInfo struct {
	Handle     Handle
	Owner      string
	Block      uint32
	Size       uint64
	Generation uint32
}

// MemorySnapshot contains aggregate memory subsystem statistics.
type MemorySnapshot struct {
	RegionCount uint64
	PoolCount   uint64

	TotalCapacity     uint64
	AvailableCapacity uint64
	PoolCapacity      uint64
	PoolUsed          uint64

	AllocationCount    uint64
	ActiveBorrows      uint64
	AllocationFailures uint64
	CorruptionEvents   uint64
	QuarantinedBlocks  uint64
}

type RegionSnapshot struct {
	Name         string
	Type         RegionType
	Total        uint64
	Available    uint64
	Reserved     uint64
	PoolCapacity uint64
}

type PoolSnapshot struct {
	Name   string
	Region string
	Stats  PoolStats
}

func addSaturating(a, b uint64) uint64 {
	if ^uint64(0)-a < b {
		return ^uint64(0)
	}

	return a + b
}

func multiplySaturating(a, b uint64) uint64 {
	if a != 0 && b > ^uint64(0)/a {
		return ^uint64(0)
	}

	return a * b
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

// SnapshotRegions copies registered region information into dst
// Regions are returned in registration order
// written is the number of entries copied; total is the total count
func (m *Manager) SnapshotRegions(
	dst []RegionSnapshot,
) (written int, total int) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	total = len(m.order)
	written = len(dst)

	if written > total {
		written = total
	}

	for i := 0; i < written; i++ {
		name := m.order[i]
		region := m.regions[name]

		dst[i] = RegionSnapshot{
			Name:         region.Name,
			Type:         region.Type,
			Total:        region.Total,
			Available:    region.Available,
			Reserved:     region.Reserved,
			PoolCapacity: m.regionPoolCapacity[name],
		}
	}

	return written, total
}

// SnapshotPools copies registered pool information into dst
// Pools are returned in registration order
// written is the number of entries copied; total is the total count
func (m *Manager) SnapshotPools(
	dst []PoolSnapshot,
) (written int, total int) {
	m.mu.RLock()
	total = len(m.poolOrder)
	m.mu.RUnlock()

	written = len(dst)
	if written > total {
		written = total
	}

	for i := 0; i < written; i++ {
		m.mu.RLock()

		name := m.poolOrder[i]
		pool := m.pools[name]
		region := m.poolRegions[name]

		m.mu.RUnlock()

		dst[i] = PoolSnapshot{
			Name:   name,
			Region: region,
			Stats:  pool.Stats(),
		}
	}

	return written, total
}

// Snapshot returns aggregate statistics for all registered regions
// and pools. It does not allocate memory
//
// Each pool's statistics are captured independently, so concurrent
// allocations may cause values to reflect slightly different moments
func (m *Manager) Snapshot() MemorySnapshot {
	var snapshot MemorySnapshot

	m.mu.RLock()

	snapshot.RegionCount = uint64(len(m.order))
	snapshot.PoolCount = uint64(len(m.poolOrder))

	for _, name := range m.order {
		region := m.regions[name]

		snapshot.TotalCapacity = addSaturating(
			snapshot.TotalCapacity,
			region.Total,
		)

		snapshot.AvailableCapacity = addSaturating(
			snapshot.AvailableCapacity,
			region.Available,
		)
	}

	poolCount := len(m.poolOrder)

	m.mu.RUnlock()

	for i := 0; i < poolCount; i++ {
		m.mu.RLock()

		name := m.poolOrder[i]
		pool := m.pools[name]

		m.mu.RUnlock()

		stats := pool.Stats()

		snapshot.PoolCapacity = addSaturating(
			snapshot.PoolCapacity,
			stats.Capacity,
		)

		used := multiplySaturating(stats.UsedBlocks, stats.BlockSize)

		snapshot.PoolUsed = addSaturating(
			snapshot.PoolUsed,
			used,
		)

		snapshot.AllocationCount = addSaturating(
			snapshot.AllocationCount,
			stats.UsedBlocks,
		)

		snapshot.ActiveBorrows = addSaturating(
			snapshot.ActiveBorrows,
			stats.ActiveBorrows,
		)

		snapshot.AllocationFailures = addSaturating(
			snapshot.AllocationFailures,
			stats.Failures,
		)

		snapshot.CorruptionEvents = addSaturating(
			snapshot.CorruptionEvents,
			stats.CorruptionEvents,
		)

		snapshot.QuarantinedBlocks = addSaturating(
			snapshot.QuarantinedBlocks,
			stats.QuarantinedBlocks,
		)
	}

	return snapshot
}
