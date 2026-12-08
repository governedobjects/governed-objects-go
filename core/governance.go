// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package core

// GovernanceReference is an opaque, type-scoped reference to locally
// configured governance, recorded on an object at creation.
//
// EXPERIMENTAL. It is never recomputed after creation and grants nothing. For a
// restored object it can only withhold: while the reference does not resolve,
// operations on the object are denied (PRC-GOV-001).
type GovernanceReference string
