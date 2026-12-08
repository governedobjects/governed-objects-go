// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

// Package statefold owns bounded accepted-effect validation and relationship
// set folding. It has no authority, runtime, store, or reference dependency.
package statefold

import (
	"fmt"
	"maps"
	"slices"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/events"
	"github.com/governedobjects/governed-objects-go/types"
)

// Complete reports whether every required hook is supplied.
func Complete(b types.Behavior) bool {
	return b.ValidateState != nil && b.ValidateCreate != nil && b.ValidateUpdate != nil && b.ValidateTransition != nil && b.Reduce != nil
}

// ValidateState constrains supplied behavior by the immutable schema. Each
// hook receives a fresh copy; its writes cannot redefine the checked state.
func ValidateState(t types.PortableType, b types.Behavior, state map[string]string) error {
	if !Complete(b) {
		return fmt.Errorf("missing behavior")
	}
	if state == nil {
		return fmt.Errorf("state is absent")
	}
	if err := t.ValidateCreateState(state); err != nil {
		return err
	}
	return b.ValidateState(maps.Clone(state))
}

// State folds one state effect with pristine comparison inputs. A missing
// image may be interpreted only by an explicitly supplied reducer (for
// example a privately selected legacy resolver); portable behavior refuses it.
// There is no built-in legacy, cached-state or latest-definition fallback.
func State(t types.PortableType, b types.Behavior, before map[string]string, effect types.StateEffect) (map[string]string, error) {
	if !Complete(b) {
		return nil, fmt.Errorf("missing behavior")
	}
	before = maps.Clone(before)
	image := maps.Clone(effect.PostImage)
	payload := maps.Clone(effect.Payload)
	if effect.Kind == events.KindCreated {
		if before != nil {
			return nil, fmt.Errorf("second creation")
		}
	} else {
		if effect.Kind != events.KindStateUpdated && effect.Kind != events.KindLifecycleTransition {
			return nil, fmt.Errorf("unknown state effect")
		}
		if err := ValidateState(t, b, before); err != nil {
			return nil, err
		}
	}
	if image != nil {
		if err := ValidateState(t, b, image); err != nil {
			return nil, err
		}
	}
	after, err := b.Reduce(maps.Clone(before), types.StateEffect{Kind: effect.Kind, Payload: maps.Clone(payload), PostImage: maps.Clone(image)})
	if err != nil {
		return nil, err
	}
	after = maps.Clone(after)
	if err := ValidateState(t, b, after); err != nil {
		return nil, err
	}
	if image != nil && !maps.Equal(image, after) {
		return nil, fmt.Errorf("reducer/image mismatch")
	}
	lc := t.LifecycleField()
	switch effect.Kind {
	case events.KindCreated:
		if err := b.ValidateCreate(maps.Clone(after)); err != nil {
			return nil, err
		}
		for k, v := range payload {
			if got, ok := after[k]; !ok || got != v {
				return nil, fmt.Errorf("creation payload mismatch")
			}
		}
	case events.KindStateUpdated:
		if lc != "" && before[lc] != after[lc] {
			return nil, fmt.Errorf("state effect changes lifecycle")
		}
		if payload != nil {
			for k, v := range payload {
				if err := t.ValidateUpdate(map[string]string{k: v}); err != nil {
					return nil, err
				}
				if after[k] != v {
					return nil, fmt.Errorf("state payload mismatch")
				}
			}
			for k, v := range after {
				if before[k] != v {
					if value, ok := payload[k]; !ok || value != v {
						return nil, fmt.Errorf("state change absent from payload")
					}
				}
			}
		}
	case events.KindLifecycleTransition:
		if err := t.ValidateLifecycleTransition(before[lc], after[lc]); err != nil {
			return nil, err
		}
		if payload != nil && (len(payload) != 2 || payload["from"] != before[lc] || payload["to"] != after[lc]) {
			return nil, fmt.Errorf("lifecycle payload mismatch")
		}
	}
	return after, nil
}

