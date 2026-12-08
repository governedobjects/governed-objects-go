// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange

// encoding/json replaces what it cannot represent with U+FFFD and carries on.
// An artifact is refused instead, so that what is restored is what was written.

import (
	"strconv"
	"unicode/utf8"
)

// checkText refuses text that is not valid UTF-8 or that escapes half of a
// surrogate pair. It allocates nothing for text it accepts. A backslash occurs
// only inside strings in JSON; other text is refused by the parser anyway.
func checkText(data []byte) string {
	if !utf8.Valid(data) {
		return "artifact text is not valid UTF-8"
	}
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		r, ok := escapedUnit(data[i:])
		if !ok {
			i++ // another escape: skip the character it escapes
			continue
		}
		i += 5
		switch {
		case r >= 0xDC00 && r <= 0xDFFF:
			return "artifact text escapes a low surrogate with no high surrogate before it"
		case r >= 0xD800 && r <= 0xDBFF:
			low, ok := escapedUnit(data[i+1:])
			if !ok || low < 0xDC00 || low > 0xDFFF {
				return "artifact text escapes a high surrogate with no low surrogate after it"
			}
			i += 6
		}
	}
	return ""
}

// escapedUnit reads the \uXXXX escape that data starts with, if it does.
func escapedUnit(data []byte) (uint64, bool) {
	if len(data) < 6 || data[0] != '\\' || data[1] != 'u' {
		return 0, false
	}
	r, err := strconv.ParseUint(string(data[2:6]), 16, 16)
	return r, err == nil
}
