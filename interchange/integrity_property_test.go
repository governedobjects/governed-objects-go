// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

// Go strings hold any bytes. These are not Unicode text: a stray byte, a
// truncated sequence, an overlong form and an encoded lone surrogate.
var notText = []string{"a\xff", "a\xc3", "\xc0\xaf", "\xed\xa0\x80"}

// everything is the whole store as Go syntax, which shows every byte; a JSON
// dump would itself replace the bytes under test.
func everything(s *store.MemoryStore) string {
	var out strings.Builder
	all := s.All()
	for _, id := range slices.Sorted(maps.Keys(all)) {
		fmt.Fprintf(&out, "%#v\n", *all[id])
	}
	events, _ := s.Counters()
	fmt.Fprintf(&out, "%d %#v", events, s.Imports())
	return out.String()
}

// textRuntime is the case runtime with every write also granted to actor.
func textRuntime(t testing.TB, actor core.Actor, reference core.GovernanceReference) (*runtime.Runtime, *store.MemoryStore) {
	t.Helper()
	grants := caseGrants()
	grants[actor] = auth.Grants{AllTypes: grants["owner"].AllTypes}
	s := store.NewMemoryStore()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(grants))
	if err := r.RegisterPortableType(caseType()); err != nil {
		t.Fatal(err)
	}
	r.SetGovernance(caseGovernance(reference))
	return r, s
}

func as(actor core.Actor, action core.Action) core.OperationContext {
	return core.OperationContext{Actor: actor, Action: action}
}

func fields(title string) map[string]string {
	return map[string]string{"title": title, "amount": "1", "phase": "draft"}
}

// writesWith attempts every native write with text in each position that is
// stored, and reports each attempt's outcome and whether it changed anything.
func writesWith(t testing.TB, text string, check func(name string, out core.Outcome, changed bool)) {
	t.Helper()
	binding := caseType().Binding()
	bad := core.Actor(text)
	run := func(name string, reference core.GovernanceReference, write func(r *runtime.Runtime) core.Outcome) {
		r, s := textRuntime(t, bad, reference)
		for _, id := range []core.CanonicalIdentity{"here", "there"} {
			r.CreateObject(as("owner", core.ActionCreate), id, binding, fields("t"))
		}
		r.AddRelationship(as("owner", core.ActionAddRelationship), "here", core.Relationship{Source: "here", Type: "depends_on", Target: "there"})
		before := everything(s)
		out := write(r)
		check(name, out, everything(s) != before)
	}
	first := func(out core.Outcome, _ *store.ObjectRecord) core.Outcome { return out }
	create := func(r *runtime.Runtime, actor core.Actor, id string, state map[string]string) core.Outcome {
		return first(r.CreateObject(as(actor, core.ActionCreate), core.CanonicalIdentity(id), binding, state))
	}
	run("create identity", "rules-1", func(r *runtime.Runtime) core.Outcome { return create(r, "owner", text, fields("t")) })
	run("create state value", "rules-1", func(r *runtime.Runtime) core.Outcome { return create(r, "owner", "new", fields(text)) })
	run("create actor", "rules-1", func(r *runtime.Runtime) core.Outcome { return create(r, bad, "new", fields("t")) })
	if !utf8.ValidString(text) {
		run("create under a configured reference", core.GovernanceReference(text), func(r *runtime.Runtime) core.Outcome { return create(r, "owner", "new", fields("t")) })
	}
	run("update value", "rules-1", func(r *runtime.Runtime) core.Outcome {
		return first(r.UpdateState(as("owner", core.ActionUpdate), "here", binding, map[string]string{"title": text}))
	})
	run("update actor", "rules-1", func(r *runtime.Runtime) core.Outcome {
		return first(r.UpdateState(as(bad, core.ActionUpdate), "here", binding, map[string]string{"title": "u"}))
	})
	run("transition actor", "rules-1", func(r *runtime.Runtime) core.Outcome {
		return first(r.TransitionLifecycle(as(bad, core.ActionTransition), "here", binding, "active"))
	})
	run("add target", "rules-1", func(r *runtime.Runtime) core.Outcome {
		return first(r.AddRelationship(as("owner", core.ActionAddRelationship), "here", core.Relationship{Source: "here", Type: "depends_on", Target: core.CanonicalIdentity(text)}))
	})
	run("add actor", "rules-1", func(r *runtime.Runtime) core.Outcome {
		return first(r.AddRelationship(as(bad, core.ActionAddRelationship), "here", core.Relationship{Source: "here", Type: "owned_by", Target: "there"}))
	})
	run("remove actor", "rules-1", func(r *runtime.Runtime) core.Outcome {
		return first(r.RemoveRelationship(as(bad, core.ActionRemoveRelationship), "here", core.Relationship{Source: "here", Type: "depends_on", Target: "there"}))
	})
}

