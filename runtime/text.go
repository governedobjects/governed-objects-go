// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package runtime

// A Go string holds any bytes; stored content is Unicode text. What is not
// would be replaced by an encoder later, so it is refused on the way in. Native
// writes are checked where their event is made (newEvent), and import in the
// one walk it already makes over a bundle (ImportLimits.check).

import "unicode/utf8"

const reasonNotUnicode = "text is not valid Unicode"

// validText reports whether every value is valid Unicode: well-formed UTF-8,
// which admits no encoded surrogate.
func validText(values ...string) bool {
	for _, v := range values {
		if !utf8.ValidString(v) {
			return false
		}
	}
	return true
}

// validFields checks the values of a payload or state image. Its names need no
// check: each is one the runtime writes or a declared field, which type
// registration has checked.
func validFields(fields map[string]string) bool {
	for _, v := range fields {
		if !validText(v) {
			return false
		}
	}
	return true
}
