// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

// Package closure is the one definition of a closed set of objects, shared by
// export and import: every target of every current relationship of an included
// object is itself included. It has no authority, runtime or store dependency.
package closure

// FirstOutside returns the first target among one object's relationships that
// is not included, and whether there is one.
func FirstOutside[R any](included map[string]bool, relationships []R, target func(R) string) (string, bool) {
	for _, r := range relationships {
		if t := target(r); !included[t] {
			return t, true
		}
	}
	return "", false
}
