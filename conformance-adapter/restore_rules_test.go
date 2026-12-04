// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package main

import (
	"encoding/json"
	"testing"

	"github.com/governedobjects/governed-objects-go/runtime"
)

// The restore operation reaches ImportBundle, so the type rules apply to it.
func TestRestoreAppliesTypeRules(t *testing.T) {
	const definitions = `{"fixtures_version":"t","actors":{"restorer":["import"]},"types":{"check.item":{
		"version":"1","fields":{"phase":"lifecycle"},"relationship_types":["owned_by"],
		"lifecycle":{"field":"phase","initial":"review","states":["draft","review"],"transitions":[["draft","review"]]}}}}`
	for name, objects := range map[string]string{
		"creation-state": `[{"canonical_identity":"o","type_identity":"check.item","type_version":"1","accepted_state":{"phase":"draft"},
			"relationships":[],"current_object_version":"1","history":[
			{"position":1,"effect":"create","resulting_object_version":"1","post_image":{"phase":"draft"},"baseline_relationships":[]}]}]`,
		"relationship-type": `[{"canonical_identity":"o","type_identity":"check.item","type_version":"1","accepted_state":{"phase":"review"},
			"relationships":[{"type":"undeclared","target":"x"}],"current_object_version":"2","history":[
			{"position":1,"effect":"create","resulting_object_version":"1","post_image":{"phase":"review"},"baseline_relationships":[]},
			{"position":2,"effect":"relationship_add","resulting_object_version":"2","relationship":{"type":"undeclared","target":"x"}}]}]`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newSession(t)
			if err := s.define(json.RawMessage(definitions), "unchecked"); err != nil {
				t.Fatal(err)
			}
			req := request{ID: "1", Op: "restore", Actor: "restorer"}
			if err := json.Unmarshal([]byte(objects), &req.Objects); err != nil {
				t.Fatal(err)
			}
			resp := s.handle(req)
			if resp.Outcome != "REFUSED" || resp.OutcomeNative != runtime.ImportHistoryNotValidForType {
				t.Fatalf("restore: %s %s %s", resp.Outcome, resp.OutcomeNative, resp.OutcomeDetail)
			}
			if _, stored := s.rt.Inspect("o"); stored {
				t.Fatal("refused restore stored an object")
			}
		})
	}
}
