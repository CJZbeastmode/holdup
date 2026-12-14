package faults

import (
	"context"
	"testing"
	"time"
)

func TestDefaultsAreNoFaults(t *testing.T) {
	f := New(1)
	if f.Offline() || f.Drop() || f.Delay(context.Background()) != nil {
		t.Fatal("a new switch must have no faults")
	}
}

func TestSetValidates(t *testing.T) {
	f := New(1)
	for _, bad := range []Settings{{DropRate: -0.1}, {DropRate: 1.5}, {DelayMS: -1}} {
		if f.Set(bad) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := f.Set(Settings{Offline: true, DropRate: 1}); err != nil || !f.Offline() || !f.Drop() {
		t.Fatalf("err=%v offline=%v", err, f.Offline())
	}
}

func TestDropRateIsRoughlyRight(t *testing.T) {
	f := New(7)
	if err := f.Set(Settings{DropRate: 0.3}); err != nil {
		t.Fatal(err)
	}
	dropped := 0
	for range 10000 {
		if f.Drop() {
			dropped++
		}
	}
	if dropped < 2700 || dropped > 3300 {
		t.Errorf("dropped %d of 10000 at rate 0.3", dropped)
	}
}

func TestDelayStopsWithTheContext(t *testing.T) {
	f := New(1)
	if err := f.Set(Settings{DelayMS: 60_000}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := f.Delay(ctx); err == nil {
		t.Error("want the context's error")
	}
}
