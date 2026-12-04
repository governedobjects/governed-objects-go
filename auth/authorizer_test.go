// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package auth_test

import (
	"testing"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
)

var actions = []core.Action{core.ActionCreate, core.ActionRead, core.ActionUpdate, core.ActionTransition, core.ActionAddRelationship, core.ActionRemoveRelationship, core.ActionImport}

var capabilities = []auth.Capability{auth.CapCreate, auth.CapRead, auth.CapUpdate, auth.CapTransition, auth.CapAddRelationship, auth.CapRemoveRelationship, auth.CapImport}

func TestGrantForOneTypeDoesNotAuthorizeAnother(t *testing.T) {
	a := auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{
		"scoped": {ByType: map[core.TypeIdentity][]auth.Capability{"check.note": capabilities}},
	})
	for _, action := range actions {
		if !a.Allowed("scoped", action, "check.note") {
			t.Errorf("%s: granted type denied", action)
		}
		for _, other := range []core.TypeIdentity{"check.ledger", "check.note.extra", "*", ""} {
			if a.Allowed("scoped", action, other) {
				t.Errorf("%s: grant for check.note authorized type %q", action, other)
			}
		}
	}
}

func TestAllTypesGrantIsExplicit(t *testing.T) {
	a := auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{
		"wide":  {AllTypes: []auth.Capability{auth.CapRead, auth.CapImport}},
		"mixed": {AllTypes: []auth.Capability{auth.CapRead}, ByType: map[core.TypeIdentity][]auth.Capability{"check.note": {auth.CapUpdate}}},
		"empty": {ByType: map[core.TypeIdentity][]auth.Capability{"": {auth.CapImport}}},
	})
	for _, id := range []core.TypeIdentity{"check.note", "check.ledger", ""} {
		if !a.Allowed("wide", core.ActionRead, id) || !a.Allowed("mixed", core.ActionRead, id) {
			t.Errorf("all-types grant denied for %q", id)
		}
	}
	if !a.Allowed("wide", core.ActionImport, "") || a.Allowed("wide", core.ActionUpdate, "check.note") {
		t.Error("all-types grant covers the wrong actions")
	}
	if !a.Allowed("mixed", core.ActionUpdate, "check.note") || a.Allowed("mixed", core.ActionUpdate, "check.ledger") {
		t.Error("type grant not limited to its type")
	}
	if a.Allowed("empty", core.ActionImport, "") {
		t.Error("a per-type entry covered a request that names no type")
	}
}

func TestUnknownActionIsNeverAllowed(t *testing.T) {
	a := auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{"odd": {AllTypes: []auth.Capability{""}}})
	if a.Allowed("odd", "no-such-action", "check.note") {
		t.Error("unknown action allowed")
	}
}

func TestGrantsAreCopied(t *testing.T) {
	byType := map[core.TypeIdentity][]auth.Capability{"check.note": {auth.CapRead}}
	a := auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{"scoped": {ByType: byType}})
	byType["check.note"][0] = auth.CapUpdate
	byType["check.ledger"] = []auth.Capability{auth.CapRead}
	if !a.Allowed("scoped", core.ActionRead, "check.note") || a.Allowed("scoped", core.ActionUpdate, "check.note") || a.Allowed("scoped", core.ActionRead, "check.ledger") {
		t.Error("authorizer aliases caller input")
	}
}
