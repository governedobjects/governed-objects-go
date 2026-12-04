// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"encoding/json"
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

func importDestination(t *testing.T, d types.PortableType, b *types.Behavior) (*runtime.Runtime, *store.MemoryStore) {
	t.Helper()
	s := store.NewMemoryStore()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{"restorer": {AllTypes: []auth.Capability{auth.CapImport, auth.CapRead}}}))
	var err error
	if b == nil {
		err = r.RegisterPortableType(d)
	} else {
		err = r.RegisterType(d, *b)
	}
	if err != nil {
		t.Fatal(err)
	}
	r.SetGovernance(map[types.Binding]core.GovernanceReference{d.Binding(): "rules"})
	return r, s
}

func entry(d types.PortableType, position int, effect, version string) runtime.ImportEntry {
	return runtime.ImportEntry{Position: position, Effect: effect, TypeIdentity: string(d.Identity), TypeVersion: string(d.Version), ResultingObjectVersion: version}
}

func creation(d types.PortableType, state map[string]string, baseline ...runtime.ImportRelationship) runtime.ImportEntry {
	e := entry(d, 1, runtime.EffectCreate, "1")
	e.PostImage, e.HasBaseline, e.BaselineRelationships = state, true, baseline
	return e
}

func imported(d types.PortableType, id string, state map[string]string, rels []runtime.ImportRelationship, history ...runtime.ImportEntry) runtime.ImportObject {
	ref := "rules"
	return runtime.ImportObject{CanonicalIdentity: id, TypeIdentity: string(d.Identity), TypeVersion: string(d.Version), GovernanceReference: &ref,
		AcceptedState: state, Relationships: rels, CurrentObjectVersion: history[len(history)-1].ResultingObjectVersion, History: history}
}

func bundleOf(objects ...runtime.ImportObject) runtime.ImportBundle {
	rev := runtime.SpecRevisionDraft22
	return runtime.ImportBundle{Objects: objects, SpecRevision: &rev, HistoryCompleteness: runtime.ImportHistoryCompleteness,
		HistoryPositionModel: runtime.ImportHistoryPositionModel, GovernanceReferenceModel: runtime.ImportGovernanceReferenceModel}
}

func restore(r *runtime.Runtime, b runtime.ImportBundle) *runtime.ImportRefusal {
	_, ref := r.ImportBundle(context("restorer", core.ActionImport), b, runtime.ImportProvenance{})
	return ref
}

func refusedWithoutEffects(t *testing.T, r *runtime.Runtime, s *store.MemoryStore, b runtime.ImportBundle, code string, position int) {
	t.Helper()
	ref := restore(r, b)
	if ref == nil {
		t.Errorf("imported; want %s", code)
	} else if ref.Code != code || ref.Position != position {
		t.Errorf("refusal %v; want %s at position %d", ref, code, position)
	}
	if events, audit := s.Counters(); len(s.All()) != 0 || len(s.Imports()) != 0 || events != 0 || audit != 0 {
		t.Errorf("refused import had effects: %d objects, %d imports, %d events, %d audit", len(s.All()), len(s.Imports()), events, audit)
	}
}

func createdIn(d types.PortableType, id, phase string) runtime.ImportObject {
	state := map[string]string{"phase": phase}
	return imported(d, id, state, nil, creation(d, state))
}

func TestImportAcceptsOnlyTheInitialStateAtCreation(t *testing.T) {
	for _, tc := range []struct{ name, declared, initial string }{
		{"first-declared-state", "", "draft"},
		{"declared-initial-state", "review", "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := ticket(tc.declared)
			for _, phase := range []string{"draft", "review", "approved"} {
				if phase == tc.initial {
					continue
				}
				r, s := importDestination(t, d, nil)
				refusedWithoutEffects(t, r, s, bundleOf(createdIn(d, "bad", phase)), runtime.ImportHistoryNotValidForType, 1)
			}
			r, _ := importDestination(t, d, nil)
			if ref := restore(r, bundleOf(createdIn(d, "good", tc.initial))); ref != nil {
				t.Error(ref)
			}
		})
	}
}

func TestImportReachesLaterStatesThroughTransitions(t *testing.T) {
	d := ticket("")
	step := entry(d, 2, runtime.EffectLifecycleTransition, "2")
	step.PostImage = map[string]string{"phase": "review"}
	r, _ := importDestination(t, d, nil)
	if ref := restore(r, bundleOf(imported(d, "moved", step.PostImage, nil, creation(d, map[string]string{"phase": "draft"}), step))); ref != nil {
		t.Fatal(ref)
	}
}

