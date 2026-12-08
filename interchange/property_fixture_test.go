// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/events"
	"github.com/governedobjects/governed-objects-go/replay"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

// caseType has an initial state that is not listed first, a closed set of
// relationship types and a lifecycle with a terminal state.
func caseType() types.PortableType {
	return types.PortableType{
		Identity: "check.case", Version: "1",
		Fields:          map[string]types.FieldKind{"title": types.FieldString, "amount": types.FieldDecimal, "phase": types.FieldLifecycle},
		LifecycleStates: []string{"active", "draft", "done"}, InitialState: "draft",
		Transitions:       [][2]string{{"draft", "active"}, {"active", "draft"}, {"active", "done"}},
		RelationshipTypes: []string{"depends_on", "owned_by"},
	}
}

var writes = []auth.Capability{auth.CapCreate, auth.CapUpdate, auth.CapTransition, auth.CapAddRelationship, auth.CapRemoveRelationship}

func caseGrants() map[core.Actor]auth.Grants {
	return map[core.Actor]auth.Grants{
		"owner":    {AllTypes: append([]auth.Capability{auth.CapRead, auth.CapImport}, writes...)},
		"blind":    {AllTypes: writes},
		"reader":   {AllTypes: []auth.Capability{auth.CapRead}},
		"stranger": {},
	}
}

func caseGovernance(reference core.GovernanceReference) map[types.Binding]core.GovernanceReference {
	return map[types.Binding]core.GovernanceReference{caseType().Binding(): reference}
}

func caseRuntime(t testing.TB, reference core.GovernanceReference) (*runtime.Runtime, *store.MemoryStore) {
	t.Helper()
	s := store.NewMemoryStore()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(caseGrants()))
	if err := r.RegisterPortableType(caseType()); err != nil {
		t.Fatal(err)
	}
	r.SetGovernance(caseGovernance(reference))
	return r, s
}

// canonicalDump is every canonical component of every object plus the import
// records and the event counter. Operational evidence is left out.
func canonicalDump(t testing.TB, s *store.MemoryStore) string {
	t.Helper()
	all := map[core.CanonicalIdentity]*store.ObjectRecord{}
	for id, obj := range s.All() {
		c := obj.Clone()
		c.AuditRecords = nil
		all[id] = c
	}
	sequence, _ := s.Counters()
	raw, err := json.Marshal(struct {
		Objects  map[core.CanonicalIdentity]*store.ObjectRecord
		Imports  []store.ImportRecord
		Sequence int64
	}{all, s.Imports(), sequence})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// validObject states P5 and P7 for one stored object: it is in a declared
// state reached from the initial state by declared transitions, its
// relationships have declared types and belong to it, and replaying its
// history reproduces it.
func validObject(t testing.TB, r *runtime.Runtime, obj *store.ObjectRecord) {
	t.Helper()
	d := caseType()
	if obj.TypeIdentity != d.Identity || obj.TypeVersion != d.Version {
		t.Fatalf("object bound to %s@%s", obj.TypeIdentity, obj.TypeVersion)
	}
	if err := d.ValidateCreateState(obj.Attributes); err != nil {
		t.Fatal("state is not valid for the type:", err)
	}
	if len(obj.CanonicalEvents) == 0 || obj.CanonicalEvents[0].Kind != events.KindCreated {
		t.Fatal("history does not start with creation")
	}
	state := ""
	present := map[core.Relationship]bool{}
	tokens := map[core.ObjectVersion]bool{}
	for i, e := range obj.CanonicalEvents {
		if e.CanonicalID != obj.CanonicalID || e.TypeIdentity != d.Identity || e.TypeVersion != d.Version {
			t.Fatalf("event %d belongs elsewhere", i)
		}
		if e.ResultingVersion <= 0 || tokens[e.ResultingVersion] {
			t.Fatalf("event %d reuses or lacks an Object Version", i)
		}
		tokens[e.ResultingVersion] = true
		switch e.Kind {
		case events.KindCreated:
			if i != 0 || e.PostImage["phase"] != d.CreationState() {
				t.Fatalf("event %d: creation in state %q", i, e.PostImage["phase"])
			}
			state = e.PostImage["phase"]
		case events.KindStateUpdated:
			if e.PostImage["phase"] != state {
				t.Fatalf("event %d: update moves the lifecycle", i)
			}
		case events.KindLifecycleTransition:
			if !d.TransitionPermitted(state, e.PostImage["phase"]) {
				t.Fatalf("event %d: undeclared transition %q -> %q", i, state, e.PostImage["phase"])
			}
			state = e.PostImage["phase"]
		case events.KindRelationshipAdded, events.KindRelationshipRemoved:
			rel := core.Relationship{Source: obj.CanonicalID, Type: core.RelationshipType(e.Payload["relationship_type"]), Target: core.CanonicalIdentity(e.Payload["target"])}
			added := e.Kind == events.KindRelationshipAdded
			if !d.RelationshipTypeAllowed(rel.Type) || rel.Target == "" || present[rel] == added {
				t.Fatalf("event %d: invalid relationship effect %v", i, rel)
			}
			if added {
				present[rel] = true
			} else {
				delete(present, rel)
			}
		default:
			t.Fatalf("event %d: kind %q", i, e.Kind)
		}
	}
	if state != obj.Attributes["phase"] {
		t.Fatal("state differs from history")
	}
	if len(obj.Relationships) != len(present) {
		t.Fatal("relationships differ from history")
	}
	for _, rel := range obj.Relationships {
		if rel.Source != obj.CanonicalID || !present[rel] {
			t.Fatalf("relationship %v is not owned or not in history", rel)
		}
	}
	folded, err := replay.Reconstruct(obj.CanonicalEvents, r)
	if err != nil {
		t.Fatal("history does not replay:", err)
	}
	if folded.ObjectVersion != obj.ObjectVersion || !maps.Equal(folded.Attributes, obj.Attributes) || !slices.Equal(folded.Relationships, obj.Relationships) {
		t.Fatal("replay differs from the stored object")
	}
}
