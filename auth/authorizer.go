// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package auth

import "github.com/governedobjects/governed-objects-go/core"

// Capability names an authorized action on a type (AUTH-BASE-001).
type Capability string

const (
	CapRead               Capability = "read"
	CapUpdate             Capability = "update"
	CapTransition         Capability = "transition"
	CapAddRelationship    Capability = "add_relationship"
	CapRemoveRelationship Capability = "remove_relationship"
	CapCreate             Capability = "create"
	// CapImport grants privileged new-target interchange import
	// (EXPERIMENTAL).
	CapImport Capability = "import"
)

// Authorizer evaluates whether an actor may perform an action (AUTH-BASE-001).
type Authorizer interface {
	Allowed(actor core.Actor, action core.Action, typeID core.TypeIdentity) bool
}

// StaticAuthorizer is a simple capability map sufficient for Core exercise.
// Every grant applies to the Type Identity it is listed under, unless it is
// explicitly granted across all types.
type StaticAuthorizer struct {
	grants map[core.Actor]actorGrants
}

type actorGrants struct {
	allTypes map[Capability]bool
	byType   map[core.TypeIdentity]map[Capability]bool
}

func NewStaticAuthorizer() *StaticAuthorizer {
	return NewGrantAuthorizer(nil)
}

// Grants lists one actor's capabilities.
type Grants struct {
	// AllTypes capabilities apply to every Type Identity. A request that names
	// no type, such as import, is covered only here.
	AllTypes []Capability
	// ByType capabilities apply only to the Type Identity they are listed under.
	ByType map[core.TypeIdentity][]Capability
}

// NewGrantAuthorizer builds a StaticAuthorizer from explicit grants
// (EXPERIMENTAL: fixture actors are configured
// out of band rather than hard-coded).
func NewGrantAuthorizer(grants map[core.Actor]Grants) *StaticAuthorizer {
	out := make(map[core.Actor]actorGrants, len(grants))
	for actor, g := range grants {
		byType := make(map[core.TypeIdentity]map[Capability]bool, len(g.ByType))
		for id, caps := range g.ByType {
			byType[id] = capabilitySet(caps)
		}
		out[actor] = actorGrants{allTypes: capabilitySet(g.AllTypes), byType: byType}
	}
	return &StaticAuthorizer{grants: out}
}

func capabilitySet(caps []Capability) map[Capability]bool {
	set := make(map[Capability]bool, len(caps))
	for _, c := range caps {
		set[c] = true
	}
	return set
}

func (a *StaticAuthorizer) Allowed(actor core.Actor, action core.Action, typeID core.TypeIdentity) bool {
	c := actionToCapability(action)
	if c == "" {
		return false
	}
	g := a.grants[actor]
	return g.allTypes[c] || (typeID != "" && g.byType[typeID][c])
}

func actionToCapability(action core.Action) Capability {
	switch action {
	case core.ActionCreate:
		return CapCreate
	case core.ActionRead:
		return CapRead
	case core.ActionUpdate:
		return CapUpdate
	case core.ActionTransition:
		return CapTransition
	case core.ActionAddRelationship:
		return CapAddRelationship
	case core.ActionRemoveRelationship:
		return CapRemoveRelationship
	case core.ActionImport:
		return CapImport
	default:
		return ""
	}
}
