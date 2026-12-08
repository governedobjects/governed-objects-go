// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/internal/testtypes"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

func governanceFor(b types.Binding) map[types.Binding]core.GovernanceReference {
	return map[types.Binding]core.GovernanceReference{b: "rules-1"}
}

type governedCall struct {
	name string
	run  func(core.Actor, *int64) (core.Outcome, *store.ObjectRecord)
}

// restarted rebuilds a runtime over a surviving store.
func restarted(t *testing.T, s *store.MemoryStore) *runtime.Runtime {
	t.Helper()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{
		"operator":     {AllTypes: []auth.Capability{auth.CapCreate, auth.CapRead, auth.CapUpdate, auth.CapTransition, auth.CapAddRelationship, auth.CapRemoveRelationship, auth.CapImport}},
		"blind-writer": {AllTypes: []auth.Capability{auth.CapUpdate, auth.CapTransition, auth.CapAddRelationship, auth.CapRemoveRelationship}},
	}))
	p, pb := testtypes.Probe()
	if err := r.RegisterType(p, pb); err != nil {
		t.Fatal(err)
	}
	return r
}

// governedCalls lists every operation on an existing object, accepted no-ops
// included, with a request that is otherwise acceptable.
func governedCalls(r *runtime.Runtime, id core.CanonicalIdentity, b types.Binding) []governedCall {
	present := core.Relationship{Source: id, Type: "links", Target: "present"}
	fresh := core.Relationship{Source: id, Type: "links", Target: "fresh"}
	absent := core.Relationship{Source: id, Type: "links", Target: "absent"}
	with := func(a core.Actor, action core.Action, v *int64) core.OperationContext {
		if v == nil {
			return context(a, action)
		}
		return context(a, action, *v)
	}
	return []governedCall{
		{"read", func(a core.Actor, v *int64) (core.Outcome, *store.ObjectRecord) {
			return r.Read(with(a, core.ActionRead, v), id)
		}},
		{"update", func(a core.Actor, v *int64) (core.Outcome, *store.ObjectRecord) {
			return r.UpdateState(with(a, core.ActionUpdate, v), id, b, map[string]string{"signal": "#next"})
		}},
		{"transition", func(a core.Actor, v *int64) (core.Outcome, *store.ObjectRecord) {
			return r.TransitionLifecycle(with(a, core.ActionTransition, v), id, b, "sent")
		}},
		{"relationship-add", func(a core.Actor, v *int64) (core.Outcome, *store.ObjectRecord) {
			return r.AddRelationship(with(a, core.ActionAddRelationship, v), id, fresh)
		}},
		{"no-op-add", func(a core.Actor, v *int64) (core.Outcome, *store.ObjectRecord) {
			return r.AddRelationship(with(a, core.ActionAddRelationship, v), id, present)
		}},
		{"relationship-remove", func(a core.Actor, v *int64) (core.Outcome, *store.ObjectRecord) {
			return r.RemoveRelationship(with(a, core.ActionRemoveRelationship, v), id, present)
		}},
		{"no-op-remove", func(a core.Actor, v *int64) (core.Outcome, *store.ObjectRecord) {
			return r.RemoveRelationship(with(a, core.ActionRemoveRelationship, v), id, absent)
		}},
	}
}

// restoredCopy restores a one-entry history, so the object carries a
// governance reference as restored content.
func restoredCopy(t *testing.T, r *runtime.Runtime, id string, b types.Binding, reference string) {
	t.Helper()
	restoredAt(t, r, id, b, reference, "1")
}

func restoredAt(t *testing.T, r *runtime.Runtime, id string, b types.Binding, reference, token string) {
	t.Helper()
	revision := runtime.SpecRevisionDraft22
	state := map[string]string{"signal": "#restored", "phase": "idle"}
	_, refusal := r.ImportBundle(context("operator", core.ActionImport), runtime.ImportBundle{
		SpecRevision:             &revision,
		HistoryCompleteness:      runtime.ImportHistoryCompleteness,
		HistoryPositionModel:     runtime.ImportHistoryPositionModel,
		GovernanceReferenceModel: runtime.ImportGovernanceReferenceModel,
		Objects: []runtime.ImportObject{{
			CanonicalIdentity: id, TypeIdentity: string(b.Identity), TypeVersion: string(b.Version),
			GovernanceReference: &reference, AcceptedState: state, CurrentObjectVersion: token,
			History: []runtime.ImportEntry{{Position: 1, Effect: runtime.EffectCreate, TypeIdentity: string(b.Identity), TypeVersion: string(b.Version), ResultingObjectVersion: token, PostImage: state, HasBaseline: true}},
		}},
	}, runtime.ImportProvenance{})
	if refusal != nil {
		t.Fatal(refusal)
	}
}

