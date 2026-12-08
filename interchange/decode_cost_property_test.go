// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"encoding/json"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
)

// allocated is the number of bytes f allocates: a count of the work done, which
// does not depend on how fast or how busy the machine is.
func allocated(f func()) uint64 {
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	f()
	goruntime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// The refusal class and limit names are written out so that this test states
// the defaults independently of the names the runtime gives them.
func TestP11DecodeArtifactRefusesCostlyTextBeforeBuildingIt(t *testing.T) {
	const size = 32 << 20
	repeated := func(item string, n int) string { return "[" + strings.Repeat(item+",", n-1) + item + "]" }
	for _, tc := range []struct{ name, text, limit string }{
		{"empty-objects", repeated("{}", (size-2)/3), "MaxArtifactContainers"},
		{"numbers", repeated("1", (size-2)/2), "MaxArtifactValues"},
		{"one-member-objects", repeated(`{"a":0}`, (size-2)/8), "MaxArtifactContainers"},
		// the array and two million numbers
		{"one-value-over", repeated("0", 2_000_000), "MaxArtifactValues"},
		// the outer list and half a million lists
		{"one-container-over", repeated("[]", 500_000), "MaxArtifactContainers"},
		{"nested-too-deeply", strings.Repeat("[", 65) + strings.Repeat("]", 65), "MaxArtifactDepth"},
		{"too-long", strings.Repeat(" ", size) + "1", "MaxBundleBytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.text)
			var refusal *runtime.ImportRefusal
			cost := allocated(func() { _, refusal = interchange.DecodeArtifact(data) })
			if refusal == nil || refusal.Code != "IMPORT_LIMIT_EXCEEDED" || !strings.Contains(refusal.Message, tc.limit) {
				t.Errorf("want a %s refusal, got %.200v", tc.limit, refusal)
			} else if !strings.Contains(refusal.Message, "DecodeArtifactWithin") {
				t.Errorf("the refusal does not say how a host raises the limit: %s", refusal.Message)
			}
			if cost > 1<<20 {
				t.Errorf("refusing %d bytes allocated %d", len(data), cost)
			}
		})
	}
	for _, within := range []string{repeated("0", 1_999_999), repeated("{}", 499_999), strings.Repeat("[", 64) + strings.Repeat("]", 64)} {
		if _, refusal := interchange.DecodeArtifact([]byte(within)); refusal == nil || refusal.Code == "IMPORT_LIMIT_EXCEEDED" {
			t.Errorf("text within the defaults was refused as over a limit: %.200v", refusal)
		}
	}
}

// The default decoder limits admit the artifact of the largest object the
// default count limits allow, with every member Export writes.
func TestP11DefaultDecoderLimitsAdmitTheLargestObject(t *testing.T) {
	d := caseType()
	ref, rev, actor, at := "rules-1", runtime.SpecRevisionDraft22, "owner", "2026-01-02T03:04:05.123456789Z"
	state := map[string]string{"title": "t", "amount": "1", "phase": "draft"}
	o := runtime.ImportObject{CanonicalIdentity: "big", TypeIdentity: string(d.Identity), TypeVersion: "1", GovernanceReference: &ref, AcceptedState: state, CurrentObjectVersion: "100000"}
	for p := 1; p <= 100_000; p++ {
		e := runtime.ImportEntry{Position: p, TypeIdentity: string(d.Identity), TypeVersion: "1", ResultingObjectVersion: strconv.Itoa(p), Evidence: runtime.ImportEvidence{Actor: &actor, AcceptedAt: &at}}
		if p == 1 {
			e.Effect, e.PostImage, e.HasBaseline = runtime.EffectCreate, state, true
		} else {
			rel := runtime.ImportRelationship{Source: "big", Type: "depends_on", Target: "t" + strconv.Itoa(p)}
			e.Effect, e.Relationship = runtime.EffectRelationshipAdd, &rel
			o.Relationships = append(o.Relationships, rel)
		}
		o.History = append(o.History, e)
	}
	r, _ := caseRuntime(t, "rules-1")
	owner := func(a core.Action) core.OperationContext { return core.OperationContext{Actor: "owner", Action: a} }
	b := runtime.ImportBundle{Objects: []runtime.ImportObject{o}, SpecRevision: &rev, HistoryCompleteness: runtime.ImportHistoryCompleteness, HistoryPositionModel: runtime.ImportHistoryPositionModel, GovernanceReferenceModel: runtime.ImportGovernanceReferenceModel}
	if _, refusal := r.ImportBundle(owner(core.ActionImport), b, runtime.ImportProvenance{}); refusal != nil {
		t.Fatal(refusal)
	}
	out, err := interchange.Export(r, interchange.Request{Actor: "owner", Identities: []core.CanonicalIdentity{"big"}, IncludeTimestamps: true})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, refusal := interchange.DecodeArtifact(raw); refusal != nil {
		t.Fatalf("%d bytes: %v", len(raw), refusal)
	}
}
