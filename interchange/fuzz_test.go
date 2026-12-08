// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
)

// exportedCase is a valid two-object bundle covering every effect kind.
func exportedCase(t testing.TB) *interchange.Bundle {
	t.Helper()
	r, _ := caseRuntime(t, "rules-1")
	b := caseType().Binding()
	owner := func(a core.Action) core.OperationContext { return core.OperationContext{Actor: "owner", Action: a} }
	for _, id := range []core.CanonicalIdentity{"left", "right"} {
		out, _ := r.CreateObject(owner(core.ActionCreate), id, b, map[string]string{"title": "t", "amount": "1.50", "phase": "draft"})
		if out.Kind != core.OutcomeAccepted {
			t.Fatal(out)
		}
	}
	edge := core.Relationship{Source: "left", Type: "depends_on", Target: "right"}
	r.UpdateState(owner(core.ActionUpdate), "left", b, map[string]string{"title": "u"})
	r.TransitionLifecycle(owner(core.ActionTransition), "left", b, "active")
	r.AddRelationship(owner(core.ActionAddRelationship), "left", edge)
	r.RemoveRelationship(owner(core.ActionRemoveRelationship), "left", edge)
	r.AddRelationship(owner(core.ActionAddRelationship), "left", edge)
	r.TransitionLifecycle(owner(core.ActionTransition), "left", b, "done")
	bundle, err := interchange.Export(r, interchange.Request{Actor: "owner", Identities: []core.CanonicalIdentity{"left", "right"}, Closed: true, IncludeTimestamps: true, SourceImplementation: "seed"})
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

// importsWholeOrNotAtAll states P5 and P9 for one import attempt.
func importsWholeOrNotAtAll(t testing.TB, bundle runtime.ImportBundle) {
	t.Helper()
	r, s := caseRuntime(t, "rules-1")
	empty := canonicalDump(t, s)
	result, refusal := r.ImportBundle(core.OperationContext{Actor: "owner", Action: core.ActionImport}, bundle, runtime.ImportProvenance{})
	if refusal != nil {
		if result != nil || refusal.Code == "" || canonicalDump(t, s) != empty {
			t.Fatalf("refused import had effects: %v", refusal)
		}
		return
	}
	if len(s.All()) != len(bundle.Objects) || len(result.Identities) != len(bundle.Objects) {
		t.Fatal("accepted import did not restore every object")
	}
	for _, source := range bundle.Objects {
		obj, ok := r.Inspect(core.CanonicalIdentity(source.CanonicalIdentity))
		if !ok {
			t.Fatal("accepted object is absent")
		}
		validObject(t, r, obj)
		if obj.GovernanceReference != "rules-1" {
			t.Fatal("restored under an unconfigured reference")
		}
		// Restoration adds no revision (PRC-NOREV-001).
		if len(obj.CanonicalEvents) != len(source.History) || strconv.FormatInt(int64(obj.ObjectVersion), 10) != source.CurrentObjectVersion {
			t.Fatal("restoration added or changed a revision")
		}
		tokens := map[int]string{}
		for _, e := range source.History {
			tokens[e.Position] = e.ResultingObjectVersion
		}
		for i, e := range obj.CanonicalEvents {
			if strconv.FormatInt(int64(e.ResultingVersion), 10) != tokens[i+1] {
				t.Fatalf("position %d token changed", i+1)
			}
		}
	}
}

// FuzzDecodeArtifact (P5, P9, P11): arbitrary artifact bytes never panic, what
// decodes was valid UTF-8, holds no character the text did not write, and
// imports whole as valid objects or not at all; and the text and import
// limits hold at the input's own size and shape.
func FuzzDecodeArtifact(f *testing.F) {
	raw, err := json.Marshal(exportedCase(f))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Fuzz(func(t *testing.T, data []byte) {
		artifactLimitHolds(t, data)
		bundle, refusal := interchange.DecodeArtifact(data)
		if refusal != nil {
			if bundle != nil || refusal.Code == "" {
				t.Fatal("refusal with content or without a class")
			}
			return
		}
		keptAsWritten(t, data, *bundle)
		importsWholeOrNotAtAll(t, *bundle)
		limitsHoldAtTheBoundary(t, *bundle)
	})
}

// FuzzImportBundle (P5, P9, P11): the semantic import API, which callers can
// reach without the artifact decoder, holds the same properties. Every input is
// also imported with each limit at its own size and one below it. The input is
// the native JSON form of runtime.ImportBundle.
func FuzzImportBundle(f *testing.F) {
	raw, err := json.Marshal(exportedCase(f))
	if err != nil {
		f.Fatal(err)
	}
	decoded, refusal := interchange.DecodeArtifact(raw)
	if refusal != nil {
		f.Fatal(refusal)
	}
	native, err := json.Marshal(decoded)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(native)
	f.Fuzz(func(t *testing.T, data []byte) {
		var bundle runtime.ImportBundle
		if json.Unmarshal(data, &bundle) != nil {
			return
		}
		importsWholeOrNotAtAll(t, bundle)
		limitsHoldAtTheBoundary(t, bundle)
	})
}
