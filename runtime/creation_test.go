// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

func ticket(initial string) types.PortableType {
	return types.PortableType{Identity: "check.ticket", Version: "1",
		Fields:          map[string]types.FieldKind{"phase": types.FieldLifecycle},
		LifecycleStates: []string{"draft", "review", "approved"}, InitialState: initial,
		Transitions: [][2]string{{"draft", "review"}, {"review", "approved"}}}
}

func creatorOnly(t *testing.T, d types.PortableType) (*runtime.Runtime, *store.MemoryStore) {
	t.Helper()
	s := store.NewMemoryStore()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{"creator": {AllTypes: []auth.Capability{auth.CapCreate, auth.CapRead}}}))
	if err := r.RegisterPortableType(d); err != nil {
		t.Fatal(err)
	}
	return r, s
}

func TestCreateAcceptsOnlyTheInitialState(t *testing.T) {
	for _, tc := range []struct{ name, declared, initial string }{
		{"first-declared-state", "", "draft"},
		{"declared-initial-state", "review", "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := ticket(tc.declared)
			r, s := creatorOnly(t, d)
			for _, phase := range []string{"draft", "review", "approved", "undeclared", ""} {
				if phase == tc.initial {
					continue
				}
				out, obj := r.CreateObject(context("creator", core.ActionCreate), core.CanonicalIdentity("bad-"+phase), d.Binding(), map[string]string{"phase": phase})
				if out.Kind != core.OutcomeInvalid || obj != nil {
					t.Errorf("create in %q: %+v", phase, out)
				}
			}
			if events, _ := s.Counters(); len(s.All()) != 0 || events != 0 {
				t.Errorf("rejected creates had effects: %d objects, %d events", len(s.All()), events)
			}
			out, obj := r.CreateObject(context("creator", core.ActionCreate), "good", d.Binding(), map[string]string{"phase": tc.initial})
			accepted(t, out, obj)
		})
	}
}

// Custom behavior cannot widen the declared initial state.
func TestCreateInitialStateAppliesToCustomBehavior(t *testing.T) {
	d := ticket("")
	b, err := types.NewPortableBehavior(d)
	if err != nil {
		t.Fatal(err)
	}
	b.ValidateCreate = func(map[string]string) error { return nil }
	r := runtime.NewRuntime(store.NewMemoryStore(), policy(func(core.Actor, core.Action, core.TypeIdentity) bool { return true }))
	if err := r.RegisterType(d, b); err != nil {
		t.Fatal(err)
	}
	if out, _ := r.CreateObject(context("creator", core.ActionCreate), "bad", d.Binding(), map[string]string{"phase": "approved"}); out.Kind != core.OutcomeInvalid {
		t.Fatal(out)
	}
}

func TestInitialStateMustBeDeclared(t *testing.T) {
	r := runtime.NewRuntime(store.NewMemoryStore(), auth.NewStaticAuthorizer())
	if err := r.RegisterPortableType(ticket("missing")); err == nil {
		t.Error("undeclared initial state registered")
	}
	if err := r.RegisterPortableType(types.PortableType{Identity: "check.flat", Version: "1", InitialState: "draft"}); err == nil {
		t.Error("initial state without lifecycle registered")
	}
}

func relationshipFixture(t *testing.T, declared []string) *runtime.Runtime {
	t.Helper()
	d := types.PortableType{Identity: "check.node", Version: "1", RelationshipTypes: declared}
	r := runtime.NewRuntime(store.NewMemoryStore(), auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{
		"linker": {AllTypes: []auth.Capability{auth.CapCreate, auth.CapRead, auth.CapAddRelationship, auth.CapRemoveRelationship}},
	}))
	if err := r.RegisterPortableType(d); err != nil {
		t.Fatal(err)
	}
	out, obj := r.CreateObject(context("linker", core.ActionCreate), "node", d.Binding(), map[string]string{})
	accepted(t, out, obj)
	return r
}

func TestAddRelationshipRequiresDeclaredType(t *testing.T) {
	r := relationshipFixture(t, []string{"owned_by"})
	for _, name := range []core.RelationshipType{"undeclared", "OWNED_BY", "owned_by "} {
		out, _ := r.AddRelationship(context("linker", core.ActionAddRelationship), "node", core.Relationship{Source: "node", Type: name, Target: "x"})
		if out.Kind != core.OutcomeInvalid {
			t.Errorf("add %q: %+v", name, out)
		}
	}
	obj, _ := r.Inspect("node")
	if len(obj.Relationships) != 0 || obj.ObjectVersion != 1 || len(obj.CanonicalEvents) != 1 {
		t.Errorf("rejected adds had effects: %+v", obj)
	}
	out, got := r.AddRelationship(context("linker", core.ActionAddRelationship), "node", core.Relationship{Source: "node", Type: "owned_by", Target: "x"})
	accepted(t, out, got)
	out, got = r.RemoveRelationship(context("linker", core.ActionRemoveRelationship), "node", core.Relationship{Source: "node", Type: "undeclared", Target: "x"})
	if accepted(t, out, got).ObjectVersion != 2 {
		t.Error("absent removal is not a no-op")
	}
}

func TestTypeWithoutRelationshipListAcceptsAnyType(t *testing.T) {
	r := relationshipFixture(t, nil)
	out, obj := r.AddRelationship(context("linker", core.ActionAddRelationship), "node", core.Relationship{Source: "node", Type: "anything", Target: "x"})
	accepted(t, out, obj)
}
