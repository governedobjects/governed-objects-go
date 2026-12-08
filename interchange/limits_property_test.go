// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
)

// bundleSize is this test's own statement of what each limit counts, written
// from the documentation of runtime.ImportLimits.
func bundleSize(b runtime.ImportBundle) runtime.ImportLimits {
	size := runtime.ImportLimits{MaxObjects: len(b.Objects)}
	bytes := 0
	text := func(values ...string) {
		for _, v := range values {
			bytes += len(v)
		}
	}
	optional := func(values ...*string) {
		for _, v := range values {
			if v != nil {
				text(*v)
			}
		}
	}
	fields := func(m map[string]string) {
		for k, v := range m {
			bytes++
			text(k, v)
		}
	}
	triples := func(rels ...runtime.ImportRelationship) {
		for _, r := range rels {
			bytes++
			text(r.Source, r.Type, r.Target)
		}
	}
	optional(b.SpecRevision)
	text(b.HistoryCompleteness, b.HistoryPositionModel, b.GovernanceReferenceModel, b.SourceImplementation)
	for _, o := range b.Objects {
		bytes++
		text(o.CanonicalIdentity, o.TypeIdentity, o.TypeVersion, o.CurrentObjectVersion)
		optional(o.GovernanceReference)
		fields(o.AcceptedState)
		triples(o.Relationships...)
		entries := len(o.Relationships)
		for _, e := range o.History {
			bytes++
			text(e.Effect, e.TypeIdentity, e.TypeVersion, e.ResultingObjectVersion)
			optional(e.Evidence.Actor, e.Evidence.AcceptedAt, e.Evidence.Action, e.Evidence.SourceEventID)
			fields(e.PostImage)
			triples(e.BaselineRelationships...)
			entries += len(e.BaselineRelationships)
			if e.Relationship != nil {
				triples(*e.Relationship)
				entries++
			}
		}
		size.MaxEventsPerObject = max(size.MaxEventsPerObject, len(o.History))
		size.MaxRelationshipEntriesPerObject = max(size.MaxRelationshipEntriesPerObject, entries)
	}
	size.MaxBundleBytes = bytes
	return size
}

var limitNames = []string{"MaxObjects", "MaxEventsPerObject", "MaxRelationshipEntriesPerObject", "MaxBundleBytes"}

func limitField(l *runtime.ImportLimits, name string) *int {
	return map[string]*int{
		"MaxObjects": &l.MaxObjects, "MaxEventsPerObject": &l.MaxEventsPerObject,
		"MaxRelationshipEntriesPerObject": &l.MaxRelationshipEntriesPerObject, "MaxBundleBytes": &l.MaxBundleBytes,
	}[name]
}

// attempt imports into a fresh runtime under the limits and requires a refusal
// to leave it empty. It returns the refusal, or nil.
func attempt(t testing.TB, bundle runtime.ImportBundle, limits runtime.ImportLimits) *runtime.ImportRefusal {
	t.Helper()
	r, s := caseRuntime(t, "rules-1")
	r.SetImportLimits(limits)
	empty := canonicalDump(t, s)
	result, refusal := r.ImportBundle(core.OperationContext{Actor: "owner", Action: core.ActionImport}, bundle, runtime.ImportProvenance{})
	if refusal != nil && (result != nil || canonicalDump(t, s) != empty) {
		t.Fatalf("refused import had effects: %v", refusal)
	}
	return refusal
}

// limitsHoldAtTheBoundary states P11 for any bundle: with a limit set to
// exactly its size the outcome is the one it gets without that limit, and with
// the limit one below its size the whole import is refused by name.
func limitsHoldAtTheBoundary(t testing.TB, bundle runtime.ImportBundle) {
	t.Helper()
	size := bundleSize(bundle)
	defaults := runtime.DefaultImportLimits()
	for _, name := range limitNames {
		n := *limitField(&size, name)
		// Zero or less selects the default, so no boundary can be set below 2.
		if n < 2 || n > *limitField(&defaults, name) {
			continue
		}
		var at, under runtime.ImportLimits
		*limitField(&at, name) = n
		*limitField(&under, name) = n - 1
		unlimited, exact := attempt(t, bundle, runtime.ImportLimits{}), attempt(t, bundle, at)
		if (unlimited == nil) != (exact == nil) || (exact != nil && exact.Code != unlimited.Code) {
			t.Fatalf("%s=%d changed the outcome of a bundle of exactly that size: %v, then %v", name, n, unlimited, exact)
		}
		refusal := attempt(t, bundle, under)
		if refusal == nil || refusal.Code != runtime.ImportLimitExceeded || !strings.Contains(refusal.Message, name) {
			t.Fatalf("%s=%d accepted a bundle of size %d: %v", name, n-1, n, refusal)
		}
	}
}

func decodedSeed(t testing.TB) runtime.ImportBundle {
	t.Helper()
	raw, err := json.Marshal(exportedCase(t))
	if err != nil {
		t.Fatal(err)
	}
	bundle, refusal := interchange.DecodeArtifact(raw)
	if refusal != nil {
		t.Fatal(refusal)
	}
	return *bundle
}

