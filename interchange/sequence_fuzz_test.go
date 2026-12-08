// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"errors"
	"math/rand"
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
)

var (
	sequenceActors  = []core.Actor{"owner", "blind", "reader", "stranger"}
	sequenceActions = []core.Action{core.ActionCreate, core.ActionRead, core.ActionUpdate, core.ActionTransition, core.ActionAddRelationship, core.ActionRemoveRelationship}
	sequenceIDs     = []core.CanonicalIdentity{"left", "right"}
)

const (
	stepExport = iota + 6
	stepRestore
	stepGovernance
	stepKinds
)

type world struct {
	t         testing.TB
	r         *runtime.Runtime
	s         *store.MemoryStore
	reference core.GovernanceReference
	restored  map[core.CanonicalIdentity]bool // the model's own record
}

func (w *world) grants(actor core.Actor, action core.Action) bool {
	return auth.NewGrantAuthorizer(caseGrants()).Allowed(actor, action, caseType().Identity)
}

// governed reports whether governance still permits operations on the object:
// a restored object's reference must resolve; local objects are not rechecked.
func (w *world) governed(id core.CanonicalIdentity) bool {
	obj, ok := w.s.Get(id)
	return ok && (!w.restored[id] || obj.GovernanceReference == w.reference)
}

func (w *world) call(action core.Action, actor core.Actor, id core.CanonicalIdentity, p byte, expected *core.ObjectVersion) (core.Outcome, *store.ObjectRecord) {
	b := caseType().Binding()
	ctx := core.OperationContext{Actor: actor, Action: action, ExpectedVersion: expected}
	rel := core.Relationship{Source: id, Type: core.RelationshipType([]string{"depends_on", "owned_by", "undeclared"}[p%3]), Target: sequenceIDs[(p/3)%2]}
	switch action {
	case core.ActionCreate:
		return w.r.CreateObject(ctx, id, b, map[string]string{"title": "t", "amount": []string{"1", "x"}[p%7/6], "phase": []string{"draft", "draft", "done"}[p%3]})
	case core.ActionRead:
		return w.r.Read(ctx, id)
	case core.ActionUpdate:
		return w.r.UpdateState(ctx, id, b, map[string]string{[]string{"title", "amount", "phase"}[p%3]: []string{"2", "3.5", "word", "done"}[(p/3)%4]})
	case core.ActionTransition:
		return w.r.TransitionLifecycle(ctx, id, b, []string{"active", "draft", "done", "nowhere"}[p%4])
	case core.ActionAddRelationship:
		return w.r.AddRelationship(ctx, id, rel)
	default:
		return w.r.RemoveRelationship(ctx, id, rel)
	}
}

