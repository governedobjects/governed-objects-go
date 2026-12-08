// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime

// Audit records are operational evidence about requests, separate from
// Canonical History (EVT-SEPARATE-001). They are not content of any object:
// the runtime hands them to a sink and never returns them with a record.

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/events"
)

const (
	// DefaultAuditCapacity is the number of audit records the default sink of a
	// Runtime retains. Older records are discarded.
	DefaultAuditCapacity = 1024
	// MaxAuditDetailBytes bounds the Detail of every audit record, which can
	// repeat text a requester supplied.
	MaxAuditDetailBytes = 512
)

// AuditSink receives the runtime's audit records. A sink is a trusted
// integration: Record is called while the runtime lock is held, so it must
// return promptly and must not reenter the Runtime. The sink decides what is
// retained and for how long.
type AuditSink interface {
	Record(events.AuditRecord)
}

// AuditRing is a bounded in-memory AuditSink that keeps the most recent
// records. It is safe for concurrent use.
type AuditRing struct {
	mu       sync.Mutex
	capacity int
	records  []events.AuditRecord
	next     int // oldest record once the ring is full
}

// NewAuditRing returns a ring retaining at most capacity records. A capacity of
// zero or less retains none.
func NewAuditRing(capacity int) *AuditRing {
	return &AuditRing{capacity: max(capacity, 0)}
}

// Record keeps rec, discarding the oldest record when the ring is full.
func (a *AuditRing) Record(rec events.AuditRecord) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.capacity == 0:
	case len(a.records) < a.capacity:
		a.records = append(a.records, rec)
	default:
		a.records[a.next] = rec
		a.next = (a.next + 1) % a.capacity
	}
}

// Records returns a copy of the retained records, oldest first.
func (a *AuditRing) Records() []events.AuditRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]events.AuditRecord, 0, len(a.records))
	out = append(out, a.records[a.next:]...)
	return append(out, a.records[:a.next]...)
}

// SetAuditSink replaces the sink that receives audit records; nil installs a
// new default ring. It is a trusted administrative surface, like Inspect.
func (r *Runtime) SetAuditSink(s AuditSink) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s == nil {
		s = NewAuditRing(DefaultAuditCapacity)
	}
	r.auditSink = s
}

// AuditRecords returns the records retained by the installed sink when that
// sink is an *AuditRing, as the default is, and nil otherwise. It is a trusted
// administrative surface, like Inspect, not an authorized endpoint: the records
// can name actors and objects.
func (r *Runtime) AuditRecords() []events.AuditRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ring, ok := r.auditSink.(*AuditRing); ok {
		return ring.Records()
	}
	return nil
}

// audit records a request about an existing object. It never changes the
// object.
func (r *Runtime) audit(id core.CanonicalIdentity, kind, detail string) {
	if _, ok := r.store.Get(id); !ok {
		return
	}
	r.auditSink.Record(events.AuditRecord{Sequence: r.store.NextAuditSequence(), Kind: kind, CanonicalID: id, Detail: boundDetail(detail), Timestamp: time.Now().UTC()})
}

// boundDetail cuts detail to MaxAuditDetailBytes at a character boundary and
// releases the longer original.
func boundDetail(detail string) string {
	if len(detail) <= MaxAuditDetailBytes {
		return detail
	}
	n := MaxAuditDetailBytes
	for n > 0 && !utf8.RuneStart(detail[n]) {
		n--
	}
	return strings.Clone(detail[:n])
}

func unauthorizedDetail(actor core.Actor) string {
	return fmt.Sprintf("actor %q unauthorized", actor)
}
