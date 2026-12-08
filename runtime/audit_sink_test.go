// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/events"
	"github.com/governedobjects/governed-objects-go/runtime"
)

type recorder []events.AuditRecord

func (r *recorder) Record(rec events.AuditRecord) { *r = append(*r, rec) }

// P11: however many requests are rejected, and whatever text they carry, what
// the default sink retains stays within its documented bounds.
func TestP11DefaultAuditSinkIsBounded(t *testing.T) {
	r, s, p, _ := setup(t)
	create(t, r, p)
	huge := strings.Repeat("é", 4000)
	const attempts = runtime.DefaultAuditCapacity + 200
	for i := 0; i < attempts; i++ {
		r.Read(context("outsider", core.ActionRead), "frame")
		r.UpdateState(context("operator", core.ActionUpdate), "frame", p, map[string]string{huge: "x"})
	}
	records := r.AuditRecords()
	if len(records) != runtime.DefaultAuditCapacity {
		t.Fatalf("retained %d records", len(records))
	}
	for i, rec := range records {
		if len(rec.Detail) > runtime.MaxAuditDetailBytes || !utf8.ValidString(rec.Detail) {
			t.Fatalf("record %d detail is %d bytes", i, len(rec.Detail))
		}
		if i > 0 && rec.Sequence != records[i-1].Sequence+1 {
			t.Fatal("not the most recent records in order")
		}
	}
	if _, total := s.Counters(); records[len(records)-1].Sequence != total || total != 2*attempts {
		t.Fatal("newest record missing")
	}
}

func TestP11AuditRingSizeAndHostSink(t *testing.T) {
	for _, capacity := range []int{-1, 0, 1, 3} {
		ring := runtime.NewAuditRing(capacity)
		for i := 1; i <= 7; i++ {
			ring.Record(events.AuditRecord{Sequence: int64(i)})
		}
		got := ring.Records()
		if len(got) != max(capacity, 0) || (len(got) > 0 && got[len(got)-1].Sequence != 7) {
			t.Fatalf("capacity %d retained %+v", capacity, got)
		}
	}
	r, _, p, _ := setup(t)
	create(t, r, p)
	var host recorder
	r.SetAuditSink(&host)
	r.Read(context("outsider", core.ActionRead), "frame")
	if len(host) != 1 || host[0].Kind != "denied_read" || host[0].CanonicalID != "frame" || r.AuditRecords() != nil {
		t.Fatalf("host sink: %+v", host)
	}
	r.SetAuditSink(nil)
	r.Read(context("outsider", core.ActionRead), "frame")
	if len(host) != 1 || len(r.AuditRecords()) != 1 {
		t.Fatal("default sink not restored")
	}
	// Returned and inspected records stay free of audit content.
	if obj, ok := r.Inspect("frame"); !ok || obj.AuditRecords != nil {
		t.Fatal("inspected record carries audit records")
	}
	if obj, ok := r.Inspect("nowhere"); ok || obj != nil {
		t.Fatal("absent object inspected")
	}
}

// P3, P7: a multi-object read is the same governed read for each object, and
// returns nothing unless every one is accepted.
func TestP3ReadAllIsAllOrNothing(t *testing.T) {
	r, _, p, m := setup(t)
	create(t, r, p)
	out, obj := r.CreateObject(context("operator", core.ActionCreate), "marker", m, map[string]string{"label": "point", "value": "1"})
	accepted(t, out, obj)
	ids := []core.CanonicalIdentity{"marker", "frame"}
	got, records, failed := r.ReadAll(context("observer", core.ActionRead), ids)
	if got.Kind != core.OutcomeAccepted || failed != "" || len(records) != 2 || records[0].CanonicalID != "marker" || records[1].CanonicalID != "frame" {
		t.Fatal(got, failed, records)
	}
	records[1].Attributes["signal"] = "#tampered"
	if again, _ := r.Inspect("frame"); again.Attributes["signal"] == "#tampered" {
		t.Fatal("result aliases stored record")
	}
	for name, c := range map[string]struct {
		actor core.Actor
		ids   []core.CanonicalIdentity
		kind  core.OutcomeKind
		at    core.CanonicalIdentity
	}{
		"unauthorized": {"outsider", ids, core.OutcomeDenied, "marker"},
		"absent":       {"observer", []core.CanonicalIdentity{"frame", "nowhere"}, core.OutcomeInvalid, "nowhere"},
	} {
		got, records, failed := r.ReadAll(context(c.actor, core.ActionRead), c.ids)
		if got.Kind != c.kind || got.Version != 0 || records != nil || failed != c.at {
			t.Error(name, got, records, failed)
		}
	}
}
