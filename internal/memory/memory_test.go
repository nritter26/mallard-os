package memory

import (
	"errors"
	"testing"
	"unsafe"
	"fmt"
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

func TestRegisterPool(t *testing.T) {
	manager := NewManager()

	region := Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Alignment:    16,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}

	if err := manager.Register(region); err != nil {
		t.Fatal(err)
	}

	backing := make([]byte, 2048)
	pool, err := NewPool("kernel", backing, 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); err != nil {
		t.Fatalf("RegisterPool() error = %v", err)
	}

	got, exists := manager.GetPool("kernel")
	if !exists || got != pool {
		t.Fatal("registered pool not found")
	}

	if manager.PoolCount() != 1 {
		t.Fatalf("PoolCount() = %d, want 1", manager.PoolCount())
	}

	if len(manager.ListPools()) != 1 {
		t.Fatal("ListPools() should return one pool")
	}
}

func TestRegisterPoolCapacityExceeded(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    1024,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("kernel", make([]byte, 2048), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); !errors.Is(err, ErrPoolCapacityExceeded) {
		t.Fatalf("got %v, want ErrPoolCapacityExceeded", err)
	}
}

func TestRegisterPoolDuplicate(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		pool, err := NewPool("kernel", make([]byte, 1024), 256, 16)
		if err != nil {
			t.Fatal(err)
		}

		err = manager.RegisterPool("internal-sram", pool)
		if i == 0 && err != nil {
			t.Fatal(err)
		}
		if i == 1 && !errors.Is(err, ErrDuplicatePool) {
			t.Fatalf("got %v, want ErrDuplicatePool", err)
		}
	}
}

func TestRegisterPoolClosed(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("kernel", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); !errors.Is(err, ErrPoolAlreadyClosed) {
		t.Fatalf("got %v, want ErrPoolAlreadyClosed", err)
	}
}

