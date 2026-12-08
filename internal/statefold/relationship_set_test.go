// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package statefold

import (
	"math/rand"
	"slices"
	"strconv"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/events"
)

// P7: folding through RelationshipSet gives what a plain ordered list gives,
// in the same order, over generated effects including duplicate additions and
// absent removals. Relationship, the single-effect form, agrees at every step.
func TestP7RelationshipSetMatchesAnOrderedList(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	for n := 0; n < 500; n++ {
		set := NewRelationshipSet("o")
		var model []core.Relationship
		targets := 1 + random.Intn(12)
		for step := 0; step < 120; step++ {
			rel := core.Relationship{Source: "o", Type: "link", Target: core.CanonicalIdentity(strconv.Itoa(random.Intn(targets)))}
			evt := events.CanonicalEvent{CanonicalID: "o", Kind: events.KindRelationshipAdded, Payload: map[string]string{"relationship_type": "link", "target": string(rel.Target)}}
			// Runs of mostly additions or mostly removals, so the set both
			// grows and empties.
			if random.Intn(10) < 2+6*((step/30)%2) {
				evt.Kind = events.KindRelationshipRemoved
			}
			at := slices.Index(model, rel)
			if set.Contains(rel) != (at >= 0) {
				t.Fatal("membership differs")
			}
			single, singleErr := Relationship("o", set.List(), evt)
			err := set.Apply(evt)
			if ok := (evt.Kind == events.KindRelationshipAdded) == (at < 0); (err == nil) != ok || (singleErr == nil) != ok {
				t.Fatalf("case %d step %d: %v %v, want accepted=%v", n, step, err, singleErr, ok)
			}
			if err == nil {
				if at < 0 {
					model = append(model, rel)
				} else {
					model = append(model[:at:at], model[at+1:]...)
				}
				if !slices.Equal(single, model) || (single == nil) != (model == nil) {
					t.Fatal("single-effect fold differs")
				}
			}
			if got := set.List(); !slices.Equal(got, model) || (got == nil) != (model == nil) {
				t.Fatalf("case %d step %d: %v, want %v", n, step, got, model)
			}
			if len(set.order) > 2*len(set.index) {
				t.Fatal("removed entries accumulate")
			}
		}
	}
}

// P11: over a whole fold, the slots walked stay within a small multiple of the
// effects applied, whether removals take the oldest or the newest relationship.
// The count is exact, so this does not depend on timing.
func TestP11RelationshipFoldWorkIsLinear(t *testing.T) {
	const n = 20_000
	for _, tc := range []struct {
		name   string
		victim func(i int) int
	}{
		{"oldest-first", func(i int) int { return i }},
		{"newest-first", func(i int) int { return n - 1 - i }},
		{"scattered", func(i int) int { return i * 7919 % n }},
	} {
		set := NewRelationshipSet("o")
		apply := func(kind events.Kind, i int) {
			if err := set.Apply(events.CanonicalEvent{CanonicalID: "o", Kind: kind, Payload: map[string]string{"relationship_type": "link", "target": strconv.Itoa(i)}}); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < n; i++ {
			apply(events.KindRelationshipAdded, i)
		}
		for i := 0; i < n; i++ {
			apply(events.KindRelationshipRemoved, tc.victim(i))
		}
		set.List()
		if effects := 2 * n; set.visited > 2*effects {
			t.Errorf("%s: %d slots walked for %d effects", tc.name, set.visited, effects)
		}
	}
}

func TestP7RelationshipFoldRefusesAnInvalidSet(t *testing.T) {
	good := core.Relationship{Source: "o", Type: "link", Target: "a"}
	add := events.CanonicalEvent{CanonicalID: "o", Kind: events.KindRelationshipAdded, Payload: map[string]string{"relationship_type": "link", "target": "b"}}
	for _, before := range [][]core.Relationship{
		{good, good},
		{{Source: "other", Type: "link", Target: "a"}},
		{{Source: "o", Target: "a"}},
		{{}},
	} {
		if out, err := Relationship("o", before, add); err == nil || out != nil {
			t.Errorf("%v folded", before)
		}
	}
}
