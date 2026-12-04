// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"encoding/json"
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

type mutation struct {
	name    string
	version core.ObjectVersion
	run     func(core.Actor) (core.Outcome, *store.ObjectRecord)
}

// acceptedMutations prepares one object with state, a relationship, history and
// an audit record caused by another actor, then lists accepted requests in order
// with the Object Version each one must report.
func acceptedMutations(t *testing.T) (*runtime.Runtime, []mutation) {
	t.Helper()
	write := []auth.Capability{auth.CapCreate, auth.CapUpdate, auth.CapTransition, auth.CapAddRelationship, auth.CapRemoveRelationship}
	d := types.PortableType{Identity: "check.case-file", Version: "1",
		Fields:          map[string]types.FieldKind{"secret": types.FieldString, "phase": types.FieldLifecycle},
		LifecycleStates: []string{"open", "closed"}, Transitions: [][2]string{{"open", "closed"}}}
	r := runtime.NewRuntime(store.NewMemoryStore(), auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{
		"owner":       {AllTypes: append([]auth.Capability{auth.CapRead}, write...)},
		"blind":       {AllTypes: write},
		"reads-other": {AllTypes: write, ByType: map[core.TypeIdentity][]auth.Capability{"check.unrelated": {auth.CapRead}}},
		"reader":      {AllTypes: append([]auth.Capability{auth.CapRead}, write...)},
	}))
	if err := r.RegisterPortableType(d); err != nil {
		t.Fatal(err)
	}
	kept := core.Relationship{Source: "file", Type: "held_by", Target: "someone"}
	added := core.Relationship{Source: "file", Type: "held_by", Target: "another"}
	out, obj := r.CreateObject(context("owner", core.ActionCreate), "file", d.Binding(), map[string]string{"secret": "hidden", "phase": "open"})
	accepted(t, out, obj)
	out, obj = r.AddRelationship(context("owner", core.ActionAddRelationship), "file", kept)
	accepted(t, out, obj)
	if out, _ := r.Read(context("stranger", core.ActionRead), "file"); out.Kind != core.OutcomeDenied {
		t.Fatal(out)
	}
	return r, []mutation{
		{"no-op-add", 2, func(a core.Actor) (core.Outcome, *store.ObjectRecord) {
			return r.AddRelationship(context(a, core.ActionAddRelationship), "file", kept)
		}},
		{"no-op-remove", 2, func(a core.Actor) (core.Outcome, *store.ObjectRecord) {
			return r.RemoveRelationship(context(a, core.ActionRemoveRelationship), "file", core.Relationship{Source: "file", Type: "absent", Target: "nobody"})
		}},
		{"update", 3, func(a core.Actor) (core.Outcome, *store.ObjectRecord) {
			return r.UpdateState(context(a, core.ActionUpdate), "file", d.Binding(), map[string]string{"secret": "revised"})
		}},
		{"relationship-add", 4, func(a core.Actor) (core.Outcome, *store.ObjectRecord) {
			return r.AddRelationship(context(a, core.ActionAddRelationship), "file", added)
		}},
		{"relationship-remove", 5, func(a core.Actor) (core.Outcome, *store.ObjectRecord) {
			return r.RemoveRelationship(context(a, core.ActionRemoveRelationship), "file", added)
		}},
		{"transition", 6, func(a core.Actor) (core.Outcome, *store.ObjectRecord) {
			return r.TransitionLifecycle(context(a, core.ActionTransition), "file", d.Binding(), "closed")
		}},
		{"create", 1, func(a core.Actor) (core.Outcome, *store.ObjectRecord) {
			return r.CreateObject(context(a, core.ActionCreate), core.CanonicalIdentity("new-by-"+string(a)), d.Binding(), map[string]string{"secret": "fresh", "phase": "open"})
		}},
	}
}

func TestAcceptedOutcomeWithoutReadAuthorityCarriesNoRecord(t *testing.T) {
	for _, actor := range []core.Actor{"blind", "reads-other"} {
		t.Run(string(actor), func(t *testing.T) {
			_, mutations := acceptedMutations(t)
			for _, m := range mutations {
				out, obj := m.run(actor)
				if want := core.Accepted(m.version); out != want {
					t.Errorf("%s: outcome %+v, want %+v", m.name, out, want)
				}
				if obj != nil {
					t.Errorf("%s: record returned: attributes=%v relationships=%v canonical_events=%+v audit_records=%+v",
						m.name, obj.Attributes, obj.Relationships, obj.CanonicalEvents, obj.AuditRecords)
				}
			}
		})
	}
}

func TestAcceptedOutcomeWithReadAuthorityMatchesRead(t *testing.T) {
	r, mutations := acceptedMutations(t)
	for _, m := range mutations {
		out, obj := m.run("reader")
		if want := core.Accepted(m.version); out != want || obj == nil {
			t.Fatalf("%s: %+v %v", m.name, out, obj)
		}
		readOut, read := r.Read(context("reader", core.ActionRead), obj.CanonicalID)
		got, _ := json.Marshal(obj)
		want, _ := json.Marshal(read)
		if readOut.Kind != core.OutcomeAccepted || string(got) != string(want) {
			t.Fatalf("%s: returned record differs from Read\n got %s\nwant %s", m.name, got, want)
		}
		obj.Attributes["secret"] = "tampered"
		if again, _ := r.Inspect(obj.CanonicalID); again.Attributes["secret"] == "tampered" {
			t.Fatalf("%s: result aliases stored record", m.name)
		}
	}
}
