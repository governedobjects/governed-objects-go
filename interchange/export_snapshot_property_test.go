// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"strconv"
	"sync"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/internal/testtypes"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/types"
)

// The writer below always changes "first" before "second" to the same number,
// so every instant has first == second or first == second+1.
func numbered(t *testing.T, r *runtime.Runtime, b types.Binding, id core.CanonicalIdentity, n int) {
	t.Helper()
	out, _ := r.UpdateState(ctx(core.ActionUpdate), id, b, map[string]string{"signal": "#" + strconv.Itoa(n)})
	if out.Kind != core.OutcomeAccepted {
		t.Error(out)
	}
}

func pairNumbers(t *testing.T, bundle *interchange.Bundle) (int, int) {
	t.Helper()
	n := func(i int) int {
		v, err := strconv.Atoi(bundle.Objects[i].AcceptedState["signal"][1:])
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	return n(0), n(1)
}

func createPair(t *testing.T, r *runtime.Runtime, b types.Binding) []core.CanonicalIdentity {
	t.Helper()
	ids := []core.CanonicalIdentity{"first", "second"}
	for _, id := range ids {
		out, _ := r.CreateObject(ctx(core.ActionCreate), id, b, map[string]string{"signal": "#0", "phase": "idle"})
		if out.Kind != core.OutcomeAccepted {
			t.Fatal(out)
		}
	}
	return ids
}

// P7: a multi-object bundle shows every object as it was at one instant, even
// when changes are accepted while the bundle is being built. The change is
// made from a type hook that export runs outside the runtime lock, which fixes
// the interleaving.
func TestP7ExportShowsOneInstantUnderInterleavedChange(t *testing.T) {
	p, b := testtypes.Probe()
	armed := false
	var during func()
	reduce := b.Reduce
	b.Reduce = func(before map[string]string, e types.StateEffect) (map[string]string, error) {
		if armed {
			armed = false
			during()
		}
		return reduce(before, e)
	}
	r, _ := destination(t, &b)
	ids := createPair(t, r, p.Binding())
	during = func() {
		numbered(t, r, p.Binding(), "first", 1)
		numbered(t, r, p.Binding(), "second", 1)
	}
	armed = true
	bundle, err := interchange.Export(r, interchange.Request{Actor: "operator", Identities: ids, Closed: true})
	if err != nil {
		t.Fatal(err)
	}
	if armed {
		t.Fatal("the interleaved change did not run")
	}
	if first, second := pairNumbers(t, bundle); first != second && first != second+1 {
		t.Fatalf("bundle mixes revisions: first=%d second=%d", first, second)
	}
}

// P7: the same property with real concurrency; run under -race.
func TestP7ExportShowsOneInstantUnderConcurrentChange(t *testing.T) {
	p, _ := testtypes.Probe()
	r, _ := destination(t, nil)
	ids := createPair(t, r, p.Binding())
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(done)
		for n := 1; n <= 400; n++ {
			numbered(t, r, p.Binding(), "first", n)
			numbered(t, r, p.Binding(), "second", n)
		}
	}()
	mixed, exports := 0, 0
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		bundle, err := interchange.Export(r, interchange.Request{Actor: "operator", Identities: ids})
		if err != nil {
			t.Fatal(err)
		}
		exports++
		if first, second := pairNumbers(t, bundle); first != second && first != second+1 {
			mixed++
		}
	}
	wg.Wait()
	if mixed > 0 {
		t.Fatalf("%d of %d bundles mix revisions", mixed, exports)
	}
}