func TestP5EveryWriteRefusesTextThatIsNotUnicode(t *testing.T) {
	for _, text := range notText {
		writesWith(t, text, func(name string, out core.Outcome, changed bool) {
			if out.Kind != core.OutcomeInvalid || changed {
				t.Errorf("%s %q: %s, changed=%v", name, text, out.Kind, changed)
			}
		})
	}
	// A removal that would change nothing still carries the text.
	r, _ := textRuntime(t, "x", "rules-1")
	r.CreateObject(as("owner", core.ActionCreate), "here", caseType().Binding(), fields("t"))
	out, _ := r.RemoveRelationship(as("owner", core.ActionRemoveRelationship), "here", core.Relationship{Source: "here", Type: "depends_on", Target: "a\xff"})
	if out.Kind != core.OutcomeInvalid {
		t.Error("removal of a target that is not text:", out.Kind)
	}
	// Authority is decided first.
	out, _ = r.CreateObject(as("stranger", core.ActionCreate), "a\xff", caseType().Binding(), fields("a\xff"))
	if out.Kind != core.OutcomeDenied {
		t.Error("an unauthorized requester was told about the text:", out.Kind)
	}
}

func TestP5TypeDefinitionsRefuseTextThatIsNotUnicode(t *testing.T) {
	bad := "a\xff"
	for name, change := range map[string]func(*types.PortableType){
		"identity":          func(d *types.PortableType) { d.Identity = core.TypeIdentity(bad) },
		"version":           func(d *types.PortableType) { d.Version = core.TypeVersion(bad) },
		"field name":        func(d *types.PortableType) { d.Fields[bad] = types.FieldString },
		"lifecycle state":   func(d *types.PortableType) { d.LifecycleStates = append(d.LifecycleStates, bad) },
		"relationship type": func(d *types.PortableType) { d.RelationshipTypes = append(d.RelationshipTypes, bad) },
		"action name": func(d *types.PortableType) {
			d.Actions = map[string]types.PortableAction{bad: {Kind: types.ActionKindState}}
		},
	} {
		d := caseType()
		change(&d)
		r := runtime.NewRuntime(store.NewMemoryStore(), auth.NewStaticAuthorizer())
		if err := r.RegisterPortableType(d); err == nil {
			t.Error("registered a type whose", name, "is not text")
		}
	}
}

