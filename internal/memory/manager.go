package memory

import (
	"errors"
	"sync"
)

var (
	ErrEmptyRegionName          = errors.New("memory region name cannot be empty")
	ErrDuplicateRegion          = errors.New("memory region already registered")
	ErrInvalidRegionCapacity    = errors.New("available memory exceeds usable capacity")
	ErrInvalidRegionType        = errors.New("invalid memory region type")
	ErrInvalidRegionReservation = errors.New("reserved memory exceeds total capacity")
	ErrInvalidAlignment         = errors.New("alignment must be a power of two")
	ErrMisalignedBase           = errors.New("region base address does not satisfy alignment")
	ErrRegionAddressOverflow    = errors.New("memory region address overflows address space")
	ErrPoolInUse                = errors.New("memory pool still has active allocations")
)

type Manager struct {
	mu      sync.RWMutex
	regions map[string]Region
	order   []string
}

func NewManager() *Manager {
	return &Manager{
		regions: make(map[string]Region),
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
