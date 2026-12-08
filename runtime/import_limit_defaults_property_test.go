// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/types"
)

// The refusal class is written out so that this file states the default limits
// independently of the names the runtime gives them.
const limitExceeded = "IMPORT_LIMIT_EXCEEDED"

func TestP11ImportDefaultLimitsRefuseOversizeBundles(t *testing.T) {
	d := node()
	empty := map[string]string{}
	t.Run("objects", func(t *testing.T) {
		var objects []runtime.ImportObject
		for i := 0; i <= 10_000; i++ {
			objects = append(objects, imported(d, "n"+strconv.Itoa(i), empty, nil, creation(d, empty)))
		}
		r, s := importDestination(t, d, nil)
		refusedWithoutEffects(t, r, s, bundleOf(objects...), limitExceeded, 0)
	})
	t.Run("events-per-object", func(t *testing.T) {
		history := []runtime.ImportEntry{creation(d, empty)}
		for p := 2; p <= 100_001; p++ {
			e := entry(d, p, runtime.EffectStateChange, strconv.Itoa(p))
			e.PostImage = empty
			history = append(history, e)
		}
		r, s := importDestination(t, d, nil)
		refusedWithoutEffects(t, r, s, bundleOf(imported(d, "node", empty, nil, history...)), limitExceeded, 0)
	})
	t.Run("relationship-entries-per-object", func(t *testing.T) {
		var rels []runtime.ImportRelationship
		for i := 0; i <= 200_000; i++ {
			rels = append(rels, runtime.ImportRelationship{Source: "node", Type: "link", Target: strconv.Itoa(i)})
		}
		r, s := importDestination(t, d, nil)
		refusedWithoutEffects(t, r, s, bundleOf(imported(d, "node", empty, rels, creation(d, empty))), limitExceeded, 0)
	})
	t.Run("bundle-bytes", func(t *testing.T) {
		text := types.PortableType{Identity: "check.text", Version: "1", Fields: map[string]types.FieldKind{"body": types.FieldString}}
		state := map[string]string{"body": strings.Repeat("a", 17<<20)}
		r, s := importDestination(t, text, nil)
		// The state and the creation image together pass 32 MiB.
		refusedWithoutEffects(t, r, s, bundleOf(imported(text, "node", state, nil, creation(text, state))), limitExceeded, 0)
	})
}
