package memory

import (
	"errors"
	"testing"
)

func newBorrowTestPool(t *testing.T, options PoolOptions) (*Pool, Handle) {
	t.Helper()

	pool, err := NewPoolWithOptions(
		"borrow-test",
		make([]byte, 1024),
					256,
					16,
					options,
	)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}

	handle, err := pool.Allocate("kernel")
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}

	return pool, handle
}

func TestBorrowReadOnly(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	if err := pool.WithReadWrite(handle, "kernel", func(view MutableView) error {
		return view.WriteAt(0, 42)
	}); err != nil {
		t.Fatal(err)
	}

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		length, err := view.Len()
		if err != nil {
			return err
		}

		if length != 256 {
			t.Fatalf("expected length 256, got %d", length)
		}

		value, err := view.ReadAt(0)
		if err != nil {
			return err
		}

		if value != 42 {
			t.Fatalf("expected 42, got %d", value)
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestBorrowMutable(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadWrite(handle, "kernel", func(view MutableView) error {
		if err := view.Fill(7); err != nil {
			return err
		}

		n, err := view.CopyFrom([]byte{10, 20, 30}, 4)
		if err != nil {
			return err
		}

		if n != 3 {
			t.Fatalf("expected 3 bytes copied, got %d", n)
		}

		value, err := view.ReadAt(4)
		if err != nil {
			return err
		}

		if value != 10 {
			t.Fatalf("expected 10, got %d", value)
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestBorrowReadOnlyCoexistence(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(first ReadOnlyView) error {
		return pool.WithReadOnly(handle, "kernel", func(second ReadOnlyView) error {
			_, err := first.ReadAt(0)
			if err != nil {
				return err
			}

			_, err = second.ReadAt(0)
			return err
		})
	})

	if err != nil {
		t.Fatalf("expected read-only borrows to coexist: %v", err)
	}

	stats := pool.Stats()

	if stats.ActiveBorrows != 0 {
		t.Fatalf("expected zero active borrows, got %d", stats.ActiveBorrows)
	}
}

func TestBorrowReadWriteConflict(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		return pool.WithReadWrite(handle, "kernel", func(mutable MutableView) error {
			return nil
		})
	})

	if !errors.Is(err, ErrBorrowConflict) {
		t.Fatalf("expected ErrBorrowConflict, got %v", err)
	}
}

func TestBorrowReadOnlyConflictWithWriter(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadWrite(handle, "kernel", func(view MutableView) error {
		return pool.WithReadOnly(handle, "kernel", func(readOnly ReadOnlyView) error {
			return nil
		})
	})

	if !errors.Is(err, ErrBorrowConflict) {
		t.Fatalf("expected ErrBorrowConflict, got %v", err)
	}
}

func TestBorrowReleaseWhileActive(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		return pool.Release(handle, "kernel")
	})

	if !errors.Is(err, ErrBorrowActive) {
		t.Fatalf("expected ErrBorrowActive, got %v", err)
	}

	// The allocation must still be usable after the borrow ends
	if err := pool.Release(handle, "kernel"); err != nil {
		t.Fatalf("release after borrow: %v", err)
	}
}

func TestBorrowExpiredView(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	var retained ReadOnlyView

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		retained = view
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}

	_, err = retained.ReadAt(0)

	if !errors.Is(err, ErrBorrowExpired) {
		t.Fatalf("expected ErrBorrowExpired, got %v", err)
	}
}

func TestBorrowExpiredMutableView(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	var retained MutableView

	err := pool.WithReadWrite(handle, "kernel", func(view MutableView) error {
		retained = view
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}

	err = retained.WriteAt(0, 42)

	if !errors.Is(err, ErrBorrowExpired) {
		t.Fatalf("expected ErrBorrowExpired, got %v", err)
	}
}

func TestBorrowPanicCleanup(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected callback panic")
			}
		}()

		_ = pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
			panic("test panic")
		})
	}()

	stats := pool.Stats()

	if stats.ActiveBorrows != 0 {
		t.Fatalf("expected zero active borrows after panic, got %d", stats.ActiveBorrows)
	}

	if stats.FreeBorrowRecords != stats.BorrowCapacity {
		t.Fatal("borrow metadata was not returned after panic")
	}

	// The allocation must remain releasable
	if err := pool.Release(handle, "kernel"); err != nil {
		t.Fatalf("release after panic: %v", err)
	}
}

