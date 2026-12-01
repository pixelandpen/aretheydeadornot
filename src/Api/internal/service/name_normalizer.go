package service

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Normalize normalizes a person's name for index-backed case- and accent-insensitive lookups:
// trims whitespace, collapses internal whitespace, removes diacritics, and lowercases.
func NormalizeName(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return ""
	}

	decomposed := norm.NFD.String(trimmed)
	var sb strings.Builder
	sb.Grow(len(decomposed))
	prevWasSpace := false

	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsSpace(r) {
			if !prevWasSpace {
				sb.WriteByte(' ')
				prevWasSpace = true
			}
		} else {
			sb.WriteRune(unicode.ToLower(r))
			prevWasSpace = false
		}
	}

	return norm.NFC.String(strings.TrimSpace(sb.String()))
}