func rotations() map[string]func(types.Binding) map[types.Binding]core.GovernanceReference {
	return map[string]func(types.Binding) map[types.Binding]core.GovernanceReference{
		"rotated": func(b types.Binding) map[types.Binding]core.GovernanceReference {
			return map[types.Binding]core.GovernanceReference{b: "rules-2"}
		},
		"removed": func(types.Binding) map[types.Binding]core.GovernanceReference { return nil },
	}
}

// P1, P9, P4, P6: once a restored object's governance reference stops resolving, no
// operation on it is accepted (PRC-GOV-001), nothing changes, and the outcome
// does not vary with hidden state.
func TestP1UnresolvedGovernanceRefusesEveryOperation(t *testing.T) {
	for name, after := range rotations() {
		// "after-restart" rebuilds the runtime over the surviving store, which
		// must still know the object was restored.
		for _, runtimeKind := range []string{"same-runtime", "after-restart"} {
			t.Run(name+"/"+runtimeKind, func(t *testing.T) {
				r, s, p, _ := setup(t)
				before := map[types.Binding]core.GovernanceReference{p: "rules-1"}
				r.SetGovernance(before)
				id := core.CanonicalIdentity("frame")
				restoredCopy(t, r, string(id), p, "rules-1")
				out, _ := r.AddRelationship(context("operator", core.ActionAddRelationship), id, core.Relationship{Source: id, Type: "links", Target: "present"})
				if out.Kind != core.OutcomeAccepted {
					t.Fatal(out)
				}
				if runtimeKind == "after-restart" {
					r = restarted(t, s)
				}
				r.SetGovernance(after(p))
				snapshot := canonical(t, s, id)
				events, _ := s.Counters()
				current, stale := int64(out.Version), int64(99)
				for _, call := range governedCalls(r, id, p) {
					for _, actor := range []core.Actor{"operator", "blind-writer", "outsider"} {
						var first core.Outcome
						for i, v := range []*int64{nil, &current, &stale} {
							got, obj := call.run(actor, v)
							if got.Kind == core.OutcomeAccepted || obj != nil {
								t.Errorf("%s by %s: %+v, record returned %v", call.name, actor, got, obj != nil)
							}
							if got.Version != 0 {
								t.Errorf("%s by %s: outcome discloses version %d", call.name, actor, got.Version)
							}
							if i == 0 {
								first = got
							} else if got != first {
								t.Errorf("%s by %s: outcome varies with expected version: %+v / %+v", call.name, actor, first, got)
							}
						}
					}
				}
				if canonical(t, s, id) != snapshot {
					t.Error("refused operations changed the object")
				}
				if n, _ := s.Counters(); n != events {
					t.Error("refused operations allocated events")
				}
				// The same reference resolving again restores operation.
				r.SetGovernance(before)
				if got, _ := r.Read(context("operator", core.ActionRead), id); got.Kind != core.OutcomeAccepted {
					t.Error("read after the reference resolves again:", got)
				}
			})
		}
	}
}

// P1: the recheck is for restored objects (PRC-GOV-001). Objects created in
// this runtime follow the current configuration, so changing or removing a
// type's reference blocks none of their operations.
func TestP1ChangingAReferenceDoesNotBlockLocalObjects(t *testing.T) {
	for name, after := range rotations() {
		t.Run(name, func(t *testing.T) {
			r, s, p, _ := setup(t)
			r.SetGovernance(governanceFor(p))
			create(t, r, p)
			out, _ := r.AddRelationship(context("operator", core.ActionAddRelationship), "frame", core.Relationship{Source: "frame", Type: "links", Target: "present"})
			if out.Kind != core.OutcomeAccepted {
				t.Fatal(out)
			}
			r.SetGovernance(after(p))
			for _, call := range governedCalls(r, "frame", p) {
				if got, obj := call.run("operator", nil); got.Kind != core.OutcomeAccepted || obj == nil {
					t.Errorf("%s: %+v", call.name, got)
				}
			}
			stored, _ := s.Get("frame")
			if stored.GovernanceReference != "rules-1" {
				t.Errorf("recorded reference changed to %q", stored.GovernanceReference)
			}
		})
	}
}
