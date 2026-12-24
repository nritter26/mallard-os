package memory

import (
	"errors"
	"testing"
)

func TestPoolCreate(t *testing.T) {
	backing := make([]byte, 4096)

	pool, err := NewPool(
		"test-sram",
		backing,
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	stats := pool.Stats()

	if stats.TotalBlocks == 0 {
		t.Fatal("expected available blocks")
	}

	if stats.BlockSize != 256 {
		t.Fatalf("unexpected block size: %d", stats.BlockSize)
	}
}

func TestPoolAllocateAndRelease(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	handle, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	if handle.State() != AllocationActive {
		t.Fatal("expected active allocation")
	}

	if pool.Stats().UsedBlocks != 1 {
		t.Fatal("expected one used block")
	}

	if err := pool.Release(handle, "kernel"); err != nil {
		t.Fatal(err)
	}

	if handle.State() != AllocationReleased {
		t.Fatal("expected released allocation")
	}

	stats := pool.Stats()

	if stats.UsedBlocks != 0 {
		t.Fatal("expected zero used blocks")
	}

	if stats.FreeBlocks != stats.TotalBlocks {
		t.Fatal("expected all blocks to be free")
	}
}

func TestPoolExhaustion(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 512),
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	first, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	second, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	_, err = pool.Allocate("kernel")

	if !errors.Is(err, ErrPoolEmpty) {
		t.Fatalf("expected ErrPoolEmpty, got %v", err)
	}

	if pool.Stats().Failures != 1 {
		t.Fatal("expected one allocation failure")
	}

	if err := pool.Release(first, "kernel"); err != nil {
		t.Fatal(err)
	}

	third, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatalf("expected released block to be reusable: %v", err)
	}

	if err := pool.Release(second, "kernel"); err != nil {
		t.Fatal(err)
	}

	if err := pool.Release(third, "kernel"); err != nil {
		t.Fatal(err)
	}
}

func TestPoolWrongOwner(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	handle, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.Release(handle, "shell"); !errors.Is(err, ErrWrongOwner) {
		t.Fatalf("expected ErrWrongOwner, got %v", err)
	}
}

func TestPoolDoubleFree(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	handle, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.Release(handle, "kernel"); err != nil {
		t.Fatal(err)
	}

	if err := pool.Release(handle, "kernel"); !errors.Is(err, ErrDoubleFree) {
		t.Fatalf("expected ErrDoubleFree, got %v", err)
	}
}

func TestPoolWithBytes(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	handle, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	err = pool.WithBytes(handle, "kernel", func(data []byte) error {
		data[0] = 0x42
		data[1] = 0x24
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = pool.WithBytes(handle, "kernel", func(data []byte) error {
		if data[0] != 0x42 || data[1] != 0x24 {
			t.Fatal("memory contents were not preserved")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPoolHighWater(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	first, _ := pool.Allocate("kernel")
	second, _ := pool.Allocate("kernel")

	if pool.Stats().HighWaterBlocks != 2 {
		t.Fatal("expected high-water mark of two blocks")
	}

	if err := pool.Release(first, "kernel"); err != nil {
		t.Fatal(err)
	}

	if err := pool.Release(second, "kernel"); err != nil {
		t.Fatal(err)
	}

	if pool.Stats().HighWaterBlocks != 2 {
		t.Fatal("high-water mark should remain unchanged")
	}
}

func TestPoolClose(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
	)
	if err != nil {
		t.Fatal(err)
	}

	handle, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.Close(); !errors.Is(err, ErrPoolInUse) {
		t.Fatalf("expected ErrPoolInUse, got %v", err)
	}

	if err := pool.Release(handle, "kernel"); err != nil {
		t.Fatal(err)
	}

	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPoolMetadataExhaustion(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	first, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	_, err = pool.Allocate("shell")
	if !errors.Is(err, ErrMetadataExhausted) {
		t.Fatalf("expected ErrMetadataExhausted, got %v", err)
	}

	stats := pool.Stats()

	if stats.MetadataFailures != 1 {
		t.Fatalf("expected one metadata failure, got %d", stats.MetadataFailures)
	}

	if err := pool.Release(first, "kernel"); err != nil {
		t.Fatal(err)
	}
}

func TestPoolStaleHandleAfterReuse(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 512),
		256,
		16,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	oldHandle, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.Release(oldHandle, "kernel"); err != nil {
		t.Fatal(err)
	}

	newHandle, err := pool.Allocate("shell")
	if err != nil {
		t.Fatal(err)
	}

	if oldHandle.ID() == newHandle.ID() {
		t.Fatal("reused allocation must have a new generation")
	}

	err = pool.WithBytes(oldHandle, "kernel", func([]byte) error {
		return nil
	})

	if !errors.Is(err, ErrUseAfterRelease) {
		t.Fatalf("expected ErrUseAfterRelease, got %v", err)
	}

	if err := pool.Release(newHandle, "shell"); err != nil {
		t.Fatal(err)
	}
}

func TestPoolCrossPoolHandle(t *testing.T) {
	firstPool, err := NewPool("first", make([]byte, 512), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	secondPool, err := NewPool("second", make([]byte, 512), 256, 16)
	if err != nil {
		t.Fatal(err)
	}

	handle, err := firstPool.Allocate("kernel")
	if err != nil {
		t.Fatal(err)
	}

	if err := secondPool.Release(handle, "kernel"); !errors.Is(err, ErrHandleNotInPool) {
		t.Fatalf("expected ErrHandleNotInPool, got %v", err)
	}

	if err := firstPool.Release(handle, "kernel"); err != nil {
		t.Fatal(err)
	}
}

func TestPoolZeroRuntimeAllocations(t *testing.T) {
	pool, err := NewPool(
		"test-sram",
		make([]byte, 1024),
		256,
		16,
		4,
	)
	if err != nil {
		t.Fatal(err)
	}

	allocations := testing.AllocsPerRun(1000, func() {
		handle, err := pool.Allocate("kernel")
		if err != nil {
			panic(err)
		}

		if err := pool.Release(handle, "kernel"); err != nil {
			panic(err)
		}
	})

	if allocations != 0 {
		t.Fatalf("expected zero runtime allocations, got %f", allocations)
	}
}
