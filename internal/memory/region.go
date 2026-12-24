package memory

import "fmt"

// RegionType identifies the physical kind of memory
type RegionType string

const (
	RegionInternalRAM RegionType = "internal_ram"
	RegionExternalRAM RegionType = "external_ram"
	RegionDMA         RegionType = "dma"
	RegionFlash       RegionType = "flash"
)

// Capability describes what a memory region supports
type Capability uint32

const (
	CapabilityCPURead Capability = 1 << iota
	CapabilityCPUWrite
	CapabilityDMA
	CapabilityExecute
	CapabilityCacheable
	CapabilityByteAccess
)

// Region describes a registered physical memory region
//
// Base is a physical address, not a Go pointer
// BaseKnown distinguishes an explicitly supplied address of zero
// from an address that has not yet been discovered
type Region struct {
	Name string
	Type RegionType

	Base      uintptr
	BaseKnown bool

	Total     uint64
	Available uint64
	Reserved  uint64

	Alignment    uintptr
	Capabilities Capability
}

// Validate checks whether the region metadata is internally consistent
func (r Region) Validate() error {
	if r.Name == "" {
		return ErrEmptyRegionName
	}

	switch r.Type {
	case RegionInternalRAM, RegionExternalRAM, RegionDMA, RegionFlash:
	default:
		return ErrInvalidRegionType
	}

	if r.Reserved > r.Total {
		return ErrInvalidRegionReservation
	}

	if r.Available > r.Total-r.Reserved {
		return ErrInvalidRegionCapacity
	}

	if r.Alignment != 0 {
		if r.Alignment&(r.Alignment-1) != 0 {
			return ErrInvalidAlignment
		}

		if r.BaseKnown && r.Base%r.Alignment != 0 {
			return ErrMisalignedBase
		}
	}

	if r.BaseKnown {
		maxAddress := ^uintptr(0)

		if r.Total > uint64(maxAddress-r.Base) {
			return ErrRegionAddressOverflow
		}
	}

	return nil
}

// Usable returns the amount of memory currently available for allocation
func (r Region) Usable() uint64 {
	return r.Available
}

// Used returns the amount of memory not currently available or reserved
func (r Region) Used() uint64 {
	if r.Total < r.Available+r.Reserved {
		return 0
	}

	return r.Total - r.Available - r.Reserved
}

// HasCapability checks whether a region supports a capability
func (r Region) HasCapability(capability Capability) bool {
	return r.Capabilities&capability == capability
}

// String returns a human-readable region description
func (r Region) String() string {
	return fmt.Sprintf(
		"%s (%s): total=%d available=%d reserved=%d",
		r.Name,
		r.Type,
		r.Total,
		r.Available,
		r.Reserved,
	)
}
