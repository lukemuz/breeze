package approvals

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestCancellationAndResolveRace(t *testing.T) {
	for i := 0; i < 100; i++ {
		events := make(chan Item, 4)
		b := NewBroker(func(item Item) { events <- item })
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan bool, 1)
		go func() { approved, _ := b.Request(ctx, "main", "tool", "review", []byte("{}")); done <- approved }()
		pending := <-events
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); cancel() }()
		go func() { defer wg.Done(); _, _ = b.Resolve(pending.ID, true) }()
		wg.Wait()
		won := <-done
		final := <-events
		if won != (final.Status == StatusApproved) || final.Status == StatusPending || len(events) != 0 || len(b.ListAll()) != 1 || len(b.ListPending()) != 0 {
			t.Fatal("inconsistent resolution", won, final)
		}
		if _, err := b.Resolve(pending.ID, true); !errors.Is(err, ErrNotFound) {
			t.Fatal("replay accepted")
		}
	}
}

func TestValidationBeforeClaim(t *testing.T) {
	events := make(chan Item, 2)
	b := NewBroker(func(item Item) { events <- item })
	done := make(chan Item, 1)
	go func() {
		item, _ := b.Review(t.Context(), "main", "draft", "review", []byte("{}"), "json", func(s string) (string, error) {
			if s == "" {
				return "", errors.New("empty")
			}
			return s, nil
		})
		done <- item
	}()
	id := (<-events).ID
	edit := ""
	if _, err := b.ResolveEdit(id, true, &edit); err == nil || len(b.ListPending()) != 1 {
		t.Fatal("invalid edit claimed")
	}
	edit = `{"body":"updated"}`
	if _, err := b.ResolveEdit(id, true, &edit); err != nil {
		t.Fatal(err)
	}
	if item := <-done; !item.Edited || item.Detail != edit || item.Status != StatusApproved {
		t.Fatal(item)
	}
}

func TestAlwaysNeedsAnOffer(t *testing.T) {
	for _, offered := range []bool{true, false} {
		events := make(chan Item, 2)
		b := NewBroker(func(item Item) { events <- item })
		done := make(chan Item, 1)
		go func() {
			item, _ := b.Ask(t.Context(), Item{Tool: "send", CanAlways: offered}, nil)
			done <- item
		}()
		id := (<-events).ID
		if _, err := b.Decide(id, Decision{Always: true}); err == nil {
			t.Fatal("denied for good")
		}
		if _, err := b.Decide(id, Decision{Approved: true, Always: true}); (err == nil) != offered {
			t.Fatal(offered, err)
		}
		if !offered {
			_, _ = b.Resolve(id, true)
		}
		if item := <-done; item.Always != offered {
			t.Fatal(item)
		}
	}
}