// operation runs one governed call and checks P1, P3, P4, P6, P7 and P8.
func (w *world) operation(action core.Action, actor core.Actor, id core.CanonicalIdentity, p byte) {
	t := w.t
	before, existed := w.r.Inspect(id)
	dump := canonicalDump(t, w.s)
	var expected *core.ObjectVersion
	if existed && action != core.ActionCreate && p >= 128 {
		v := before.ObjectVersion
		if p >= 192 {
			v += 7
		}
		expected = &v
	}
	reads := w.grants(actor, core.ActionRead)
	allowed := w.grants(actor, action) && (!existed || action == core.ActionCreate || w.governed(id))

	out, record := w.call(action, actor, id, p, expected)
	after, exists := w.r.Inspect(id)

	if record != nil {
		if !reads || !w.governed(id) {
			t.Fatalf("%s by %s returned a record without read authority", action, actor)
		}
		if len(record.AuditRecords) != 0 {
			t.Fatalf("%s by %s returned audit records", action, actor)
		}
	}
	if out.Kind != core.OutcomeAccepted {
		if canonicalDump(t, w.s) != dump {
			t.Fatalf("%s by %s: %+v changed canonical content", action, actor, out)
		}
		if !reads && out.Version != 0 {
			t.Fatalf("%s by %s: rejection discloses version %d", action, actor, out.Version)
		}
	} else {
		if !allowed {
			t.Fatalf("%s by %s on %s accepted without effective authority", action, actor, id)
		}
		if expected != nil && *expected != before.ObjectVersion && action != core.ActionRead {
			t.Fatal("stale change accepted")
		}
		switch {
		case !existed:
			if action != core.ActionCreate || len(after.CanonicalEvents) != 1 {
				t.Fatalf("%s accepted on an absent object", action)
			}
		case after.ObjectVersion == before.ObjectVersion:
			if canonicalDump(t, w.s) != dump {
				t.Fatalf("%s: change without a new Object Version", action)
			}
		default:
			if action == core.ActionRead || len(after.CanonicalEvents) != len(before.CanonicalEvents)+1 || after.ObjectVersion <= before.ObjectVersion {
				t.Fatalf("%s: history %d -> %d, version %d -> %d", action, len(before.CanonicalEvents), len(after.CanonicalEvents), before.ObjectVersion, after.ObjectVersion)
			}
		}
	}
	if exists {
		validObject(t, w.r, after)
	}
	// P4: for a requester with no authority the outcome ignores hidden state.
	if actor == "stranger" {
		guess := core.ObjectVersion(1)
		for _, v := range []*core.ObjectVersion{nil, &guess} {
			for _, q := range []byte{p, p + 1, p + 3} {
				again, record := w.call(action, actor, id, q, v)
				if again != out || record != nil {
					t.Fatalf("%s: unauthorized outcome varies: %+v / %+v", action, out, again)
				}
			}
		}
	}
}

