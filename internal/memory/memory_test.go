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

func TestOwnershipTrack(t *testing.T) {
	tracker := NewOwnershipTracker()

	handle, err := tracker.Track(
		"internal-sram",
		"kernel",
		1024,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	if handle.ID() == 0 {
		t.Fatal("expected non-zero allocation ID")
	}

	if handle.Owner() != "kernel" {
		t.Fatal("incorrect allocation owner")
	}

	if handle.Size() != 1024 {
		t.Fatal("incorrect allocation size")
	}

	if handle.State() != AllocationActive {
		t.Fatal("allocation should be active")
	}
}

func TestOwnershipWrongOwner(t *testing.T) {
	tracker := NewOwnershipTracker()

	handle, err := tracker.Track(
		"internal-sram",
		"kernel",
		512,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := tracker.Validate(handle, "shell"); !errors.Is(err, ErrWrongOwner) {
		t.Fatalf("expected ErrWrongOwner, got %v", err)
	}
}

func TestOwnershipRelease(t *testing.T) {
	tracker := NewOwnershipTracker()

	handle, err := tracker.Track(
		"internal-sram",
		"kernel",
		512,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := tracker.Release(handle, "kernel"); err != nil {
		t.Fatal(err)
	}

	if handle.State() != AllocationReleased {
		t.Fatal("allocation should be released")
	}

	if err := tracker.Validate(handle, "kernel"); !errors.Is(err, ErrUseAfterRelease) {
		t.Fatalf("expected ErrUseAfterRelease, got %v", err)
	}
}

func TestOwnershipDoubleFree(t *testing.T) {
	tracker := NewOwnershipTracker()

	handle, err := tracker.Track(
		"internal-sram",
		"kernel",
		512,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := tracker.Release(handle, "kernel"); err != nil {
		t.Fatal(err)
	}

	if err := tracker.Release(handle, "kernel"); !errors.Is(err, ErrDoubleFree) {
		t.Fatalf("expected ErrDoubleFree, got %v", err)
	}
}

func TestOwnershipActiveCount(t *testing.T) {
	tracker := NewOwnershipTracker()

	first, err := tracker.Track("internal-sram", "kernel", 128, 16)
	if err != nil {
		t.Fatal(err)
	}

	_, err = tracker.Track("internal-sram", "shell", 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if tracker.ActiveCount() != 2 {
		t.Fatal("expected two active allocations")
	}

	if err := tracker.Release(first, "kernel"); err != nil {
		t.Fatal(err)
	}

	if tracker.ActiveCount() != 1 {
		t.Fatal("expected one active allocation")
	}
}

func TestOwnershipMetadataExhaustion(t *testing.T) {
	tracker := NewOwnershipTracker(1)

	first, err := tracker.Track("internal-sram", "kernel", 128, 16)
	if err != nil {
		t.Fatal(err)
	}

	_, err = tracker.Track("internal-sram", "shell", 128, 16)
	if !errors.Is(err, ErrMetadataExhausted) {
		t.Fatalf("expected ErrMetadataExhausted, got %v", err)
	}

	if err := tracker.Release(first, "kernel"); err != nil {
		t.Fatal(err)
	}

	second, err := tracker.Track("internal-sram", "shell", 128, 16)
	if err != nil {
		t.Fatalf("expected released metadata slot to be reusable: %v", err)
	}

	if first.ID() == second.ID() {
		t.Fatal("reused record must have a new generation")
	}
}
