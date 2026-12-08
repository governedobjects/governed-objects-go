// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	goruntime "runtime"
	"strconv"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/replay"
	"github.com/governedobjects/governed-objects-go/runtime"
)

// relationshipHeavy is one object with n relationship additions, then n/4
// removals of the oldest ones, then n/4 state changes made while the rest are
// present.
func relationshipHeavy(n int) runtime.ImportBundle {
	d := node()
	state := map[string]string{}
	history := []runtime.ImportEntry{creation(d, state)}
	add := func(effect, target string) {
		p := len(history) + 1
		e := entry(d, p, effect, strconv.Itoa(p))
		if target == "" {
			e.PostImage = map[string]string{}
		} else {
			e.Relationship = &runtime.ImportRelationship{Source: "node", Type: "link", Target: target}
		}
		history = append(history, e)
	}
	for i := 0; i < n; i++ {
		add(runtime.EffectRelationshipAdd, "t"+strconv.Itoa(i))
	}
	for i := 0; i < n/4; i++ {
		add(runtime.EffectRelationshipRemove, "t"+strconv.Itoa(i))
	}
	for i := 0; i < n/4; i++ {
		add(runtime.EffectStateChange, "")
	}
	var current []runtime.ImportRelationship
	for i := n / 4; i < n; i++ {
		current = append(current, runtime.ImportRelationship{Source: "node", Type: "link", Target: "t" + strconv.Itoa(i)})
	}
	return bundleOf(imported(d, "node", state, current, history...))
}

const (
	costSmall = 1000
	costLarge = 8 * costSmall
	// Linear cost grows about 8 times from costSmall to costLarge and quadratic
	// cost about 64 times.
	costBound = 16
)

// roughlyLinear compares the bytes allocated at the two sizes. That is a count
// of the copying and rebuilding done, which does not depend on how fast or how
// busy the machine is. It does not see a scan that allocates nothing; the work
// inside the relationship set is counted by the tests in internal/statefold.
func roughlyLinear(t *testing.T, what string, measure func(n int) uint64) {
	t.Helper()
	small, large := measure(costSmall), measure(costLarge)
	t.Logf("%s: %d relationship additions allocate %d bytes, %d additions %d, ratio %.1f", what, costSmall, small, costLarge, large, float64(large)/float64(small))
	if large > costBound*small {
		t.Errorf("%s allocation grew %.1f times for 8 times the relationship entries", what, float64(large)/float64(small))
	}
}

// allocated is the number of bytes f allocates.
func allocated(f func()) uint64 {
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	f()
	goruntime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestP11ImportCostGrowsRoughlyLinearly(t *testing.T) {
	roughlyLinear(t, "import", func(n int) uint64 {
		b := relationshipHeavy(n)
		r, _ := importDestination(t, node(), nil)
		var ref *runtime.ImportRefusal
		cost := allocated(func() { ref = restore(r, b) })
		if ref != nil {
			t.Fatal(ref)
		}
		return cost
	})
}

// A restored history is folded again by replay and by every export.
func TestP11ReplayAndExportCostGrowsRoughlyLinearly(t *testing.T) {
	restored := map[int]*runtime.Runtime{}
	for _, n := range []int{costSmall, costLarge} {
		r, _ := importDestination(t, node(), nil)
		if ref := restore(r, relationshipHeavy(n)); ref != nil {
			t.Fatal(ref)
		}
		restored[n] = r
	}
	roughlyLinear(t, "replay", func(n int) uint64 {
		obj, _ := restored[n].Inspect("node")
		var err error
		cost := allocated(func() { _, err = replay.Reconstruct(obj.CanonicalEvents, restored[n]) })
		if err != nil {
			t.Fatal(err)
		}
		return cost
	})
	roughlyLinear(t, "export", func(n int) uint64 {
		var err error
		cost := allocated(func() {
			_, err = interchange.Export(restored[n], interchange.Request{Actor: "restorer", Identities: []core.CanonicalIdentity{"node"}})
		})
		if err != nil {
			t.Fatal(err)
		}
		return cost
	})
}
