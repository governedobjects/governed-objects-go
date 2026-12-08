// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
)

// Documented limit (README, Known limits), held to P6: an object imported with
// an Object Version at or near the largest the runtime holds accepts as many
// further changes as there are unused versions above it. After that every
// change is refused and nothing changes; the object stays readable.
func TestP6ImportedObjectNearTheTokenCeilingAcceptsFewOrNoChanges(t *testing.T) {
	for remaining := int64(0); remaining <= 2; remaining++ {
		t.Run(strconv.FormatInt(remaining, 10), func(t *testing.T) {
			r, s, p, _ := setup(t)
			r.SetGovernance(governanceFor(p))
			restoredAt(t, r, "frame", p, "rules-1", strconv.FormatInt(math.MaxInt64-remaining, 10))
			for n := int64(0); n < remaining; n++ {
				out, _ := r.UpdateState(context("operator", core.ActionUpdate), "frame", p, map[string]string{"signal": "#" + strconv.FormatInt(n, 10)})
				if out.Kind != core.OutcomeAccepted || int64(out.Version) != math.MaxInt64-remaining+n+1 {
					t.Fatal(out)
				}
			}
			before := canonical(t, s, "frame")
			events, _ := s.Counters()
			for _, call := range governedCalls(r, "frame", p) {
				if call.name != "update" && call.name != "transition" && call.name != "relationship-add" {
					continue
				}
				out, _ := call.run("operator", nil)
				if out.Kind != core.OutcomeRefused || out.Reason != core.ReasonObjectVersionSpaceExhausted {
					t.Fatalf("%s: %+v", call.name, out)
				}
			}
			if after, _ := s.Counters(); after != events || canonical(t, s, "frame") != before {
				t.Fatal("refused changes had effects")
			}
			if out, obj := r.Read(context("operator", core.ActionRead), "frame"); out.Kind != core.OutcomeAccepted || obj == nil {
				t.Fatal("exhausted object is not readable:", out)
			}
		})
	}
}
