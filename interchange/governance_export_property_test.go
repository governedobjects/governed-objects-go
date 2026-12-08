// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"errors"
	"testing"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
)

// P1, P3: after a type's reference changes, a restored object cannot be
// exported, alone or with others, while an object created here still can.
func TestP1ExportUnderAChangedReference(t *testing.T) {
	bundle := exportedCase(t)
	r, _ := caseRuntime(t, "rules-1")
	owner := core.OperationContext{Actor: "owner", Action: core.ActionImport}
	if _, refusal := r.ImportBundle(owner, semantic(t, bundle), runtime.ImportProvenance{}); refusal != nil {
		t.Fatal(refusal)
	}
	out, _ := r.CreateObject(core.OperationContext{Actor: "owner", Action: core.ActionCreate}, "local", caseType().Binding(), map[string]string{"title": "t", "amount": "1", "phase": "draft"})
	if out.Kind != core.OutcomeAccepted {
		t.Fatal(out)
	}
	r.SetGovernance(caseGovernance("rules-2"))
	for _, ids := range [][]core.CanonicalIdentity{{"left"}, {"local", "left"}} {
		got, err := interchange.Export(r, interchange.Request{Actor: "owner", Identities: ids})
		var refusal *interchange.Refusal
		if got != nil || !errors.As(err, &refusal) || refusal.Code != interchange.AuthorizationDenied || refusal.Identity != "left" {
			t.Fatal(ids, err)
		}
	}
	got, err := interchange.Export(r, interchange.Request{Actor: "owner", Identities: []core.CanonicalIdentity{"local"}})
	if err != nil || *got.Objects[0].GovernanceReference != "rules-1" {
		t.Fatal("local object export under its recorded reference:", err)
	}
}
