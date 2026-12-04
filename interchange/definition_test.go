// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"reflect"
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

var (
	definitionFields      = map[string]string{"phase": "lifecycle"}
	definitionStates      = []string{"draft", "review"}
	definitionTransitions = [][2]string{{"draft", "review"}}
	definitionRelTypes    = []string{"owned_by"}
)

func withInitial(initial string) types.PortableType {
	return interchange.PortableTypeFromDefinitionWithInitialState("check.defined", "1", definitionFields, definitionStates, initial, definitionTransitions, definitionRelTypes, nil)
}

func withoutInitial() types.PortableType {
	return interchange.PortableTypeFromDefinition("check.defined", "1", definitionFields, definitionStates, definitionTransitions, definitionRelTypes, nil)
}

// A declared initial state that is not listed first governs both create and
// import for the built definition.
func TestDefinitionCarriesDeclaredInitialState(t *testing.T) {
	d := withInitial("review")
	s := store.NewMemoryStore()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{"operator": {AllTypes: []auth.Capability{auth.CapCreate, auth.CapRead, auth.CapImport}}}))
	if err := r.RegisterPortableType(d); err != nil {
		t.Fatal(err)
	}
	r.SetGovernance(map[types.Binding]core.GovernanceReference{d.Binding(): "rules"})
	for phase, want := range map[string]core.OutcomeKind{"draft": core.OutcomeInvalid, "review": core.OutcomeAccepted} {
		out, _ := r.CreateObject(ctx(core.ActionCreate), core.CanonicalIdentity("made-"+phase), d.Binding(), map[string]string{"phase": phase})
		if out.Kind != want {
			t.Errorf("create in %q: %+v", phase, out)
		}
	}
	rev, ref := runtime.SpecRevisionDraft22, "rules"
	for phase, accepted := range map[string]bool{"draft": false, "review": true} {
		state := map[string]string{"phase": phase}
		_, refusal := r.ImportBundle(ctx(core.ActionImport), runtime.ImportBundle{
			SpecRevision: &rev, HistoryCompleteness: runtime.ImportHistoryCompleteness,
			HistoryPositionModel: runtime.ImportHistoryPositionModel, GovernanceReferenceModel: runtime.ImportGovernanceReferenceModel,
			Objects: []runtime.ImportObject{{CanonicalIdentity: "restored-" + phase, TypeIdentity: "check.defined", TypeVersion: "1",
				GovernanceReference: &ref, AcceptedState: state, CurrentObjectVersion: "1",
				History: []runtime.ImportEntry{{Position: 1, Effect: runtime.EffectCreate, TypeIdentity: "check.defined", TypeVersion: "1", ResultingObjectVersion: "1", PostImage: state, HasBaseline: true}}}},
		}, runtime.ImportProvenance{})
		if (refusal == nil) != accepted {
			t.Errorf("import created in %q: %v", phase, refusal)
		}
	}
}

func TestDefinitionInitialStateMustBeDeclared(t *testing.T) {
	r := runtime.NewRuntime(store.NewMemoryStore(), auth.NewStaticAuthorizer())
	if r.RegisterPortableType(withInitial("missing")) == nil {
		t.Fatal("undeclared initial state registered")
	}
}

// The existing helper is unchanged, and an empty initial state gives the same
// definition: the first listed state.
func TestDefinitionWithoutInitialStateIsUnchanged(t *testing.T) {
	old := withoutInitial()
	if old.InitialState != "" || old.CreationState() != "draft" {
		t.Fatalf("existing helper changed: %+v", old)
	}
	if !reflect.DeepEqual(old, withInitial("")) {
		t.Fatalf("empty initial state differs: %+v", withInitial(""))
	}
}