// strings of v, each as a function that replaces it. Map keys are included.
func eachString(v reflect.Value, visit func(path string, replace func(string) (undo func())), path string) {
	switch v.Kind() {
	case reflect.String:
		visit(path, func(s string) func() {
			old := v.String()
			v.SetString(s)
			return func() { v.SetString(old) }
		})
	case reflect.Pointer:
		if !v.IsNil() {
			eachString(v.Elem(), visit, path)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				eachString(v.Field(i), visit, path+"."+v.Type().Field(i).Name)
			}
		}
	case reflect.Slice:
		for i := range v.Len() {
			eachString(v.Index(i), visit, fmt.Sprintf("%s[%d]", path, i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			value := v.MapIndex(k)
			visit(path+" key "+k.String(), func(s string) func() {
				added := reflect.ValueOf(s).Convert(v.Type().Key())
				v.SetMapIndex(k, reflect.Value{})
				v.SetMapIndex(added, value)
				return func() { v.SetMapIndex(added, reflect.Value{}); v.SetMapIndex(k, value) }
			})
			visit(path+" value of "+k.String(), func(s string) func() {
				v.SetMapIndex(k, reflect.ValueOf(s).Convert(v.Type().Elem()))
				return func() { v.SetMapIndex(k, value) }
			})
		}
	}
}

func TestP5ImportRefusesTextThatIsNotUnicodeAnywhere(t *testing.T) {
	bundle := decodedSeed(t)
	actor, at, action, source := "owner", "2026-01-02T03:04:05Z", "update", "event-1"
	bundle.Objects[0].History[1].Evidence = runtime.ImportEvidence{Actor: &actor, AcceptedAt: &at, Action: &action, SourceEventID: &source}
	provenance := runtime.ImportProvenance{ArtifactSHA256: "00", SourceImplementation: "from", Adapter: "by"}
	try := func(what string, who core.Actor) {
		r, s := textRuntime(t, who, "rules-1")
		before := everything(s)
		result, refusal := r.ImportBundle(as(who, core.ActionImport), bundle, provenance)
		if refusal == nil || result != nil || everything(s) != before {
			t.Errorf("%s: imported text that is not Unicode", what)
		} else if refusal.Code != runtime.ImportMalformedArtifact || !strings.Contains(refusal.Message, "Unicode") {
			t.Errorf("%s: %v", what, refusal)
		}
	}
	seen := 0
	visit := func(path string, replace func(string) func()) {
		seen++
		undo := replace("a\xff")
		try(path, "owner")
		undo()
	}
	eachString(reflect.ValueOf(&bundle), visit, "bundle")
	eachString(reflect.ValueOf(&provenance), visit, "provenance")
	try("importing actor", "a\xff")
	if seen < 80 {
		t.Fatal("the walk reached only", seen, "strings")
	}
	r, _ := textRuntime(t, "owner", "rules-1")
	if _, refusal := r.ImportBundle(as("owner", core.ActionImport), bundle, provenance); refusal != nil {
		t.Fatal("the unchanged bundle was refused:", refusal)
	}
}

// storedWith is one object with state, history and a relationship, in which
// every stored occurrence of old reads text instead: data kept from before
// writes were checked.
func storedWith(t testing.TB, old, text string) *runtime.Runtime {
	t.Helper()
	r, s := textRuntime(t, "writer", "rules-1")
	binding := caseType().Binding()
	r.CreateObject(as("writer", core.ActionCreate), "here", binding, fields("first"))
	r.UpdateState(as("writer", core.ActionUpdate), "here", binding, map[string]string{"title": "second"})
	r.AddRelationship(as("writer", core.ActionAddRelationship), "here", core.Relationship{Source: "here", Type: "depends_on", Target: "there"})
	record, ok := s.Get("here")
	if !ok {
		t.Fatal("no object")
	}
	record = record.Clone()
	replaced := 0
	swap := func(v string) string {
		if v == old {
			replaced++
			return text
		}
		return v
	}
	record.CanonicalID = core.CanonicalIdentity(swap(string(record.CanonicalID)))
	record.GovernanceReference = core.GovernanceReference(swap(string(record.GovernanceReference)))
	swapMap := func(m map[string]string) {
		for k, v := range m {
			m[k] = swap(v)
		}
	}
	swapMap(record.Attributes)
	for i := range record.Relationships {
		rel := &record.Relationships[i]
		rel.Source = core.CanonicalIdentity(swap(string(rel.Source)))
		rel.Target = core.CanonicalIdentity(swap(string(rel.Target)))
	}
	for i := range record.CanonicalEvents {
		e := &record.CanonicalEvents[i]
		e.CanonicalID = core.CanonicalIdentity(swap(string(e.CanonicalID)))
		e.Actor = core.Actor(swap(string(e.Actor)))
		swapMap(e.Payload)
		swapMap(e.PostImage)
	}
	if replaced == 0 {
		t.Fatal("nothing stored reads", old)
	}
	s.Put(record)
	return r
}

func TestP9ExportNeverRepairsStoredText(t *testing.T) {
	export := func(r *runtime.Runtime, id, source string) (*interchange.Bundle, error) {
		return interchange.Export(r, interchange.Request{Actor: "owner", Identities: []core.CanonicalIdentity{core.CanonicalIdentity(id)}, SourceImplementation: source})
	}
	refused := func(what string, bundle *interchange.Bundle, err error) {
		refusal, ok := err.(*interchange.Refusal)
		if bundle != nil || !ok || !strings.Contains(refusal.Message, "Unicode") {
			t.Errorf("%s: %v", what, err)
		}
	}
	// "first" survives only in history.
	for _, old := range []string{"second", "first", "writer", "there"} {
		bundle, err := export(storedWith(t, old, "a\xff"), "here", "")
		refused(old, bundle, err)
	}
	// Stored under the identity that is not text, which the record now carries.
	bundle, err := export(storedWith(t, "here", "a\xff"), "a\xff", "")
	refused("identity", bundle, err)
	bundle, err = export(storedWith(t, "rules-1", "a\xff"), "here", "")
	refused("governance reference", bundle, err)
	r := storedWith(t, "second", "second")
	bundle, err = export(r, "here", "a\xff")
	refused("source implementation", bundle, err)
	if _, err := export(r, "here", "\ufffd written"); err != nil {
		t.Error("a written replacement character is text:", err)
	}
}

// A change to another field would store the old text again.
func TestP5AChangeDoesNotCarryStoredTextForward(t *testing.T) {
	binding := caseType().Binding()
	r := storedWith(t, "second", "a\xff")
	out, _ := r.UpdateState(as("owner", core.ActionUpdate), "here", binding, map[string]string{"amount": "2"})
	if out.Kind != core.OutcomeInvalid {
		t.Error("update carried the text forward:", out.Kind)
	}
	out, _ = r.TransitionLifecycle(as("owner", core.ActionTransition), "here", binding, "active")
	if out.Kind != core.OutcomeInvalid {
		t.Error("transition carried the text forward:", out.Kind)
	}
	out, _ = r.UpdateState(as("owner", core.ActionUpdate), "here", binding, map[string]string{"title": "mended"})
	if out.Kind != core.OutcomeAccepted {
		t.Error("the field holding the text cannot be replaced:", out)
	}
}

// FuzzTextIntegrity (P5, P9): any bytes offered as text are either refused with
// nothing stored, or stored, exported and restored exactly as written.
func FuzzTextIntegrity(f *testing.F) {
	for _, s := range append([]string{"plain", "\ufffd", "\U0001F600", `\ud800`, "<&>\u2028\x00"}, notText...) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if text == "" || text == "owner" || text == "blind" || text == "reader" || text == "stranger" {
			return
		}
		valid := utf8.ValidString(text)
		writesWith(t, text, func(name string, out core.Outcome, changed bool) {
			taken := name == "create identity" && (text == "here" || text == "there")
			noChange := (name == "update value" && text == "t") || (name == "add target" && text == "there")
			switch {
			case !valid && (out.Kind != core.OutcomeInvalid || changed):
				t.Fatalf("%s: %s, changed=%v", name, out.Kind, changed)
			case valid && !taken && !noChange && out.Kind != core.OutcomeAccepted:
				t.Fatalf("%s refused text: %s %s", name, out.Kind, out.Reason)
			}
		})
		if !valid {
			bundle, err := interchange.Export(storedWith(t, "second", text), interchange.Request{Actor: "owner", Identities: []core.CanonicalIdentity{"here"}})
			if bundle != nil || err == nil {
				t.Fatal("stored text was exported")
			}
			return
		}
		r, _ := textRuntime(t, "writer", "rules-1")
		r.CreateObject(as("writer", core.ActionCreate), "here", caseType().Binding(), fields(text))
		r.AddRelationship(as("writer", core.ActionAddRelationship), "here", core.Relationship{Source: "here", Type: "depends_on", Target: core.CanonicalIdentity(text)})
		bundle, err := interchange.Export(r, interchange.Request{Actor: "owner", Identities: []core.CanonicalIdentity{"here"}, SourceImplementation: text})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(bundle)
		if err != nil {
			t.Fatal(err)
		}
		back, refusal := interchange.DecodeArtifact(raw)
		if refusal != nil {
			t.Fatal(refusal)
		}
		o := back.Objects[0]
		if o.AcceptedState["title"] != text || o.Relationships[0].Target != text || back.SourceImplementation != text {
			t.Fatal("text changed in transfer")
		}
	})
}
