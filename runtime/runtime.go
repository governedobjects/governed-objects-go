// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/events"
	"github.com/governedobjects/governed-objects-go/internal/statefold"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

// Runtime serializes evaluation and commit within one instance. Store and
// Authorizer must be nonnil trusted integrations. No types or actors are
// installed by construction. Hooks must be pure and must not reenter Runtime.
type Runtime struct {
	mu         sync.Mutex
	store      *store.MemoryStore
	authorizer auth.Authorizer
	portable   map[core.TypeIdentity]types.PortableType
	behaviors  map[core.TypeIdentity]types.Behavior
	governance map[types.Binding]core.GovernanceReference
	auditSink  AuditSink
	// importLimits holds the host's values; a field left zero takes its default.
	importLimits ImportLimits
}

const (
	reasonUnauthorized    = "unauthorized"
	reasonStale           = "stale object version"
	reasonNotFound        = "object not found"
	reasonExists          = "object already exists"
	reasonExpectedCreate  = "expected create action"
	reasonRelationshipSrc = "relationship source must match object"
	reasonRelationshipReq = "relationship requires type and target"
	reasonRelationshipTyp = "relationship type is not declared for the object type"
	reasonInvalid         = "invalid request"
	reasonRefused         = "refused"
)

var contentFreeReasons = map[string]bool{
	reasonUnauthorized: true, reasonStale: true, reasonNotFound: true,
	reasonExists: true, reasonExpectedCreate: true, reasonRelationshipSrc: true,
	reasonRelationshipReq: true,
}

func NewRuntime(s *store.MemoryStore, a auth.Authorizer) *Runtime {
	return &Runtime{store: s, authorizer: a, auditSink: NewAuditRing(DefaultAuditCapacity)}
}

func snapshotContext(ctx core.OperationContext) core.OperationContext {
	if ctx.ExpectedVersion != nil {
		v := *ctx.ExpectedVersion
		ctx.ExpectedVersion = &v
	}
	return ctx
}

// readView is the single definition of the record an actor may be given. Read
// and every mutation result go through it. Exact support must precede type-ID
// permission when deciding disclosure.
func (r *Runtime) readView(actor core.Actor, obj *store.ObjectRecord) (*store.ObjectRecord, bool) {
	allowed := r.authorize(actor, core.ActionRead, obj)
	_, _, supported := r.resolveType(types.Binding{Identity: obj.TypeIdentity, Version: obj.TypeVersion})
	if !allowed || !supported {
		return nil, false
	}
	return callerRecord(obj), true
}

// disclose shapes a mutation result. An accepted result carries the record only
// when the actor could Read it; otherwise it carries the outcome, including the
// Object Version, alone.
func (r *Runtime) disclose(ctx core.OperationContext, id core.CanonicalIdentity, out core.Outcome, obj *store.ObjectRecord) (core.Outcome, *store.ObjectRecord) {
	target, exists := r.store.Get(id)
	if out.Kind == core.OutcomeAccepted {
		if !exists {
			return out, nil
		}
		view, _ := r.readView(ctx.Actor, target)
		return out, view
	}
	if !exists {
		return out, callerRecord(obj)
	}
	if _, readable := r.readView(ctx.Actor, target); readable {
		return out, callerRecord(obj)
	}
	reason := out.Reason
	if !contentFreeReasons[reason] {
		switch out.Kind {
		case core.OutcomeDenied:
			reason = reasonUnauthorized
		case core.OutcomeConflict:
			reason = reasonStale
		case core.OutcomeRefused:
			reason = reasonRefused
		default:
			reason = reasonInvalid
		}
	}
	return core.Outcome{Kind: out.Kind, Reason: reason}, nil
}

func (r *Runtime) Read(ctx core.OperationContext, id core.CanonicalIdentity) (core.Outcome, *store.ObjectRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.read(ctx, id)
}

// ReadAll is Read for several objects at one instant: no change is accepted
// between the first read and the last. When every read is accepted it returns
// the records in request order. Otherwise it returns the first outcome that is
// not accepted, the identity it concerns, and no records.
func (r *Runtime) ReadAll(ctx core.OperationContext, ids []core.CanonicalIdentity) (core.Outcome, []*store.ObjectRecord, core.CanonicalIdentity) {
	ids = slices.Clone(ids) // fixed before any integration runs
	r.mu.Lock()
	defer r.mu.Unlock()
	records := make([]*store.ObjectRecord, 0, len(ids))
	for _, id := range ids {
		out, obj := r.read(ctx, id)
		if out.Kind != core.OutcomeAccepted {
			return out, nil, id
		}
		records = append(records, obj)
	}
	return core.Accepted(0), records, ""
}

func (r *Runtime) read(ctx core.OperationContext, id core.CanonicalIdentity) (core.Outcome, *store.ObjectRecord) {
	obj, ok := r.store.Get(id)
	if !ok {
		return core.Invalid(reasonNotFound, 0), nil
	}
	view, readable := r.readView(ctx.Actor, obj)
	if !readable {
		r.audit(id, "denied_read", reasonUnauthorized)
		return core.Denied(reasonUnauthorized, 0), nil
	}
	return core.Accepted(view.ObjectVersion), view
}

// target checks method-routed authority before protected support/state/token
// checks. Detached candidates never alias canonical storage during evaluation.
func (r *Runtime) target(ctx core.OperationContext, id core.CanonicalIdentity, action core.Action, deniedKind string) (*store.ObjectRecord, *core.Outcome) {
	obj, ok := r.store.Get(id)
	if !ok {
		out := core.Invalid(reasonNotFound, 0)
		return nil, &out
	}
	if !r.authorize(ctx.Actor, action, obj) {
		r.audit(id, deniedKind, unauthorizedDetail(ctx.Actor))
		out := core.Denied(reasonUnauthorized, obj.ObjectVersion)
		return obj, &out
	}
	if _, _, ok := r.resolveType(types.Binding{Identity: obj.TypeIdentity, Version: obj.TypeVersion}); !ok {
		out := core.Refused("unsupported binding", obj.ObjectVersion)
		return obj, &out
	}
	return obj.Clone(), nil
}