func TestP11EveryImportLimitHoldsAtItsBoundary(t *testing.T) {
	bundle := decodedSeed(t)
	size := bundleSize(bundle)
	for _, name := range limitNames {
		if *limitField(&size, name) < 2 {
			t.Fatalf("the seed does not exercise %s", name)
		}
	}
	if refusal := attempt(t, bundle, size); refusal != nil {
		t.Fatal("a bundle at every limit at once was refused:", refusal)
	}
	limitsHoldAtTheBoundary(t, bundle)
	// Evidence and baseline relationships count too, whatever else is wrong.
	actor := strings.Repeat("a", 100)
	bundle.Objects[0].History[0].Evidence.Action = &actor
	bundle.Objects[1].History[0].BaselineRelationships = []runtime.ImportRelationship{{Source: "right", Type: "owned_by", Target: "left"}}
	limitsHoldAtTheBoundary(t, bundle)
}

// Quotes, escapes, white space before a colon and every kind of value: the
// decoder's count agrees with an independent one at the boundary.
func TestP11ArtifactShapeLimitsHoldAtTheirBoundaries(t *testing.T) {
	for _, text := range []string{
		`{"a":1,"b":[true,false,null,-1.5e+3,"x\"y:",{}],"c" 	:
 {"d:":"\\","e":[[],[[0]]]}}`,
		`[":",{"\\\"":":"},"\u0041",12345,[ ] ]`,
		`{"manifest":{},"objects":[[[[1,2,3]]]]}`,
		// not JSON
		`[1,2,3,}`, `{"a":[1,2,"b":`, `[[[[[`, `{"a" 1,2`, `[1,2] [3,4] {`, `"unterminated`,
	} {
		shapeLimitsHold(t, []byte(text))
	}
	raw, err := json.Marshal(exportedCase(t))
	if err != nil {
		t.Fatal(err)
	}
	if values, containers, depth := shapeOf(raw); values < 100 || containers < 20 || depth < 5 {
		t.Fatal("the seed does not exercise the shape limits")
	}
}

// A refusal names the kind of a wrong value and does not repeat it.
func TestP11DecodeRefusalDoesNotRepeatTheValue(t *testing.T) {
	raw, err := json.Marshal(exportedCase(t))
	if err != nil {
		t.Fatal(err)
	}
	long := `["` + strings.Repeat("a", 100_000) + `"]`
	for _, member := range []string{"current_object_version", "resulting_object_version", "effect", "artifact_revision", "spec_revision"} {
		quoted := []byte(`"` + member + `":"`)
		start := bytes.Index(raw, quoted)
		if start < 0 {
			t.Fatal("the seed lacks", member)
		}
		start += len(quoted) - 1
		end := start + 2 + bytes.IndexByte(raw[start+1:], '"')
		changed := append(append(append([]byte{}, raw[:start]...), long...), raw[end:]...)
		_, refusal := interchange.DecodeArtifact(changed)
		if refusal == nil || len(refusal.Message) > 1000 {
			t.Errorf("%s: refusal of %d bytes", member, len(fmt.Sprint(refusal)))
		}
	}
}

func TestP11ImportLimitsAreTheHosts(t *testing.T) {
	r, _ := caseRuntime(t, "rules-1")
	if r.ImportLimits() != runtime.DefaultImportLimits() {
		t.Fatal("a new runtime does not apply the defaults")
	}
	r.SetImportLimits(runtime.ImportLimits{MaxObjects: 3, MaxBundleBytes: -1})
	want := runtime.DefaultImportLimits()
	want.MaxObjects = 3
	if r.ImportLimits() != want {
		t.Fatal("unset fields do not take their defaults:", r.ImportLimits())
	}
	// A host can raise a limit above its default.
	raised := runtime.ImportLimits{MaxBundleBytes: runtime.DefaultMaxImportBundleBytes + 1}
	r.SetImportLimits(raised)
	if r.ImportLimits().MaxBundleBytes != raised.MaxBundleBytes {
		t.Fatal("a raised limit was not kept")
	}
}

// A requester without the import grant learns nothing about the limits (P4).
func TestP4ImportLimitsAreNotDisclosedWithoutAuthority(t *testing.T) {
	r, _ := caseRuntime(t, "rules-1")
	r.SetImportLimits(runtime.ImportLimits{MaxObjects: 1})
	_, refusal := r.ImportBundle(core.OperationContext{Actor: "stranger", Action: core.ActionImport}, decodedSeed(t), runtime.ImportProvenance{})
	if refusal == nil || refusal.Code != runtime.ImportAuthorizationDenied || strings.Contains(refusal.Message, "MaxObjects") {
		t.Fatal(refusal)
	}
}