func TestBorrowMetadataExhaustion(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{
		MaxBorrows: 1,
	})

	err := pool.WithReadOnly(handle, "kernel", func(first ReadOnlyView) error {
		return pool.WithReadOnly(handle, "kernel", func(second ReadOnlyView) error {
			return nil
		})
	})

	if !errors.Is(err, ErrBorrowCapacity) {
		t.Fatalf("expected ErrBorrowCapacity, got %v", err)
	}

	stats := pool.Stats()

	if stats.BorrowFailures != 1 {
		t.Fatalf("expected one borrow failure, got %d", stats.BorrowFailures)
	}

	if stats.ActiveBorrows != 0 {
		t.Fatalf("expected zero active borrows, got %d", stats.ActiveBorrows)
	}

	if stats.FreeBorrowRecords != 1 {
		t.Fatalf("expected borrow metadata to be recovered, got %d free", stats.FreeBorrowRecords)
	}
}

func TestBorrowBounds(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		_, err := view.ReadAt(256)
		if !errors.Is(err, ErrBorrowBounds) {
			t.Fatalf("expected ErrBorrowBounds from ReadAt, got %v", err)
		}

		_, err = view.CopyTo(make([]byte, 2), 255)
		if !errors.Is(err, ErrBorrowBounds) {
			t.Fatalf("expected ErrBorrowBounds from CopyTo, got %v", err)
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestBorrowStats(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		stats := pool.Stats()

		if stats.ActiveBorrows != 1 {
			t.Fatalf("expected one active borrow, got %d", stats.ActiveBorrows)
		}

		if stats.PeakBorrows != 1 {
			t.Fatalf("expected peak of one borrow, got %d", stats.PeakBorrows)
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}

	stats := pool.Stats()

	if stats.ActiveBorrows != 0 {
		t.Fatalf("expected zero active borrows, got %d", stats.ActiveBorrows)
	}

	if stats.FreeBorrowRecords != stats.BorrowCapacity {
		t.Fatal("expected all borrow metadata records to be free")
	}
}

func TestBorrowCopyRejectsHugeOffset(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		_, err := view.CopyTo(make([]byte, 1), ^uintptr(0))
		if !errors.Is(err, ErrBorrowBounds) {
			t.Fatalf("expected ErrBorrowBounds, got %v", err)
		}
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestBorrowZeroLengthCopyAtEnd(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		n, err := view.CopyTo(nil, 256)
		if err != nil {
			return err
		}
		if n != 0 {
			t.Fatalf("expected 0 bytes copied, got %d", n)
		}
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestPoolCloseWhileAllocated(t *testing.T) {
	pool, _ := newBorrowTestPool(t, PoolOptions{})

	if err := pool.Close(); !errors.Is(err, ErrPoolInUse) {
		t.Fatalf("expected ErrPoolInUse, got %v", err)
	}
}

func TestPoolCloseWhileBorrowed(t *testing.T) {
	pool, handle := newBorrowTestPool(t, PoolOptions{})

	err := pool.WithReadOnly(handle, "kernel", func(view ReadOnlyView) error {
		return pool.Close()
	})

	if !errors.Is(err, ErrPoolInUse) {
		t.Fatalf("expected ErrPoolInUse, got %v", err)
	}

	if err := pool.Release(handle, "kernel"); err != nil {
		t.Fatalf("release: %v", err)
	}

	if err := pool.Close(); err != nil {
		t.Fatalf("close after release: %v", err)
	}
}

func TestBorrowConcurrentReaders(t *testing.T) {
	const readers = 8

	pool, handle := newBorrowTestPool(t, PoolOptions{
		MaxBorrows: readers,
	})

	start := make(chan struct{})
	results := make(chan error, readers)

	for i := 0; i < readers; i++ {
		go func() {
			<-start
			results <- pool.WithReadOnly(
				handle,
				"kernel",
				func(view ReadOnlyView) error {
					_, err := view.ReadAt(0)
					return err
				},
			)
		}()
	}

	close(start)

	for i := 0; i < readers; i++ {
		if err := <-results; err != nil {
			t.Fatalf("reader failed: %v", err)
		}
	}

	stats := pool.Stats()
	if stats.ActiveBorrows != 0 {
		t.Fatalf("expected no active borrows, got %d", stats.ActiveBorrows)
	}
}