func (w *world) export(actor core.Actor) (*interchange.Bundle, []core.CanonicalIdentity) {
	t := w.t
	var ids []core.CanonicalIdentity
	exportable := w.grants(actor, core.ActionRead)
	for _, id := range sequenceIDs {
		if obj, ok := w.s.Get(id); ok {
			ids = append(ids, id)
			exportable = exportable && w.governed(id) && obj.GovernanceReference != ""
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	dump := canonicalDump(t, w.s)
	bundle, err := interchange.Export(w.r, interchange.Request{Actor: actor, Identities: ids})
	if canonicalDump(t, w.s) != dump {
		t.Fatal("export changed canonical content")
	}
	if !exportable {
		var refusal *interchange.Refusal
		if bundle != nil || !errors.As(err, &refusal) {
			t.Fatalf("export by %s was not refused", actor)
		}
		return nil, nil
	}
	if err != nil {
		t.Fatal(err)
	}
	w.closedExport(actor, ids, bundle)
	return bundle, ids
}

// closedExport states P9: the same selection exports as closed exactly when
// every current relationship target is in it.
func (w *world) closedExport(actor core.Actor, ids []core.CanonicalIdentity, open *interchange.Bundle) {
	t := w.t
	included := map[string]bool{}
	for _, o := range open.Objects {
		included[o.CanonicalIdentity] = true
	}
	closed := true
	for _, o := range open.Objects {
		for _, rel := range o.Relationships {
			closed = closed && included[rel.Target]
		}
	}
	bundle, err := interchange.Export(w.r, interchange.Request{Actor: actor, Identities: ids, Closed: true})
	var refusal *interchange.Refusal
	if closed && (err != nil || !bundle.Manifest.Closed) {
		t.Fatal("closed selection refused:", err)
	}
	if !closed && (bundle != nil || !errors.As(err, &refusal) || refusal.Code != runtime.ImportBundleClosureViolated) {
		t.Fatal("open selection exported as closed:", err)
	}
}

// restore hands every object to a fresh runtime and continues there.
func (w *world) restore() {
	t := w.t
	bundle, ids := w.export("owner")
	if bundle == nil {
		return
	}
	s := semantic(t.(*testing.T), bundle)
	r, st := caseRuntime(t, w.reference)
	resolves := true
	for _, id := range ids {
		obj, _ := w.s.Get(id)
		resolves = resolves && obj.GovernanceReference == w.reference
	}
	_, refusal := r.ImportBundle(core.OperationContext{Actor: "owner", Action: core.ActionImport}, s, runtime.ImportProvenance{})
	if !resolves {
		// A local object can carry an earlier reference; it does not restore.
		if refusal == nil || refusal.Code != runtime.ImportUnresolvedGovernance || len(st.All()) != 0 {
			t.Fatal("unresolved reference restored:", refusal)
		}
		return
	}
	if refusal != nil {
		t.Fatal("own export refused:", refusal)
	}
	for _, id := range ids {
		a, _ := w.r.Inspect(id)
		b, _ := r.Inspect(id)
		if a.ObjectVersion != b.ObjectVersion || len(a.CanonicalEvents) != len(b.CanonicalEvents) {
			t.Fatal("restoration added or changed a revision")
		}
		validObject(t, r, b)
	}
	w.r, w.s = r, st
	for _, id := range ids {
		w.restored[id] = true
	}
	for id := range w.restored {
		if _, ok := st.Get(id); !ok {
			delete(w.restored, id)
		}
	}
}

func runSequence(t *testing.T, steps []byte) {
	r, s := caseRuntime(t, "rules-1")
	w := &world{t: t, r: r, s: s, reference: "rules-1", restored: map[core.CanonicalIdentity]bool{}}
	for i := 0; i+2 < len(steps) && i < 3*64; i += 3 {
		kind, actor, id, p := int(steps[i])%stepKinds, sequenceActors[int(steps[i+1])%len(sequenceActors)], sequenceIDs[int(steps[i+1]/16)%2], steps[i+2]
		switch kind {
		case stepExport:
			w.export(actor)
		case stepRestore:
			w.restore()
		case stepGovernance:
			w.reference = []core.GovernanceReference{"rules-1", "rules-2"}[p%4/3]
			w.r.SetGovernance(caseGovernance(w.reference))
		default:
			w.operation(sequenceActions[kind], actor, id, p)
		}
	}
	seen := map[int64]bool{}
	for _, obj := range w.s.All() {
		last := int64(0)
		for _, e := range obj.CanonicalEvents {
			if seen[e.Sequence] || e.Sequence <= last {
				t.Fatal("event sequence duplicated or out of order")
			}
			seen[e.Sequence], last = true, e.Sequence
		}
	}
}

// sequenceSeeds are steps of (operation, actor and object, parameter).
var sequenceSeeds = [][]byte{
	// create, change, relate, transition, export, restore, change again
	{0, 0, 0, 2, 0, 3, 4, 0, 0, 3, 0, 0, 6, 0, 0, 7, 0, 0, 2, 0, 6, 1, 2, 0},
	// accepted changes and no-ops by a writer that cannot read
	{0, 1, 0, 4, 1, 0, 4, 1, 0, 5, 1, 1, 2, 1, 0, 1, 1, 0},
	// rejected requests by a stranger and a reader, then reads
	{0, 0, 0, 1, 3, 0, 2, 3, 0, 4, 2, 0, 1, 2, 0, 1, 0, 0},
	// governance changes under local objects, which carry on
	{0, 0, 0, 8, 0, 3, 1, 0, 0, 2, 0, 0, 3, 1, 0, 6, 0, 0},
	// governance stops resolving after a restore
	{0, 0, 0, 7, 0, 0, 8, 0, 3, 1, 0, 0, 2, 0, 0, 3, 1, 0, 6, 0, 0, 8, 0, 0, 1, 0, 0},
}

// FuzzOperationSequence (P1, P3, P4, P6, P7, P8, P9): after every step of a
// generated sequence by several actors the invariants hold.
func FuzzOperationSequence(f *testing.F) {
	for _, seed := range sequenceSeeds {
		f.Add(seed)
	}
	f.Fuzz(runSequence)
}

// The same invariants over a fixed set of generated sequences, so the default
// test run covers more than the seeds.
func TestP7GeneratedOperationSequences(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	for n := 0; n < 300; n++ {
		steps := make([]byte, 3*40)
		random.Read(steps)
		steps[0], steps[1] = 0, 0
		runSequence(t, steps)
		if t.Failed() {
			return
		}
	}
}
