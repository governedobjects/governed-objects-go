// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime

// The two rules every operation on a stored object passes through: who may do
// it (authorize) and what a requester may be handed (callerRecord).

import (
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

// authorize reports whether the actor has effective authority for the action on
// a stored object: the Authorizer allows it and, for a restored object, its
// governance reference still resolves.
func (r *Runtime) authorize(actor core.Actor, action core.Action, obj *store.ObjectRecord) bool {
	return r.authorizer.Allowed(actor, action, obj.TypeIdentity) && r.restoredReferenceHolds(obj)
}

// restoredReferenceHolds applies PRC-GOV-001 after restoration: when a restored
// object's governance reference no longer resolves, no operation requiring
// authorization under it is accepted. Which objects were restored is recorded
// by the store at import, outside the object record, so it survives a runtime
// rebuilt over the same store. Objects created here follow the current
// configuration and are not rechecked.
func (r *Runtime) restoredReferenceHolds(obj *store.ObjectRecord) bool {
	if !r.store.Restored(obj.CanonicalID) {
		return true
	}
	_, ok := r.resolveGovernance(types.Binding{Identity: obj.TypeIdentity, Version: obj.TypeVersion}, string(obj.GovernanceReference))
	return ok
}

// resolveGovernance resolves a governance reference against the current
// SetGovernance configuration for a type binding. An empty or unknown
// reference never resolves.
func (r *Runtime) resolveGovernance(binding types.Binding, reference string) (core.GovernanceReference, bool) {
	local, ok := r.governance[binding]
	if !ok || reference == "" || string(local) != reference {
		return "", false
	}
	return local, true
}

// callerRecord is the only form in which a stored record leaves the runtime: a
// detached copy without audit records, which are not object content
// (EVT-SEPARATE-001, AUTH-QUERY-001). It returns nil for nil.
func callerRecord(obj *store.ObjectRecord) *store.ObjectRecord {
	if obj == nil {
		return nil
	}
	content := *obj
	content.AuditRecords = nil // dropped before cloning, so never copied
	return content.Clone()
}