// Relationship folds one accepted addition or removal, never an ordinary no-op.
// Duplicate accepted additions and absent accepted removals are refused.
func Relationship(id core.CanonicalIdentity, before []core.Relationship, evt events.CanonicalEvent) ([]core.Relationship, error) {
	set, err := newRelationshipSet(id, before)
	if err != nil {
		return nil, err
	}
	if err := set.Apply(evt); err != nil {
		return nil, err
	}
	return set.List(), nil
}

// RelationshipSet is one object's relationships while a history is folded. It
// keeps the order of addition, and each Contains or Apply takes constant time
// on average, so folding a history costs time linear in its length.
type RelationshipSet struct {
	id core.CanonicalIdentity
	// order holds the relationships oldest first. A removed one leaves a zero
	// value behind until compaction.
	order []core.Relationship
	index map[core.Relationship]int // position in order of each one present
	// visited counts the slots of order walked so far, so that tests can bound
	// the work of a fold without timing it.
	visited int
}

// NewRelationshipSet returns the empty set of the object id.
func NewRelationshipSet(id core.CanonicalIdentity) *RelationshipSet {
	return &RelationshipSet{id: id, index: map[core.Relationship]int{}}
}

func newRelationshipSet(id core.CanonicalIdentity, initial []core.Relationship) (*RelationshipSet, error) {
	s := NewRelationshipSet(id)
	s.order = slices.Clone(initial)
	s.visited = len(initial)
	for i, rel := range initial {
		if _, dup := s.index[rel]; dup || rel.Source != id || rel.Type == "" || rel.Target == "" {
			return nil, fmt.Errorf("invalid relationship set")
		}
		s.index[rel] = i
	}
	return s, nil
}

// Contains reports whether the relationship is present.
func (s *RelationshipSet) Contains(rel core.Relationship) bool {
	_, ok := s.index[rel]
	return ok
}

// Apply folds one accepted relationship effect. A refused effect changes
// nothing.
func (s *RelationshipSet) Apply(evt events.CanonicalEvent) error {
	if evt.CanonicalID != s.id || s.id == "" || evt.PostImage != nil || len(evt.Payload) != 2 {
		return fmt.Errorf("malformed relationship effect")
	}
	rel := core.Relationship{Source: s.id, Type: core.RelationshipType(evt.Payload["relationship_type"]), Target: core.CanonicalIdentity(evt.Payload["target"])}
	if rel.Type == "" || rel.Target == "" {
		return fmt.Errorf("incomplete relationship")
	}
	at, present := s.index[rel]
	switch evt.Kind {
	case events.KindRelationshipAdded:
		if present {
			return fmt.Errorf("duplicate accepted addition")
		}
		s.index[rel] = len(s.order)
		s.order = append(s.order, rel)
	case events.KindRelationshipRemoved:
		if !present {
			return fmt.Errorf("absent accepted removal")
		}
		delete(s.index, rel)
		s.order[at] = core.Relationship{}
		// Compact once removed entries outnumber present ones.
		if len(s.order) > 2*len(s.index) {
			s.compact()
		}
	default:
		return fmt.Errorf("unknown relationship effect")
	}
	return nil
}

func (s *RelationshipSet) compact() {
	s.visited += len(s.order)
	kept := s.order[:0]
	for _, rel := range s.order {
		if rel != (core.Relationship{}) {
			s.index[rel] = len(kept)
			kept = append(kept, rel)
		}
	}
	s.order = kept
}

// List returns a copy of the relationships present, oldest first. It is nil
// only when the set never held any.
func (s *RelationshipSet) List() []core.Relationship {
	if s.order == nil {
		return nil
	}
	out := make([]core.Relationship, 0, len(s.index))
	s.visited += len(s.order)
	for _, rel := range s.order {
		if rel != (core.Relationship{}) {
			out = append(out, rel)
		}
	}
	return out
}

// CloneHistory preserves order, envelope fields, and nil/empty presence.
func CloneHistory(history []events.CanonicalEvent) []events.CanonicalEvent {
	out := slices.Clone(history)
	for i := range out {
		out[i].Payload = maps.Clone(out[i].Payload)
		out[i].PostImage = maps.Clone(out[i].PostImage)
	}
	return out
}
