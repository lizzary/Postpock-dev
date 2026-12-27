package workspace

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestGateDrainsReadersAndRejectsConcurrentSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		g := NewGate()
		release, err := g.Enter(ctx)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- g.Switch(ctx, func() error { return nil }) }()
		synctest.Wait()
		if _, err := g.Enter(ctx); !errors.Is(err, ErrSwitching) {
			t.Fatal(err)
		}
		if err := g.Switch(ctx, func() error { return nil }); !errors.Is(err, ErrSwitching) {
			t.Fatal(err)
		}
		if g.Generation() != 0 {
			t.Fatal("switched with active reader")
		}
		release()
		if err := <-done; err != nil || g.Generation() != 1 {
			t.Fatal(err)
		}
		if err := g.Switch(ctx, func() error { return context.Canceled }); !errors.Is(err, context.Canceled) || g.Generation() != 1 {
			t.Fatal("failed switch changed generation")
		}
		if err := g.Close(func() error {
			_, err := g.Enter(ctx)
			return err
		}); !errors.Is(err, ErrBusy) {
			t.Fatalf("expected shared gate timeout, got %v", err)
		}
	})
}
