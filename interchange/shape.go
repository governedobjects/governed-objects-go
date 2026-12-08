// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange

// Decoding builds every JSON value in memory, and a value that takes two bytes
// of text can take a few hundred bytes decoded. checkShape bounds that before
// anything is built.

import (
	"fmt"

	"github.com/governedobjects/governed-objects-go/runtime"
)

// checkShape counts the values of JSON text, its objects and lists, and the depth
// of its nesting, and refuses text over a limit. A value is an object, a list, a
// string, a number, true, false or null; member names are not counted. It allocates
// nothing while the text is within the limits, makes one pass, and does not
// validate: whatever it lets through is still parsed and checked. On text that
// is not JSON the count covers at least everything a parser reads before it
// fails.
func checkShape(data []byte, limits runtime.ImportLimits) *runtime.ImportRefusal {
	maxValues, maxContainers, maxDepth := limits.MaxArtifactValues, limits.MaxArtifactContainers, limits.MaxArtifactDepth
	values, containers, depth := 0, 0, 0
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case ' ', '\t', '\n', '\r', ',', ':':
			continue
		case '}', ']':
			depth--
			continue
		case '{', '[':
			if depth++; depth > maxDepth {
				return overShape("MaxArtifactDepth", maxDepth, "levels of nesting")
			}
			if containers++; containers > maxContainers {
				return overShape("MaxArtifactContainers", maxContainers, "objects and lists")
			}
		case '"':
			for i++; i < len(data) && data[i] != '"'; i++ {
				if data[i] == '\\' {
					i++
				}
			}
			next := i + 1
			for next < len(data) && isSpace(data[next]) {
				next++
			}
			if next < len(data) && data[next] == ':' {
				continue // a member name
			}
		default:
			for i+1 < len(data) && !endsLiteral(data[i+1]) {
				i++
			}
		}
		if values++; values > maxValues {
			return overShape("MaxArtifactValues", maxValues, "values")
		}
	}
	return nil
}

// raiseHint tells a host how to accept text that is over a limit.
const raiseHint = "; a host raises it in the runtime.ImportLimits it passes to DecodeArtifactWithin"

func overShape(limit string, maximum int, what string) *runtime.ImportRefusal {
	return &runtime.ImportRefusal{Code: runtime.ImportLimitExceeded,
		Message: fmt.Sprintf("artifact %s exceed %s (%d)%s", what, limit, maximum, raiseHint)}
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// endsLiteral reports whether c cannot continue a number or a name.
func endsLiteral(c byte) bool {
	switch c {
	case ',', ':', '{', '}', '[', ']', '"':
		return true
	}
	return isSpace(c)
}