func TestRegisterPoolMissingRegion(t *testing.T) {
	manager := NewManager()

	pool, err := NewPool("kernel", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("missing", pool); !errors.Is(err, ErrRegionNotFound) {
		t.Fatalf("got %v, want ErrRegionNotFound", err)
	}
}

func TestRegisterPoolAlignment(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Alignment:    32,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("kernel", make([]byte, 1024), 16, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); !errors.Is(err, ErrPoolAlignment) {
		t.Fatalf("got %v, want ErrPoolAlignment", err)
	}
}

func TestRegisteredPoolCannotClose(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("kernel", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); err != nil {
		t.Fatal(err)
	}

	if err := pool.Close(); !errors.Is(err, ErrPoolRegistered) {
		t.Fatalf("Close() = %v, want ErrPoolRegistered", err)
	}
}

func TestPoolCannotRegisterWithMultipleManagers(t *testing.T) {
	first := NewManager()
	second := NewManager()

	for _, manager := range []*Manager{first, second} {
		if err := manager.Register(Region{
			Name:         "internal-sram",
			Type:         RegionInternalRAM,
			Total:        4096,
			Available:    4096,
			Capabilities: CapabilityCPURead | CapabilityCPUWrite,
		}); err != nil {
			t.Fatal(err)
		}
	}

	pool, err := NewPool("kernel", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := first.RegisterPool("internal-sram", pool); err != nil {
		t.Fatal(err)
	}

	if err := second.RegisterPool("internal-sram", pool); !errors.Is(err, ErrPoolRegistered) {
		t.Fatalf("RegisterPool() = %v, want ErrPoolRegistered", err)
	}
}

func TestPoolCannotRegisterTwice(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("kernel", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); !errors.Is(err, ErrPoolRegistered) {
		t.Fatalf("RegisterPool() = %v, want ErrPoolRegistered", err)
	}
}

func TestRegisterMultiplePoolsCapacityAccounting(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    2048,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"kernel", "shell"} {
		pool, err := NewPool(name, make([]byte, 1024), 256, 16)
		if err != nil {
			t.Fatal(err)
		}

		if err := manager.RegisterPool("internal-sram", pool); err != nil {
			t.Fatalf("registering %s: %v", name, err)
		}
	}

	if manager.PoolCount() != 2 {
		t.Fatalf("PoolCount() = %d, want 2", manager.PoolCount())
	}
}

func TestRegisterPoolAggregateCapacityExceeded(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    2048,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	for i, name := range []string{"kernel", "shell", "application"} {
		pool, err := NewPool(name, make([]byte, 1024), 256, 16)
		if err != nil {
			t.Fatal(err)
		}

		err = manager.RegisterPool("internal-sram", pool)

		if i < 2 && err != nil {
			t.Fatalf("registration %d unexpectedly failed: %v", i, err)
		}

		if i == 2 && !errors.Is(err, ErrPoolCapacityExceeded) {
			t.Fatalf("got %v, want ErrPoolCapacityExceeded", err)
		}
	}
}

func TestRegisterPoolRejectsFlash(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:      "flash",
		Type:      RegionFlash,
		Total:     4096,
		Available: 4096,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("flash-pool", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("flash", pool); !errors.Is(err, ErrPoolRegionMismatch) {
		t.Fatalf("got %v, want ErrPoolRegionMismatch", err)
	}
}

func TestRegisterPoolRequiresDMACapability(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "dma-memory",
		Type:         RegionDMA,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("dma-pool", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("dma-memory", pool); !errors.Is(err, ErrPoolRegionMismatch) {
		t.Fatalf("got %v, want ErrPoolRegionMismatch", err)
	}
}

func TestRegisterPoolAcceptsDMARegion(t *testing.T) {
	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "dma-memory",
		Type:         RegionDMA,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite | CapabilityDMA,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool("dma-pool", make([]byte, 1024), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("dma-memory", pool); err != nil {
		t.Fatalf("RegisterPool() error = %v", err)
	}
}

func TestRegisterNilPool(t *testing.T) {
	manager := NewManager()

	if err := manager.RegisterPool("internal-sram", nil); !errors.Is(err, ErrInvalidPool) {
		t.Fatalf("got %v, want ErrInvalidPool", err)
	}
}

func newRoutingTestManager(t *testing.T, poolName string, blocks int) *Manager {
	t.Helper()

	manager := NewManager()

	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool(
		poolName,
		make([]byte, blocks*256),
			     256,
		      16,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", pool); err != nil {
		t.Fatal(err)
	}

	return manager
}

func TestManagerAllocate(t *testing.T) {
	manager := newRoutingTestManager(t, "kernel", 2)

	handle, err := manager.Allocate("kernel", "kernel")
	if err != nil {
		t.Fatalf("Allocate() error = %v", err)
	}

	if handle.State() != AllocationActive {
		t.Fatal("allocation should be active")
	}

	if handle.Owner() != "kernel" {
		t.Fatalf("Owner() = %q, want kernel", handle.Owner())
	}
}

func TestManagerAllocateUnknownPool(t *testing.T) {
	manager := NewManager()

	_, err := manager.Allocate("missing", "kernel")
	if !errors.Is(err, ErrPoolNotFound) {
		t.Fatalf("Allocate() = %v, want ErrPoolNotFound", err)
	}
}

func TestManagerRelease(t *testing.T) {
	manager := newRoutingTestManager(t, "kernel", 2)

	handle, err := manager.Allocate("kernel", "kernel")
	if err != nil {
		t.Fatal(err)
	}

	if err := manager.Release(handle, "kernel"); err != nil {
		t.Fatalf("Release() error = %v", err)
	}

	if handle.State() != AllocationReleased {
		t.Fatal("allocation should be released")
	}
}

func TestManagerReleaseWrongOwner(t *testing.T) {
	manager := newRoutingTestManager(t, "kernel", 2)

	handle, err := manager.Allocate("kernel", "kernel")
	if err != nil {
		t.Fatal(err)
	}

	err = manager.Release(handle, "shell")
	if !errors.Is(err, ErrWrongOwner) {
		t.Fatalf("Release() = %v, want ErrWrongOwner", err)
	}

	// The original owner must still be able to release it
	if err := manager.Release(handle, "kernel"); err != nil {
		t.Fatalf("owner could not release allocation: %v", err)
	}
}

func TestManagerRejectsForeignPoolHandle(t *testing.T) {
	first := newRoutingTestManager(t, "kernel", 2)
	second := newRoutingTestManager(t, "kernel", 2)

	handle, err := first.Allocate("kernel", "kernel")
	if err != nil {
		t.Fatal(err)
	}

	err = second.Release(handle, "kernel")
	if !errors.Is(err, ErrPoolNotRegistered) {
		t.Fatalf("Release() = %v, want ErrPoolNotRegistered", err)
	}

	// The owning manager must still be able to release it
	if err := first.Release(handle, "kernel"); err != nil {
		t.Fatal(err)
	}
}

func TestManagerAllocatePoolExhaustion(t *testing.T) {
	manager := newRoutingTestManager(t, "kernel", 1)

	_, err := manager.Allocate("kernel", "kernel")
	if err != nil {
		t.Fatal(err)
	}

	_, err = manager.Allocate("kernel", "kernel")
	if !errors.Is(err, ErrPoolEmpty) {
		t.Fatalf("Allocate() = %v, want ErrPoolEmpty", err)
	}
}

func TestManagerAllocationLifecycleIntegration(t *testing.T) {
	manager := newRoutingTestManager(t, "kernel", 2)

	// 1. Allocate through the manager.
	handle, err := manager.Allocate("kernel", "kernel")
	if err != nil {
		t.Fatalf("Manager.Allocate() error = %v", err)
	}

	if handle.State() != AllocationActive {
		t.Fatal("allocation should be active")
	}

	// 2. Retrieve the registered pool.
	pool, ok := manager.GetPool("kernel")
	if !ok {
		t.Fatal("registered pool not found")
	}

	// 3. Borrow memory and write data.
	err = pool.WithReadWrite(handle, "kernel", func(view MutableView) error {
		if err := view.WriteAt(0, 0x42); err != nil {
			return err
		}

		if err := view.WriteAt(1, 0x4D); err != nil {
			return err
		}

		value, err := view.ReadAt(0)
		if err != nil {
			return err
		}

		if value != 0x42 {
			t.Fatalf("ReadAt(0) = %#x, want %#x", value, 0x42)
		}

		value, err = view.ReadAt(1)
		if err != nil {
			return err
		}

		if value != 0x4D {
			t.Fatalf("ReadAt(1) = %#x, want %#x", value, 0x4D)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithReadWrite() error = %v", err)
	}

	// 4. Verify the borrow was automatically released.
	stats := pool.Stats()

	if stats.ActiveBorrows != 0 {
		t.Fatalf("ActiveBorrows = %d, want 0", stats.ActiveBorrows)
	}

	if stats.UsedBlocks != 1 {
		t.Fatalf("UsedBlocks = %d, want 1", stats.UsedBlocks)
	}

	// 5. Verify unified diagnostics while allocated.
	snapshot := manager.Snapshot()

	if snapshot.AllocationCount != 1 {
		t.Fatalf("AllocationCount = %d, want 1", snapshot.AllocationCount)
	}

	if snapshot.ActiveBorrows != 0 {
		t.Fatalf("ActiveBorrows = %d, want 0", snapshot.ActiveBorrows)
	}

	if snapshot.PoolUsed != 256 {
		t.Fatalf("PoolUsed = %d, want 256", snapshot.PoolUsed)
	}

	// 6. Release through the manager.
	if err := manager.Release(handle, "kernel"); err != nil {
		t.Fatalf("Manager.Release() error = %v", err)
	}

	if handle.State() != AllocationReleased {
		t.Fatal("allocation should be released")
	}

	// 7. Verify final diagnostics.
	snapshot = manager.Snapshot()

	if snapshot.AllocationCount != 0 {
		t.Fatalf("AllocationCount = %d, want 0", snapshot.AllocationCount)
	}

	if snapshot.ActiveBorrows != 0 {
		t.Fatalf("ActiveBorrows = %d, want 0", snapshot.ActiveBorrows)
	}

	if snapshot.PoolUsed != 0 {
		t.Fatalf("PoolUsed = %d, want 0", snapshot.PoolUsed)
	}

	if snapshot.PoolCapacity != 512 {
		t.Fatalf("PoolCapacity = %d, want 512", snapshot.PoolCapacity)
	}
}

func TestManagerPoolIsolationIntegration(t *testing.T) {
	manager := NewManager()

	// Register the shared memory region.
	if err := manager.Register(Region{
		Name:         "internal-sram",
		Type:         RegionInternalRAM,
		Total:        4096,
		Available:    4096,
		Capabilities: CapabilityCPURead | CapabilityCPUWrite,
	}); err != nil {
		t.Fatal(err)
	}

	// Create two independent pools.
	kernelPool, err := NewPool(
		"kernel",
		make([]byte, 256),
				   256,
			    16,
	)
	if err != nil {
		t.Fatal(err)
	}

	shellPool, err := NewPool(
		"shell",
		make([]byte, 256),
				  256,
			   16,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Register both pools in the same region.
	if err := manager.RegisterPool("internal-sram", kernelPool); err != nil {
		t.Fatal(err)
	}

	if err := manager.RegisterPool("internal-sram", shellPool); err != nil {
		t.Fatal(err)
	}

	// Allocate from the kernel pool.
	kernelHandle, err := manager.Allocate("kernel", "kernel")
	if err != nil {
		t.Fatalf("kernel allocation failed: %v", err)
	}

	// Kernel pool should now be exhausted.
	if _, err := manager.Allocate("kernel", "kernel"); !errors.Is(err, ErrPoolEmpty) {
		t.Fatalf("second kernel allocation = %v, want ErrPoolEmpty", err)
	}

	// Shell pool must remain independently available.
	shellHandle, err := manager.Allocate("shell", "shell")
	if err != nil {
		t.Fatalf("shell allocation failed: %v", err)
	}

	// A handle from kernel must not be releasable through shell.
	if err := shellPool.Release(kernelHandle, "kernel"); err == nil {
		t.Fatal("shell pool accepted a foreign allocation handle")
	}

	// Failed cross-pool release must not affect kernel ownership.
	if kernelHandle.State() != AllocationActive {
		t.Fatal("kernel allocation was unexpectedly released")
	}

	// Verify independent pool statistics.
	kernelStats := kernelPool.Stats()
	shellStats := shellPool.Stats()

	if kernelStats.UsedBlocks != 1 || kernelStats.FreeBlocks != 0 {
		t.Fatalf("unexpected kernel stats: %+v", kernelStats)
	}

	if shellStats.UsedBlocks != 1 || shellStats.FreeBlocks != 0 {
		t.Fatalf("unexpected shell stats: %+v", shellStats)
	}

	// Release kernel allocation.
	if err := manager.Release(kernelHandle, "kernel"); err != nil {
		t.Fatalf("kernel release failed: %v", err)
	}

	// Shell allocation must remain active.
	if shellHandle.State() != AllocationActive {
		t.Fatal("releasing kernel allocation affected shell allocation")
	}

	// Kernel capacity should be available again.
	if _, err := manager.Allocate("kernel", "kernel"); err != nil {
		t.Fatalf("kernel pool did not recover capacity: %v", err)
	}

	// Verify aggregate diagnostics.
	snapshot := manager.Snapshot()

	if snapshot.PoolCount != 2 {
		t.Fatalf("PoolCount = %d, want 2", snapshot.PoolCount)
	}

	if snapshot.AllocationCount != 2 {
		t.Fatalf("AllocationCount = %d, want 2", snapshot.AllocationCount)
	}

	if snapshot.PoolCapacity != 512 {
		t.Fatalf("PoolCapacity = %d, want 512", snapshot.PoolCapacity)
	}

	if snapshot.PoolUsed != 512 {
		t.Fatalf("PoolUsed = %d, want 512", snapshot.PoolUsed)
	}
}

func TestManagerAllocationAlignmentIntegration(t *testing.T) {
	alignments := []uintptr{16, 32, 64, 128}

	for _, alignment := range alignments {
		t.Run(fmt.Sprintf("alignment-%d", alignment), func(t *testing.T) {
			manager := NewManager()

			if err := manager.Register(Region{
				Name:         "internal-sram",
				Type:         RegionInternalRAM,
				Total:        8192,
				Available:    8192,
				Alignment:    alignment,
				Capabilities: CapabilityCPURead | CapabilityCPUWrite,
			}); err != nil {
				t.Fatal(err)
			}

			// Deliberately offset the backing slice to test alignment adjustment.
			backing := make([]byte, 2048+1)
			backing = backing[1:]

			pool, err := NewPool(
				fmt.Sprintf("pool-%d", alignment),
					     backing,
			256,
			alignment,
			)
			if err != nil {
				t.Fatal(err)
			}

			if err := manager.RegisterPool("internal-sram", pool); err != nil {
				t.Fatal(err)
			}

			const allocations = 4

			for i := 0; i < allocations; i++ {
				handle, err := manager.Allocate(pool.name, "alignment-test")
				if err != nil {
					t.Fatalf("allocation %d failed: %v", i, err)
				}

				pool.mu.Lock()
				record, err := pool.getRecord(handle)
				if err != nil {
					pool.mu.Unlock()
					t.Fatalf("getRecord() failed: %v", err)
				}

				address := uintptr(unsafe.Pointer(&pool.backing[0])) +
				pool.offset +
				uintptr(record.block)*pool.blockSize

				pool.mu.Unlock()

				if address%alignment != 0 {
					t.Fatalf(
						"allocation %d address %#x is not aligned to %d",
	      i,
	      address,
	      alignment,
					)
				}

				if err := manager.Release(handle, "alignment-test"); err != nil {
					t.Fatalf("release %d failed: %v", i, err)
				}
			}
		})
	}
}
