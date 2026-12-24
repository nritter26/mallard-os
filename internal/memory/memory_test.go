package memory

import (
	"errors"
	"testing"
)

func TestRegisterRegion(t *testing.T) {
	manager := NewManager()

	region := Region{
		Name:      "internal-sram",
		Type:      RegionInternalRAM,
		Total:     512 * 1024,
		Available: 256 * 1024,
	}

	if err := manager.Register(region); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	got, exists := manager.Get("internal-sram")
	if !exists {
		t.Fatal("registered region not found")
	}

	if got != region {
		t.Errorf("Get() = %+v, want %+v", got, region)
	}
}

func TestRegisterDuplicateRegion(t *testing.T) {
	manager := NewManager()

	region := Region{
		Name: "internal-sram",
		Type: RegionInternalRAM,
	}

	if err := manager.Register(region); err != nil {
		t.Fatal(err)
	}

	err := manager.Register(region)
	if !errors.Is(err, ErrDuplicateRegion) {
		t.Errorf("Register() error = %v, want %v", err, ErrDuplicateRegion)
	}
}

func TestRegisterEmptyRegionName(t *testing.T) {
	manager := NewManager()

	err := manager.Register(Region{})
	if !errors.Is(err, ErrEmptyRegionName) {
		t.Errorf("Register() error = %v, want %v", err, ErrEmptyRegionName)
	}
}

func TestListRegions(t *testing.T) {
	manager := NewManager()

	regions := []Region{
		{Name: "internal-sram", Type: RegionInternalRAM},
		{Name: "external-psram", Type: RegionExternalRAM},
		{Name: "flash", Type: RegionFlash},
	}

	for _, region := range regions {
		if err := manager.Register(region); err != nil {
			t.Fatal(err)
		}
	}

	got := manager.List()

	if len(got) != len(regions) {
		t.Fatalf("List() returned %d regions, want %d", len(got), len(regions))
	}

	for i, region := range regions {
		if got[i] != region {
			t.Errorf("List()[%d] = %+v, want %+v", i, got[i], region)
		}
	}
}

func TestRegisterInvalidRegionCapacity(t *testing.T) {
	manager := NewManager()

	err := manager.Register(Region{
		Name:      "invalid-region",
		Type:      RegionInternalRAM,
		Total:     1024,
		Available: 2048,
	})

	if !errors.Is(err, ErrInvalidRegionCapacity) {
		t.Errorf("Register() error = %v, want %v",
			err, ErrInvalidRegionCapacity)
	}
}

func TestRegionAlignment(t *testing.T) {
	region := Region{
		Name:      "internal-sram",
		Type:      RegionInternalRAM,
		Base:      0x1000,
		BaseKnown: true,
		Total:     4096,
		Available: 4096,
		Alignment: 16,
	}

	if err := region.Validate(); err != nil {
		t.Fatalf("expected valid region, got %v", err)
	}

	region.Base = 0x1001

	if !errors.Is(region.Validate(), ErrMisalignedBase) {
		t.Fatal("expected misaligned base error")
	}
}

func TestRegionInvalidAlignment(t *testing.T) {
	region := Region{
		Name:      "invalid-alignment",
		Type:      RegionInternalRAM,
		Total:     1024,
		Available: 1024,
		Alignment: 12,
	}

	if !errors.Is(region.Validate(), ErrInvalidAlignment) {
		t.Fatal("expected invalid alignment error")
	}
}

func TestRegionCapabilities(t *testing.T) {
	region := Region{
		Name: "dma-memory",
		Type: RegionDMA,
		Capabilities: CapabilityCPURead |
			CapabilityCPUWrite |
			CapabilityDMA,
	}

	if !region.HasCapability(CapabilityDMA) {
		t.Fatal("expected DMA capability")
	}

	if region.HasCapability(CapabilityExecute) {
		t.Fatal("unexpected execute capability")
	}
}

func TestRegionReservation(t *testing.T) {
	region := Region{
		Name:      "internal-sram",
		Type:      RegionInternalRAM,
		Total:     1024,
		Available: 512,
		Reserved:  256,
	}

	if err := region.Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}

	if got := region.Used(); got != 256 {
		t.Fatalf("Used() = %d, want 256", got)
	}

	region.Reserved = 768

	if !errors.Is(region.Validate(), ErrInvalidRegionCapacity) {
		t.Fatal("expected invalid capacity error")
	}
}

func TestManagerCount(t *testing.T) {
	manager := NewManager()

	if manager.Count() != 0 {
		t.Fatal("new manager should have zero regions")
	}

	err := manager.Register(Region{
		Name:      "internal-sram",
		Type:      RegionInternalRAM,
		Total:     1024,
		Available: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}

	if manager.Count() != 1 {
		t.Fatal("expected one registered region")
	}
}
