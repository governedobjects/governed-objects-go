// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime

// Import limits bound what one restoration request can make the runtime hold
// and do. They are resource limits of this runtime, not rules of the portable
// representation: a bundle over a limit is refused whole, never truncated.

// Defaults for ImportLimits.
const (
	DefaultMaxImportObjects         = 10_000
	DefaultMaxImportEventsPerObject = 100_000
	// Twice the event default, so a history within that limit fits together
	// with the relationships it leaves.
	DefaultMaxImportRelationshipEntriesPerObject = 200_000
	DefaultMaxImportBundleBytes                  = 32 << 20
	DefaultMaxArtifactValues                     = 2_000_000
	DefaultMaxArtifactContainers                 = 500_000
	DefaultMaxArtifactDepth                      = 64
)

// ImportLimits bounds one import. In every field, zero or less selects the
// default; there is no unlimited setting.
type ImportLimits struct {
	// MaxObjects is the number of objects in a bundle.
	MaxObjects int
	// MaxEventsPerObject is the number of history entries of one object.
	MaxEventsPerObject int
	// MaxRelationshipEntriesPerObject is the number of relationship triples one
	// object carries: its current relationships, creation baseline
	// relationships and relationship history entries together.
	MaxRelationshipEntriesPerObject int
	// MaxBundleBytes is the size of a bundle. For artifact text
	// (interchange.DecodeArtifactWithin) it is the length of the text. For an
	// ImportBundle it is the length of every string the bundle holds, plus one
	// for each object, history entry, relationship triple and state field.
	MaxBundleBytes int
	// MaxArtifactValues is the number of JSON values in artifact text: objects,
	// lists, strings, numbers, true, false and null, not member names. It,
	// MaxArtifactContainers and MaxArtifactDepth bound what decoding builds in
	// memory. They apply only to interchange.DecodeArtifactWithin; ImportBundle
	// receives no text.
	MaxArtifactValues int
	// MaxArtifactContainers is the number of objects and lists together in
	// artifact text, the values that cost most to hold.
	MaxArtifactContainers int
	// MaxArtifactDepth is how deeply the objects and lists of artifact text may
	// be nested.
	MaxArtifactDepth int
}

// DefaultImportLimits returns the limits a Runtime applies unless the host sets
// others.
func DefaultImportLimits() ImportLimits {
	return ImportLimits{
		MaxObjects:                      DefaultMaxImportObjects,
		MaxEventsPerObject:              DefaultMaxImportEventsPerObject,
		MaxRelationshipEntriesPerObject: DefaultMaxImportRelationshipEntriesPerObject,
		MaxBundleBytes:                  DefaultMaxImportBundleBytes,
		MaxArtifactValues:               DefaultMaxArtifactValues,
		MaxArtifactContainers:           DefaultMaxArtifactContainers,
		MaxArtifactDepth:                DefaultMaxArtifactDepth,
	}
}

// WithDefaults returns l with every field of zero or less replaced by its
// default.
func (l ImportLimits) WithDefaults() ImportLimits {
	d := DefaultImportLimits()
	for _, f := range []struct {
		value    *int
		fallback int
	}{
		{&l.MaxObjects, d.MaxObjects},
		{&l.MaxEventsPerObject, d.MaxEventsPerObject},
		{&l.MaxRelationshipEntriesPerObject, d.MaxRelationshipEntriesPerObject},
		{&l.MaxBundleBytes, d.MaxBundleBytes},
		{&l.MaxArtifactValues, d.MaxArtifactValues},
		{&l.MaxArtifactContainers, d.MaxArtifactContainers},
		{&l.MaxArtifactDepth, d.MaxArtifactDepth},
	} {
		if *f.value <= 0 {
			*f.value = f.fallback
		}
	}
	return l
}

// SetImportLimits replaces the limits ImportBundle applies. Fields of zero or
// less select their defaults. It is a trusted administrative surface, like
// SetGovernance.
func (r *Runtime) SetImportLimits(l ImportLimits) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.importLimits = l
}