func TestImportInitialStateAppliesToCustomBehavior(t *testing.T) {
	d := ticket("")
	b, err := types.NewPortableBehavior(d)
	if err != nil {
		t.Fatal(err)
	}
	b.ValidateCreate = func(map[string]string) error { return nil }
	r, s := importDestination(t, d, &b)
	refusedWithoutEffects(t, r, s, bundleOf(createdIn(d, "bad", "approved")), runtime.ImportHistoryNotValidForType, 1)
}

func TestImportInitialStateRefusalCoversTheWholeBundle(t *testing.T) {
	d := ticket("")
	r, s := importDestination(t, d, nil)
	refusedWithoutEffects(t, r, s, bundleOf(createdIn(d, "good", "draft"), createdIn(d, "bad", "approved")), runtime.ImportHistoryNotValidForType, 1)
}

func node(declared ...string) types.PortableType {
	return types.PortableType{Identity: "check.node", Version: "1", RelationshipTypes: declared}
}

func triple(name string) runtime.ImportRelationship {
	return runtime.ImportRelationship{Source: "node", Type: name, Target: "x"}
}

func relationshipEntry(d types.PortableType, position int, effect, version, name string) runtime.ImportEntry {
	e := entry(d, position, effect, version)
	rel := triple(name)
	e.Relationship = &rel
	return e
}

func linked(d types.PortableType, name string) runtime.ImportObject {
	state := map[string]string{}
	return imported(d, "node", state, []runtime.ImportRelationship{triple(name)},
		creation(d, state), relationshipEntry(d, 2, runtime.EffectRelationshipAdd, "2", name))
}

func TestImportRequiresDeclaredRelationshipTypeOnAdd(t *testing.T) {
	d := node("owned_by")
	for _, name := range []string{"undeclared", "OWNED_BY", "owned_by "} {
		r, s := importDestination(t, d, nil)
		refusedWithoutEffects(t, r, s, bundleOf(linked(d, name)), runtime.ImportHistoryNotValidForType, 2)
	}
	r, _ := importDestination(t, d, nil)
	if ref := restore(r, bundleOf(linked(d, "owned_by"))); ref != nil {
		t.Error(ref)
	}
}

func TestImportRefusesUndeclaredRelationshipTypeLaterRemoved(t *testing.T) {
	d := node("owned_by")
	state := map[string]string{}
	r, s := importDestination(t, d, nil)
	refusedWithoutEffects(t, r, s, bundleOf(imported(d, "node", state, nil, creation(d, state),
		relationshipEntry(d, 2, runtime.EffectRelationshipAdd, "2", "undeclared"),
		relationshipEntry(d, 3, runtime.EffectRelationshipRemove, "3", "undeclared"))), runtime.ImportHistoryNotValidForType, 2)
}

// Go creation carries no relationships, so a baseline is refused either way;
// an undeclared type is reported as invalid for the type.
func TestImportBaselineRelationshipRefusals(t *testing.T) {
	d := node("owned_by")
	for _, tc := range []struct{ name, code string }{
		{"undeclared", runtime.ImportHistoryNotValidForType},
		{"owned_by", runtime.ImportUnsupportedSemanticFeature},
	} {
		state := map[string]string{}
		r, s := importDestination(t, d, nil)
		refusedWithoutEffects(t, r, s, bundleOf(imported(d, "node", state, []runtime.ImportRelationship{triple(tc.name)}, creation(d, state, triple(tc.name)))), tc.code, 1)
	}
}

func TestImportTypeWithoutRelationshipListAcceptsAnyType(t *testing.T) {
	d := node()
	r, _ := importDestination(t, d, nil)
	if ref := restore(r, bundleOf(linked(d, "anything"))); ref != nil {
		t.Fatal(ref)
	}
}

// The artifact path ends in the same ImportBundle checks: history exported
// under a wider definition is refused by a receiver with a declared list.
func TestImportDecodedArtifactAppliesReceiverRelationshipTypes(t *testing.T) {
	wide, narrow := node(), node("owned_by")
	source, _ := importDestination(t, wide, nil)
	if ref := restore(source, bundleOf(linked(wide, "anything"))); ref != nil {
		t.Fatal(ref)
	}
	exported, err := interchange.Export(source, interchange.Request{Actor: "restorer", Identities: []core.CanonicalIdentity{"node"}})
	if err != nil {
		t.Fatal(err)
	}
	r, s := importDestination(t, narrow, nil)
	refusedWithoutEffects(t, r, s, decoded(t, exported), runtime.ImportHistoryNotValidForType, 2)
}

func decoded(t *testing.T, b *interchange.Bundle) runtime.ImportBundle {
	t.Helper()
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	out, ref := interchange.DecodeArtifact(raw)
	if ref != nil {
		t.Fatal(ref)
	}
	return *out
}