func TestP11DecodeArtifactAppliesTheHostsByteLimit(t *testing.T) {
	raw, err := json.Marshal(exportedCase(t))
	if err != nil {
		t.Fatal(err)
	}
	artifactLimitHolds(t, raw)
	longer := append([]byte(strings.Repeat(" ", runtime.DefaultMaxImportBundleBytes)), raw...)
	if _, refusal := interchange.DecodeArtifactWithin(longer, runtime.ImportLimits{MaxBundleBytes: len(longer)}); refusal != nil {
		t.Fatal("a raised byte limit was not applied:", refusal)
	}
}

// artifactLimitHolds: at exactly the text's length decoding is unaffected, and
// one byte under it refuses before parsing.
func artifactLimitHolds(t testing.TB, data []byte) {
	t.Helper()
	if len(data) < 2 || len(data) > runtime.DefaultMaxImportBundleBytes {
		return
	}
	_, plain := interchange.DecodeArtifact(data)
	_, exact := interchange.DecodeArtifactWithin(data, runtime.ImportLimits{MaxBundleBytes: len(data)})
	if (plain == nil) != (exact == nil) || (exact != nil && exact.Code != plain.Code) {
		t.Fatalf("a limit of the text's own length changed decoding: %v, then %v", plain, exact)
	}
	bundle, under := interchange.DecodeArtifactWithin(data, runtime.ImportLimits{MaxBundleBytes: len(data) - 1})
	if bundle != nil || under == nil || under.Code != runtime.ImportLimitExceeded {
		t.Fatalf("text over the limit was decoded: %v", under)
	}
	shapeLimitsHold(t, data)
}

// shapeOf is this test's own count of what MaxArtifactValues,
// MaxArtifactContainers and MaxArtifactDepth limit, taken from the standard decoder's tokens: as far as
// it reads, containers and the values inside them (everything, for JSON text).
func shapeOf(data []byte) (values, containers, depth int) {
	valid := json.Valid(data)
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	type frame struct{ object, name bool }
	var stack []*frame
	for {
		token, err := dec.Token()
		if err != nil {
			return values, containers, depth
		}
		delim, isDelim := token.(json.Delim)
		if isDelim && (delim == '}' || delim == ']') {
			stack = stack[:len(stack)-1]
			continue
		}
		if len(stack) > 0 {
			if top := stack[len(stack)-1]; top.object {
				if top.name = !top.name; !top.name {
					// this token followed a name: it is the value
				} else {
					continue
				}
			}
		}
		if valid || isDelim || len(stack) > 0 {
			values++
		}
		if isDelim {
			containers++
			stack = append(stack, &frame{object: delim == '{'})
			depth = max(depth, len(stack))
		}
	}
}

// shapeLimitsHold: at exactly the text's count of values and depth decoding is
// unaffected, and one below any of them refuses by name. For text that is not JSON
// only the second is required, of what a parser reads before failing, less the
// one value it may report before seeing that a colon follows it.
func shapeLimitsHold(t testing.TB, data []byte) {
	t.Helper()
	values, containers, depth := shapeOf(data)
	valid := json.Valid(data)
	slack := 0
	if !valid {
		slack = 1
	}
	for _, c := range []struct {
		name          string
		n, under, top int
		limit         func(int) runtime.ImportLimits
	}{
		{"MaxArtifactValues", values, values - 1 - slack, runtime.DefaultMaxArtifactValues, func(n int) runtime.ImportLimits {
			return runtime.ImportLimits{MaxArtifactValues: n, MaxArtifactContainers: math.MaxInt, MaxArtifactDepth: math.MaxInt}
		}},
		{"MaxArtifactContainers", containers, containers - 1, runtime.DefaultMaxArtifactContainers, func(n int) runtime.ImportLimits {
			return runtime.ImportLimits{MaxArtifactValues: math.MaxInt, MaxArtifactContainers: n, MaxArtifactDepth: math.MaxInt}
		}},
		{"MaxArtifactDepth", depth, depth - 1, runtime.DefaultMaxArtifactDepth, func(n int) runtime.ImportLimits {
			return runtime.ImportLimits{MaxArtifactValues: math.MaxInt, MaxArtifactContainers: math.MaxInt, MaxArtifactDepth: n}
		}},
	} {
		// Zero or less selects the default, so no boundary can be set below 1.
		if c.n > c.top || c.under < 1 {
			continue
		}
		if valid {
			// the other limit is lifted here too, so nothing else refuses first
			_, plain := interchange.DecodeArtifactWithin(data, c.limit(math.MaxInt))
			_, exact := interchange.DecodeArtifactWithin(data, c.limit(c.n))
			if (plain == nil) != (exact == nil) || (exact != nil && exact.Code != plain.Code) {
				t.Fatalf("%s=%d changed decoding of text of exactly that shape: %v, then %v", c.name, c.n, plain, exact)
			}
		}
		bundle, refusal := interchange.DecodeArtifactWithin(data, c.limit(c.under))
		if bundle != nil || refusal == nil || refusal.Code != runtime.ImportLimitExceeded {
			t.Fatalf("%s=%d let through text counting %d: %v", c.name, c.under, c.n, refusal)
		}
		if valid && !strings.Contains(refusal.Message, c.name) {
			t.Fatalf("refusal does not name %s: %v", c.name, refusal)
		}
	}
}