// ImportLimits returns the limits in effect, with defaults filled in.
func (r *Runtime) ImportLimits() ImportLimits {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.importLimits.WithDefaults()
}

// check refuses a bundle that exceeds a limit, or holds a string that is not
// Unicode. l must have its defaults filled
// in. Its own cost is bounded by the limits: counts are compared before the
// lists they bound are walked, and the walk stops at MaxBundleBytes.
func (l ImportLimits) check(b ImportBundle) *ImportRefusal {
	over := func(identity, limit string, maximum int, what string) *ImportRefusal {
		return refuse(ImportLimitExceeded, identity, 0, "%s exceed %s (%d)", what, limit, maximum)
	}
	if len(b.Objects) > l.MaxObjects {
		return over("", "MaxObjects", l.MaxObjects, "objects in the bundle")
	}
	remaining := l.MaxBundleBytes
	notText := false
	// take counts one item and its strings against the bundle size and reports
	// whether the bundle is still within it.
	take := func(item int, values ...string) bool {
		if remaining -= item; remaining < 0 {
			return false
		}
		for _, v := range values {
			if len(v) > remaining {
				remaining = -1
				return false
			}
			remaining -= len(v)
			if !validText(v) {
				notText = true
				return false
			}
		}
		return true
	}
	optional := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	// stopped is the refusal when take reports false.
	stopped := func(identity string) *ImportRefusal {
		if notText {
			return refuse(ImportMalformedArtifact, identity, 0, "%s", reasonNotUnicode)
		}
		return over(identity, "MaxBundleBytes", l.MaxBundleBytes, "bytes in the bundle")
	}
	fields := func(state map[string]string) bool {
		for k, v := range state {
			if !take(1, k, v) {
				return false
			}
		}
		return true
	}
	triples := func(rels []ImportRelationship) bool {
		for _, r := range rels {
			if !take(1, r.Source, r.Type, r.Target) {
				return false
			}
		}
		return true
	}
	if !take(0, optional(b.SpecRevision), b.HistoryCompleteness, b.HistoryPositionModel, b.GovernanceReferenceModel, b.SourceImplementation) {
		return stopped("")
	}
	for _, o := range b.Objects {
		if len(o.History) > l.MaxEventsPerObject {
			return over(o.CanonicalIdentity, "MaxEventsPerObject", l.MaxEventsPerObject, "history entries of the object")
		}
		entries := 0
		// add counts n relationship triples without overflowing.
		add := func(n int) bool {
			if n > l.MaxRelationshipEntriesPerObject-entries {
				return false
			}
			entries += n
			return true
		}
		tooMany := func() *ImportRefusal {
			return over(o.CanonicalIdentity, "MaxRelationshipEntriesPerObject", l.MaxRelationshipEntriesPerObject, "relationship entries of the object")
		}
		if !add(len(o.Relationships)) {
			return tooMany()
		}
		for _, e := range o.History {
			if !add(len(e.BaselineRelationships)) || (e.Relationship != nil && !add(1)) {
				return tooMany()
			}
		}
		if !take(1, o.CanonicalIdentity, o.TypeIdentity, o.TypeVersion, optional(o.GovernanceReference), o.CurrentObjectVersion) ||
			!fields(o.AcceptedState) || !triples(o.Relationships) {
			return stopped(o.CanonicalIdentity)
		}
		for _, e := range o.History {
			if !take(1, e.Effect, e.TypeIdentity, e.TypeVersion, e.ResultingObjectVersion,
				optional(e.Evidence.Actor), optional(e.Evidence.AcceptedAt), optional(e.Evidence.Action), optional(e.Evidence.SourceEventID)) ||
				!fields(e.PostImage) || !triples(e.BaselineRelationships) ||
				(e.Relationship != nil && !triples([]ImportRelationship{*e.Relationship})) {
				return stopped(o.CanonicalIdentity)
			}
		}
	}
	return nil
}
