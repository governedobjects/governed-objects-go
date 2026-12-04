// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"errors"
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

func scoped(identity core.TypeIdentity) types.PortableType {
	return types.PortableType{Identity: identity, Version: "1",
		Fields:          map[string]types.FieldKind{"text": types.FieldString, "phase": types.FieldLifecycle},
		LifecycleStates: []string{"open", "closed"}, Transitions: [][2]string{{"open", "closed"}}}
}

// An actor granted every capability on one type only, against two registered
// types, through each runtime operation and export.
func TestByTypeGrantsCoverOnlyTheListedType(t *testing.T) {
	note, ledger := scoped("check.note"), scoped("check.ledger")
	every := []auth.Capability{auth.CapCreate, auth.CapRead, auth.CapUpdate, auth.CapTransition, auth.CapAddRelationship, auth.CapRemoveRelationship}
	s := store.NewMemoryStore()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{
		"seeder":    {AllTypes: every},
		"note-only": {ByType: map[core.TypeIdentity][]auth.Capability{note.Identity: every}},
	}))
	for _, d := range []types.PortableType{note, ledger} {
		if err := r.RegisterPortableType(d); err != nil {
			t.Fatal(err)
		}
		r.SetGovernance(map[types.Binding]core.GovernanceReference{note.Binding(): "note-rules", ledger.Binding(): "ledger-rules"})
	}
	initial := map[string]string{"text": "first", "phase": "open"}
	link := func(id core.CanonicalIdentity, target core.CanonicalIdentity) core.Relationship {
		return core.Relationship{Source: id, Type: "links", Target: target}
	}
	out, obj := r.CreateObject(context("seeder", core.ActionCreate), "ledger", ledger.Binding(), initial)
	accepted(t, out, obj)
	out, obj = r.AddRelationship(context("seeder", core.ActionAddRelationship), "ledger", link("ledger", "kept"))
	accepted(t, out, obj)

	out, obj = r.CreateObject(context("note-only", core.ActionCreate), "note", note.Binding(), initial)
	accepted(t, out, obj)
	out, obj = r.Read(context("note-only", core.ActionRead), "note")
	accepted(t, out, obj)
	out, obj = r.UpdateState(context("note-only", core.ActionUpdate), "note", note.Binding(), map[string]string{"text": "second"})
	accepted(t, out, obj)
	out, obj = r.AddRelationship(context("note-only", core.ActionAddRelationship), "note", link("note", "x"))
	accepted(t, out, obj)
	out, obj = r.RemoveRelationship(context("note-only", core.ActionRemoveRelationship), "note", link("note", "x"))
	accepted(t, out, obj)
	out, obj = r.TransitionLifecycle(context("note-only", core.ActionTransition), "note", note.Binding(), "closed")
	accepted(t, out, obj)
	if _, err := interchange.Export(r, interchange.Request{Actor: "note-only", Identities: []core.CanonicalIdentity{"note"}}); err != nil {
		t.Fatal(err)
	}

	before := canonical(t, s, "ledger")
	denied := func(name string, out core.Outcome, obj *store.ObjectRecord) {
		t.Helper()
		if out.Kind != core.OutcomeDenied || out.Reason != "unauthorized" || out.Version != 0 || obj != nil {
			t.Errorf("%s: %+v record=%v", name, out, obj)
		}
	}
	out, obj = r.CreateObject(context("note-only", core.ActionCreate), "ledger-2", ledger.Binding(), initial)
	denied("create", out, obj)
	out, obj = r.Read(context("note-only", core.ActionRead), "ledger")
	denied("read", out, obj)
	// The grant is checked against the stored object's type, whatever binding
	// the caller passes.
	for name, binding := range map[string]types.Binding{"own binding": ledger.Binding(), "granted binding": note.Binding()} {
		out, obj = r.UpdateState(context("note-only", core.ActionUpdate), "ledger", binding, map[string]string{"text": "taken"})
		denied("update, "+name, out, obj)
		out, obj = r.TransitionLifecycle(context("note-only", core.ActionTransition), "ledger", binding, "closed")
		denied("transition, "+name, out, obj)
	}
	out, obj = r.AddRelationship(context("note-only", core.ActionAddRelationship), "ledger", link("ledger", "x"))
	denied("add relationship", out, obj)
	out, obj = r.RemoveRelationship(context("note-only", core.ActionRemoveRelationship), "ledger", link("ledger", "kept"))
	denied("remove relationship", out, obj)
	for _, selection := range [][]core.CanonicalIdentity{{"ledger"}, {"note", "ledger"}} {
		bundle, err := interchange.Export(r, interchange.Request{Actor: "note-only", Identities: selection})
		var refusal *interchange.Refusal
		if bundle != nil || !errors.As(err, &refusal) || refusal.Code != interchange.AuthorizationDenied || refusal.Identity != "ledger" {
			t.Errorf("export %v: bundle=%v err=%v", selection, bundle, err)
		}
	}

	// The reverse mismatch: naming the other type on an owned object is invalid.
	if out, _ = r.UpdateState(context("note-only", core.ActionUpdate), "note", ledger.Binding(), map[string]string{"text": "third"}); out.Kind != core.OutcomeInvalid {
		t.Errorf("update with another type's binding: %+v", out)
	}
	if out, _ = r.TransitionLifecycle(context("note-only", core.ActionTransition), "note", ledger.Binding(), "closed"); out.Kind != core.OutcomeInvalid {
		t.Errorf("transition with another type's binding: %+v", out)
	}
	if canonical(t, s, "ledger") != before {
		t.Error("denied requests changed the other type's object")
	}
	if _, exists := r.Inspect("ledger-2"); exists {
		t.Error("denied create stored an object")
	}
}
