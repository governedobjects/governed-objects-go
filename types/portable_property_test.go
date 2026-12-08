// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package types_test

import (
	"encoding/json"
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

// P5: a definition with a lifecycle field and no states describes no valid
// object, so it is refused when it loads.
func TestP5LifecycleFieldRequiresStates(t *testing.T) {
	for name, states := range map[string][]string{"nil": nil, "empty": {}} {
		d := types.PortableType{Identity: "check.stateless", Version: "1", Fields: map[string]types.FieldKind{"phase": types.FieldLifecycle}, LifecycleStates: states}
		if d.Validate() == nil {
			t.Errorf("%s states: definition validates", name)
		}
		r := runtime.NewRuntime(store.NewMemoryStore(), auth.NewStaticAuthorizer())
		if r.RegisterPortableType(d) == nil {
			t.Errorf("%s states: definition registers", name)
		}
	}
}

// loadable states what every definition that loads must satisfy.
func loadable(t *testing.T, d types.PortableType) {
	t.Helper()
	declared := map[string]bool{}
	for _, s := range d.LifecycleStates {
		declared[s] = true
	}
	lifecycle := 0
	for name, kind := range d.Fields {
		switch kind {
		case types.FieldString, types.FieldDecimal:
		case types.FieldLifecycle:
			lifecycle++
		default:
			t.Fatalf("field %q loaded with kind %q", name, kind)
		}
	}
	if d.Identity == "" || d.Version == "" || lifecycle > 1 {
		t.Fatalf("loaded without a binding or with %d lifecycle fields", lifecycle)
	}
	if (lifecycle == 1) != (len(declared) > 0) {
		t.Fatalf("lifecycle fields %d with %d states", lifecycle, len(declared))
	}
	if d.InitialState != "" && !declared[d.InitialState] {
		t.Fatalf("undeclared initial state %q", d.InitialState)
	}
	for _, tr := range d.Transitions {
		if !declared[tr[0]] || !declared[tr[1]] {
			t.Fatalf("transition %q uses an undeclared state", tr)
		}
	}
	for name, a := range d.Actions {
		if a.Kind != types.ActionKindState && a.Kind != types.ActionKindLifecycle {
			t.Fatalf("action %q loaded with kind %q", name, a.Kind)
		}
		if a.Kind == types.ActionKindLifecycle {
			for _, from := range a.From {
				if !d.TransitionPermitted(from, a.To) {
					t.Fatalf("action %q uses an undeclared transition", name)
				}
			}
		}
	}
}

// FuzzPortableType (P5): a definition never panics the loader, and is either
// refused with nothing installed or loaded whole and well formed.
func FuzzPortableType(f *testing.F) {
	for _, seed := range []string{
		`{"Identity":"a","Version":"1"}`,
		`{"Identity":"a","Version":"1","Fields":{"n":"string","s":"lifecycle"},"LifecycleStates":["x","y"],"InitialState":"y","Transitions":[["y","x"]],"RelationshipTypes":["r"],"Actions":{"go":{"kind":"lifecycle","from":["y"],"to":"x"}}}`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var d types.PortableType
		if json.Unmarshal(raw, &d) != nil {
			return
		}
		r := runtime.NewRuntime(store.NewMemoryStore(), auth.NewStaticAuthorizer())
		err := r.RegisterPortableType(d)
		got, installed := r.PortableType(d.Identity)
		if err != nil {
			if installed || len(r.PRCDeclaration().Capabilities.TypeBindings) != 0 {
				t.Fatalf("refused definition left something installed: %v", err)
			}
			if _, _, ok := r.ResolveType(d.Binding()); ok {
				t.Fatal("refused definition resolves")
			}
			return
		}
		if !installed {
			t.Fatal("accepted definition is not installed")
		}
		loadable(t, got)
		if d.Validate() != nil {
			t.Fatal("loader accepted what Validate refuses")
		}
	})
}
