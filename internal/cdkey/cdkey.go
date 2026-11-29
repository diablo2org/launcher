// Package cdkey tidies the CD keys a player types in and keeps them out of
// anything the launcher writes down. Only a key's shape is checked (Valid):
// nobody can check ownership any more, and the game starts without one.
package cdkey

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// alphabet is the characters Diablo II keys are written in.
const alphabet = "246789BCDEFGHJKMNPRTVWXZ"

// Normalise trims a key, upper-cases it and drops spaces and hyphens, the
// way keys are printed on the box and in the Blizzard account.
func Normalise(key string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, key)
}

// alphabet26 is the characters 26-character keys are written in: the same
// as 16-character keys plus Y (they're base 25, like Warcraft III keys).
const alphabet26 = alphabet + "Y"

// shape is a whole normalised key: 16 key characters, or 26 of the longer
// keys' alphabet.
var shape = regexp.MustCompile(`^(?:[` + alphabet + `]{16}|[` + alphabet26 + `]{26})$`)

// Valid reports whether a normalised key has the shape of a Diablo II key:
// 16 or 26 characters from the keys' alphabets. It catches typos, not fakes.
func Valid(key string) bool {
	return shape.MatchString(key)
}

// keyLike is a run of key characters, perhaps in hyphenated groups. Redact
// only replaces runs of 16 or 26 characters, the two lengths keys come in.
var keyLike = regexp.MustCompile(`(?i)\b[` + alphabet26 + `](?:-?[` + alphabet26 + `]){15,25}\b`)

// spaced is a key in the groups it's printed in, 4-4-4-4 or 6-4-6-4-6,
// separated by spaces. Spaces only between whole groups: a space anywhere
// would let a match run on into the word before the key, so that the run
// is the wrong length and the key itself is missed.
var spaced = regexp.MustCompile(`(?i)\b(?:` + groups(4, 4, 4, 4) + `|` + groups(6, 4, 6, 4, 6) + `)\b`)

func groups(sizes ...int) string {
	parts := make([]string, len(sizes))
	for i, n := range sizes {
		parts[i] = fmt.Sprintf("[%s]{%d}", alphabet26, n)
	}
	return strings.Join(parts, " ")
}

// Redaction replaces a key wherever it is found.
const Redaction = "[CD key]"

// Redact replaces the given keys, however they're spaced or cased, and
// anything else shaped like a key: 16 or 26 key characters with both
// letters and digits, optionally in hyphenated groups or in the groups keys
// are printed in, separated by spaces.
func Redact(data []byte, keys ...string) []byte {
	for _, k := range keys {
		k = Normalise(k)
		if len(k) < 4 {
			// Too short to stand for anything but itself.
			continue
		}
		var b strings.Builder
		b.WriteString("(?i)")
		for i, r := range k {
			if i > 0 {
				b.WriteString(`[-\s]*`)
			}
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
		data = regexp.MustCompile(b.String()).ReplaceAllLiteral(data, []byte(Redaction))
	}

	replace := func(m []byte) []byte {
		if !looksLikeKey(m) {
			return m
		}
		return []byte(Redaction)
	}
	data = spaced.ReplaceAllFunc(data, replace)
	return keyLike.ReplaceAllFunc(data, replace)
}

func looksLikeKey(m []byte) bool {
	var n int
	var letter, digit bool
	for _, c := range m {
		switch {
		case c == '-' || c == ' ':
			continue
		case c >= '0' && c <= '9':
			digit = true
		default:
			letter = true
		}
		n++
	}

	return (n == 16 || n == 26) && letter && digit
}
