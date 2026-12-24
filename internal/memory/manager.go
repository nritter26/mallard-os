package memory

import (
	"errors"
	"sync"
)

var (
	ErrPoolAlignment            = errors.New("pool alignment does not satisfy region alignment")
	ErrPoolAlreadyClosed        = errors.New("cannot register a closed memory pool")
	ErrDuplicateRegion          = errors.New("memory region already registered")
	ErrDuplicatePool            = errors.New("memory pool already registered")
	ErrEmptyRegionName          = errors.New("memory region name cannot be empty")
	ErrInvalidRegionCapacity    = errors.New("available memory exceeds usable capacity")
	ErrInvalidRegionType        = errors.New("invalid memory region type")
	ErrInvalidRegionReservation = errors.New("reserved memory exceeds total capacity")
	ErrInvalidAlignment         = errors.New("alignment must be a power of two")
	ErrMisalignedBase           = errors.New("region base address does not satisfy alignment")
	ErrRegionAddressOverflow    = errors.New("memory region address overflows address space")
	ErrRegionNotFound           = errors.New("memory region not found")
	ErrPoolRegionMismatch       = errors.New("pool is incompatible with memory region")
	ErrPoolCapacityExceeded     = errors.New("registered pools exceed region capacity")
	ErrPoolInUse                = errors.New("memory pool still has active allocations")
	ErrPoolNotFound             = errors.New("memory pool not found")
	ErrPoolRegistered           = errors.New("memory pool is registerd with a manager")
	ErrPoolNotRegistered        = errors.New("memory pool is not registered with this manager")
)

type Manager struct {
	mu sync.RWMutex

	regions map[string]Region
	order   []string

	pools       map[string]*Pool
	poolRegions map[string]string
	poolOrder   []string

	regionPoolCapacity map[string]uint64
}

func NewManager() *Manager {
	return &Manager{
		regions:            make(map[string]Region),
		pools:              make(map[string]*Pool),
		poolRegions:        make(map[string]string),
		regionPoolCapacity: make(map[string]uint64),
	}
}

// Register validates and registers a memory region
//
// Registration does not allocate memory or access the physical address
func (m *Manager) Register(region Region) error {
	if err := region.Validate(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.regions[region.Name]; exists {
		return ErrDuplicateRegion
	}

	m.regions[region.Name] = region
	m.order = append(m.order, region.Name)

	return nil
}

// Get returns a registered region
func (m *Manager) Get(name string) (Region, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	region, exists := m.regions[name]
	return region, exists
}

// List returns registered regions in registration order
func (m *Manager) List() []Region {
	m.mu.RLock()
	defer m.mu.RUnlock()

	regions := make([]Region, 0, len(m.order))

	for _, name := range m.order {
		regions = append(regions, m.regions[name])
	}

	return regions
}

// Count returns the number of registered regions
func (m *Manager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.regions)
}

// Name identifies this subsystem
func (m *Manager) Name() string {
	return "Mallard Memory Subsystem"
}

func (m *Manager) Init() error {
	return nil
}

func (m *Manager) Stop() error {
	return nil
}

// RegisterPool associates a memory pool with a registered memory region
// Registration only records metadata. It does not map the pool's backing
// memory to the physical address described by the region
func (m *Manager) RegisterPool(regionName string, pool *Pool) error {
	if pool == nil {
		return ErrInvalidPool
	}

	// Lock order: pool -> manager
	// Keep the pool locked until registration is complete
	pool.mu.Lock()
	defer pool.mu.Unlock()

	if pool.closed {
		return ErrPoolAlreadyClosed
	}

	if pool.registered {
		return ErrPoolRegistered
	}

	poolName := pool.name
	poolCapacity := pool.stats.Capacity
	poolAlignment := pool.alignment

	if poolName == "" {
		return ErrInvalidPool
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	region, exists := m.regions[regionName]
	if !exists {
		return ErrRegionNotFound
	}

	if _, exists := m.pools[poolName]; exists {
		return ErrDuplicatePool
	}

	// Flash is not suitable for mutable allocation pools
	if region.Type == RegionFlash {
		return ErrPoolRegionMismatch
	}

	// All allocation pools require CPU read/write access
	if !region.HasCapability(CapabilityCPURead) ||
		!region.HasCapability(CapabilityCPUWrite) {
		return ErrPoolRegionMismatch
	}

	// DMA pools must be backed by DMA-capable regions
	if region.Type == RegionDMA &&
		!region.HasCapability(CapabilityDMA) {
		return ErrPoolRegionMismatch
	}

	if region.Alignment != 0 &&
		poolAlignment < region.Alignment {
		return ErrPoolAlignment
	}

	used := m.regionPoolCapacity[regionName]

	if used > region.Available ||
		poolCapacity > region.Available-used {
		return ErrPoolCapacityExceeded
	}

	m.pools[poolName] = pool
	m.poolRegions[poolName] = regionName
	m.poolOrder = append(m.poolOrder, poolName)
	m.regionPoolCapacity[regionName] = used + poolCapacity

	pool.registered = true

	return nil
}

// GetPool returns a registered pool by name
func (m *Manager) GetPool(name string) (*Pool, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	pool, exists := m.pools[name]
	return pool, exists
}

// ListPools returns registered pools in registration order
func (m *Manager) ListPools() []*Pool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	pools := make([]*Pool, 0, len(m.poolOrder))

	for _, name := range m.poolOrder {
		pools = append(pools, m.pools[name])
	}

	return pools
}

// PoolCount returns the number of registered pools
func (m *Manager) PoolCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.pools)
}

// Allocate allocates a block from a specifically registered pool
// It never falls back to another pool or the Go heap
func (m *Manager) Allocate(poolName string, owner string) (Handle, error) {
	pool, exists := m.GetPool(poolName)
	if !exists {
		return Handle{}, ErrPoolNotFound
	}

	return pool.Allocate(owner)
}

// Release releases a handle through the pool registered with this manager
func (m *Manager) Release(handle Handle, owner string) error {
	if handle.pool == nil {
		return ErrPoolNotRegistered
	}

	poolName := handle.pool.name

	m.mu.RLock()
	pool, exists := m.pools[poolName]
	m.mu.RUnlock()

	if !exists || pool != handle.pool {
		return ErrPoolNotRegistered
	}

	return pool.Release(handle, owner)
}