func (r *Runtime) AddRelationship(ctx core.OperationContext, id core.CanonicalIdentity, rel core.Relationship) (core.Outcome, *store.ObjectRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx = snapshotContext(ctx)
	out, obj := r.relationship(ctx, id, rel, true)
	return r.disclose(ctx, id, out, obj)
}

func (r *Runtime) RemoveRelationship(ctx core.OperationContext, id core.CanonicalIdentity, rel core.Relationship) (core.Outcome, *store.ObjectRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx = snapshotContext(ctx)
	out, obj := r.relationship(ctx, id, rel, false)
	return r.disclose(ctx, id, out, obj)
}

func (r *Runtime) relationship(ctx core.OperationContext, id core.CanonicalIdentity, rel core.Relationship, add bool) (core.Outcome, *store.ObjectRecord) {
	action, denied, kind := core.ActionRemoveRelationship, "denied_relationship_remove", events.KindRelationshipRemoved
	if add {
		action, denied, kind = core.ActionAddRelationship, "denied_relationship", events.KindRelationshipAdded
	}
	obj, out := r.target(ctx, id, action, denied)
	if out != nil {
		return *out, obj
	}
	if out = r.checkVersion(ctx, obj); out != nil {
		r.audit(id, "conflict", out.Reason)
		return *out, obj
	}
	if rel.Source != id {
		return core.Invalid(reasonRelationshipSrc, obj.ObjectVersion), obj
	}
	if rel.Type == "" || rel.Target == "" {
		return core.Invalid(reasonRelationshipReq, obj.ObjectVersion), obj
	}
	// Checked here too because a change that turns out to do nothing makes no event.
	if !validText(string(rel.Type), string(rel.Target)) {
		return core.Invalid(reasonNotUnicode, obj.ObjectVersion), obj
	}
	if add {
		t, _, _ := r.resolveType(types.Binding{Identity: obj.TypeIdentity, Version: obj.TypeVersion})
		if !t.RelationshipTypeAllowed(rel.Type) {
			return core.Invalid(reasonRelationshipTyp, obj.ObjectVersion), obj
		}
	}
	idx := relationshipIndex(obj.Relationships, rel.Type, rel.Target)
	if (add && idx >= 0) || (!add && idx < 0) {
		return core.Accepted(obj.ObjectVersion), obj
	}
	payload := map[string]string{"relationship_type": string(rel.Type), "target": string(rel.Target)}
	rels, err := statefold.Relationship(id, obj.Relationships, events.CanonicalEvent{CanonicalID: id, Kind: kind, Payload: payload})
	if err != nil {
		return core.Invalid(err.Error(), obj.ObjectVersion), obj
	}
	v, refused := r.allocateVersion(obj)
	if refused != nil {
		r.audit(id, "refused", refused.Reason)
		return *refused, obj
	}
	evt, ok := r.newEvent(id, obj.TypeIdentity, obj.TypeVersion, kind, v, ctx.Actor, payload, nil)
	if !ok {
		return core.Invalid(reasonNotUnicode, obj.ObjectVersion), obj
	}
	obj.Relationships = rels
	issueVersion(obj, v)
	obj.CanonicalEvents = append(obj.CanonicalEvents, evt)
	r.store.Put(obj)
	return core.Accepted(v), obj
}

func relationshipIndex(rels []core.Relationship, t core.RelationshipType, target core.CanonicalIdentity) int {
	for i, rel := range rels {
		if rel.Type == t && rel.Target == target {
			return i
		}
	}
	return -1
}

func (r *Runtime) allocateVersion(obj *store.ObjectRecord) (core.ObjectVersion, *core.Outcome) {
	top := obj.ObjectVersion
	if obj.VersionHighWater > top {
		top = obj.VersionHighWater
	}
	if top == math.MaxInt64 {
		out := core.Refused(core.ReasonObjectVersionSpaceExhausted, obj.ObjectVersion)
		return 0, &out
	}
	return top + 1, nil
}

func issueVersion(obj *store.ObjectRecord, v core.ObjectVersion) {
	obj.ObjectVersion = v
	obj.VersionHighWater = v
}

func (r *Runtime) checkVersion(ctx core.OperationContext, obj *store.ObjectRecord) *core.Outcome {
	if ctx.ExpectedVersion != nil && *ctx.ExpectedVersion != obj.ObjectVersion {
		out := core.Conflict(reasonStale, obj.ObjectVersion)
		return &out
	}
	return nil
}

// newEvent makes the history entry of a native write, and is the point every
// such write passes before anything is stored. It reports false, having used no
// sequence number, when the entry or a further stored string is not Unicode.
func (r *Runtime) newEvent(id core.CanonicalIdentity, t core.TypeIdentity, tv core.TypeVersion, k events.Kind, v core.ObjectVersion, actor core.Actor, payload, postImage map[string]string, stored ...string) (events.CanonicalEvent, bool) {
	if !validText(string(id), string(t), string(tv), string(actor)) || !validText(stored...) || !validFields(payload) || !validFields(postImage) {
		return events.CanonicalEvent{}, false
	}
	return events.CanonicalEvent{Sequence: r.store.NextEventSequence(), Kind: k, CanonicalID: id, TypeIdentity: t, TypeVersion: tv, ResultingVersion: v, Timestamp: time.Now().UTC(), Payload: payload, Actor: actor, PostImage: postImage}, true
}
