// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Brafford Labs, LLC

package interchange_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"unicode/utf8"

	"github.com/governedobjects/governed-objects-go/interchange"
	"github.com/governedobjects/governed-objects-go/runtime"
)

// withSource is a valid artifact whose provenance source is the given JSON
// string content, byte for byte.
func withSource(t testing.TB, content string) []byte {
	t.Helper()
	raw, err := json.Marshal(exportedCase(t))
	if err != nil {
		t.Fatal(err)
	}
	old := []byte(`"source_implementation":"seed"`)
	if bytes.Count(raw, old) != 1 {
		t.Fatal("the seed lacks its source implementation")
	}
	return bytes.Replace(raw, old, []byte(`"source_implementation":"`+content+`"`), 1)
}

// Text that cannot be kept as written is refused, never repaired with U+FFFD.
func TestP9DecodeArtifactNeverRepairsText(t *testing.T) {
	for name, content := range map[string]string{
		"invalid-byte":              "a\xffb",
		"truncated-sequence":        "a\xc3",
		"overlong-encoding":         "\xc0\xaf",
		"encoded-surrogate":         "\xed\xa0\x80",
		"lone-high-surrogate":       `\ud800`,
		"lone-low-surrogate":        `\udc00`,
		"high-then-text":            `\ud800x`,
		"high-then-other-escape":    `\ud800\n`,
		"high-then-ordinary-escape": `\ud800\u0041`,
		"two-high":                  `\ud800\ud800`,
		"reversed-pair":             `\udc00\ud800`,
		"upper-case-hex":            `\uDBFF`,
	} {
		t.Run(name, func(t *testing.T) {
			bundle, refusal := interchange.DecodeArtifact(withSource(t, content))
			if refusal == nil || refusal.Code != "MALFORMED_ARTIFACT" || bundle != nil {
				t.Fatalf("not refused: %v", refusal)
			}
		})
	}
	// A member name is text too.
	raw := bytes.Replace(withSource(t, "seed"), []byte(`"title"`), []byte(`"\ud800"`), 1)
	if _, refusal := interchange.DecodeArtifact(raw); refusal == nil || refusal.Code != "MALFORMED_ARTIFACT" {
		t.Fatalf("a lone surrogate in a member name was not refused: %v", refusal)
	}
	// What is well formed is kept exactly, the replacement character included.
	for content, want := range map[string]string{
		`\ud83d\ude00`: "\U0001F600",
		`\uD83D\uDE01`: "\U0001F601",
		`\ufffd`:       "\ufffd",
		"\ufffd!":      "\ufffd!",
		`\\ud800`:      `\ud800`,
		`\\\u0041`:     `\A`,
		"h\u00e9llo":   "h\u00e9llo",
		`\ud7ff\ue000`: "\ud7ff\ue000",
	} {
		bundle, refusal := interchange.DecodeArtifact(withSource(t, content))
		if refusal != nil || bundle.SourceImplementation != want {
			t.Errorf("%q: %v", content, refusal)
		}
	}
}

// keptAsWritten: what decodes was valid UTF-8, and holds U+FFFD only if the text
// wrote it, as itself or as an escape.
func keptAsWritten(t testing.TB, data []byte, bundle runtime.ImportBundle) {
	t.Helper()
	if !utf8.Valid(data) {
		t.Fatal("text that is not UTF-8 was decoded")
	}
	decoded, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	wrote := bytes.ContainsRune(data, utf8.RuneError) || bytes.Contains(bytes.ToLower(data), []byte(`\ufffd`))
	if bytes.ContainsRune(decoded, utf8.RuneError) && !wrote {
		t.Fatal("decoding repaired the text")
	}
}
