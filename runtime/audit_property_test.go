// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/events"
	"github.com/governedobjects/governed-objects-go/store"
)

// P3: no record handed to a caller carries operational audit evidence
// (EVT-SEPARATE-001, AUTH-QUERY-001), whatever put it on the stored object.
func TestP3ReturnedRecordsCarryNoAuditRecords(t *testing.T) {
	r, s, p, _ := setup(t)
	create(t, r, p)
	r.Read(context("outsider", core.ActionRead), "frame")
	r.UpdateState(context("operator", core.ActionUpdate, 99), "frame", p, map[string]string{"signal": "#x"})
	// A record written through the trusted store surface.
	stored, _ := s.Get("frame")
	stored.AuditRecords = append(stored.AuditRecords, events.AuditRecord{Kind: "host_written", CanonicalID: "frame", Detail: "actor \"other\""})
	s.Put(stored)

	edge := core.Relationship{Source: "frame", Type: "links", Target: "elsewhere"}
	for _, step := range []struct {
		name string
		run  func() (core.Outcome, *store.ObjectRecord)
	}{
		{"read", func() (core.Outcome, *store.ObjectRecord) {
			return r.Read(context("observer", core.ActionRead), "frame")
		}},
		{"update", func() (core.Outcome, *store.ObjectRecord) {
			return r.UpdateState(context("operator", core.ActionUpdate), "frame", p, map[string]string{"signal": "#next"})
		}},
		{"relationship-add", func() (core.Outcome, *store.ObjectRecord) {
			return r.AddRelationship(context("operator", core.ActionAddRelationship), "frame", edge)
		}},
		{"no-op-add", func() (core.Outcome, *store.ObjectRecord) {
			return r.AddRelationship(context("operator", core.ActionAddRelationship), "frame", edge)
		}},
		{"relationship-remove", func() (core.Outcome, *store.ObjectRecord) {
			return r.RemoveRelationship(context("operator", core.ActionRemoveRelationship), "frame", edge)
		}},
		{"no-op-remove", func() (core.Outcome, *store.ObjectRecord) {
			return r.RemoveRelationship(context("operator", core.ActionRemoveRelationship), "frame", edge)
		}},
		{"conflict", func() (core.Outcome, *store.ObjectRecord) {
			return r.UpdateState(context("operator", core.ActionUpdate, 99), "frame", p, map[string]string{"signal": "#x"})
		}},
		{"invalid", func() (core.Outcome, *store.ObjectRecord) {
			return r.UpdateState(context("operator", core.ActionUpdate), "frame", p, map[string]string{"signal": "bad"})
		}},
		{"transition", func() (core.Outcome, *store.ObjectRecord) {
			return r.TransitionLifecycle(context("operator", core.ActionTransition), "frame", p, "sent")
		}},
		{"create", func() (core.Outcome, *store.ObjectRecord) {
			return r.CreateObject(context("operator", core.ActionCreate), "second", p, map[string]string{"signal": "#a", "phase": "idle"})
		}},
	} {
		_, obj := step.run()
		if obj != nil && len(obj.AuditRecords) != 0 {
			t.Errorf("%s: returned record carries %d audit records", step.name, len(obj.AuditRecords))
		}
	}
}

// P11: requests that are not accepted do not make an object, and therefore
// every later read of it, grow.
func TestP11RejectedRequestsDoNotGrowObjects(t *testing.T) {
	r, s, p, _ := setup(t)
	create(t, r, p)
	for i := 0; i < 5000; i++ {
		r.Read(context("outsider", core.ActionRead), "frame")
		r.UpdateState(context("outsider", core.ActionUpdate), "frame", p, map[string]string{"signal": "#x"})
		r.UpdateState(context("operator", core.ActionUpdate, 99), "frame", p, map[string]string{"signal": "#x"})
	}
	stored, _ := s.Get("frame")
	if n := len(stored.AuditRecords); n != 0 {
		t.Fatalf("stored object holds %d audit records after rejected requests", n)
	}
}
