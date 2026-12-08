// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/rand"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
)

// P9: a bundle marked closed holds every target of every relationship in it.
// Over generated relationship graphs and selections, a closed export succeeds
// exactly when that holds, and what succeeds imports as closed.
func TestP9ClosedExportIsClosed(t *testing.T) {
	// "absent" is a target that names no object.
	ids := []core.CanonicalIdentity{"a", "b", "c", "d"}
	targets := append([]core.CanonicalIdentity{"absent"}, ids...)
	random := rand.New(rand.NewSource(1))
	for n := 0; n < 200; n++ {
		r, _ := caseRuntime(t, "rules-1")
		owner := func(a core.Action) core.OperationContext { return core.OperationContext{Actor: "owner", Action: a} }
		for _, id := range ids {
			r.CreateObject(owner(core.ActionCreate), id, caseType().Binding(), map[string]string{"title": "t", "amount": "1", "phase": "draft"})
		}
		current := map[core.CanonicalIdentity]map[core.CanonicalIdentity]bool{}
		for i := random.Intn(8); i > 0; i-- {
			source, target := ids[random.Intn(len(ids))], targets[random.Intn(len(targets))]
			edge := core.Relationship{Source: source, Type: "depends_on", Target: target}
			if current[source] == nil {
				current[source] = map[core.CanonicalIdentity]bool{}
			}
			if random.Intn(4) == 0 {
				r.RemoveRelationship(owner(core.ActionRemoveRelationship), source, edge)
				delete(current[source], target)
			} else {
				r.AddRelationship(owner(core.ActionAddRelationship), source, edge)
				current[source][target] = true
			}
		}
		var selected []core.CanonicalIdentity
		included := map[core.CanonicalIdentity]bool{}
		for _, i := range random.Perm(len(ids))[:1+random.Intn(len(ids))] {
			selected = append(selected, ids[i])
			included[ids[i]] = true
		}
		closed := true
		for _, id := range selected {
			for target := range current[id] {
				closed = closed && included[target]
			}
		}

		open, err := interchange.Export(r, interchange.Request{Actor: "owner", Identities: selected})
		if err != nil || open.Manifest.Closed {
			t.Fatal("open export:", err)
		}
		bundle, err := interchange.Export(r, interchange.Request{Actor: "owner", Identities: selected, Closed: true})
		if !closed {
			var refusal *interchange.Refusal
			if bundle != nil || !errors.As(err, &refusal) || refusal.Code != runtime.ImportBundleClosureViolated || !included[refusal.Identity] {
				t.Fatalf("case %d: selection %v with relationships %v exported as closed: %v", n, selected, current, err)
			}
			continue
		}
		if err != nil || !bundle.Manifest.Closed {
			t.Fatalf("case %d: closed selection %v refused: %v", n, selected, err)
		}
		fresh, _ := caseRuntime(t, "rules-1")
		raw, err := json.Marshal(bundle)
		if err != nil {
			t.Fatal(err)
		}
		decoded, refusal := interchange.DecodeArtifact(raw)
		if refusal != nil {
			t.Fatal(refusal)
		}
		if _, refusal := fresh.ImportBundle(owner(core.ActionImport), *decoded, runtime.ImportProvenance{}); refusal != nil || !decoded.Closed {
			t.Fatalf("case %d: closed export does not import as closed: %v", n, refusal)
		}
	}
}

func TestP11DecodeArtifactDefaultByteLimit(t *testing.T) {
	raw, err := json.Marshal(exportedCase(t))
	if err != nil {
		t.Fatal(err)
	}
	oversize := append(bytes.Repeat([]byte(" "), 32<<20+1-len(raw)), raw...)
	bundle, refusal := interchange.DecodeArtifact(oversize)
	if bundle != nil || refusal == nil || refusal.Code != "IMPORT_LIMIT_EXCEEDED" {
		t.Fatalf("an artifact over 32 MiB was not refused: %v", refusal)
	}
	if _, refusal := interchange.DecodeArtifact(oversize[1:]); refusal != nil {
		t.Fatal("an artifact of exactly 32 MiB was refused:", refusal)
	}
}
