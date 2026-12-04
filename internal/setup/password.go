package setup

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

// Care's password rules are Django's four validators (care config/settings/base.py
// AUTH_PASSWORD_VALIDATORS). Hello checks them here, so a weak password is caught on the account
// screen, not minutes later when the setup script runs; the script checks again with Django.

// common-passwords.txt.gz is Django's list (django/contrib/auth, BSD licence; 20,000 passwords
// by Royce Williams), copied from the Care image.
//
//go:embed common-passwords.txt.gz
var commonGz []byte

var common = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	zr, err := gzip.NewReader(bytes.NewReader(commonGz))
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		out[strings.TrimSpace(sc.Text())] = true
	}
	return out
})

var nonWord = regexp.MustCompile(`\W+`)

// CheckPassword returns what is wrong with password for the account, in plain words, or "".
func CheckPassword(password string, a Account) string {
	switch {
	case password == "":
		return "Choose a password."
	case len([]rune(password)) < 8:
		return "Use at least 8 characters."
	case isDigits(password):
		return "Add a letter or a symbol, not only numbers."
	case tooSimilar(password, []string{a.Username, a.FirstName, a.LastName, a.Email}):
		return "This is too close to your name or username."
	case common()[strings.ToLower(strings.TrimSpace(password))]:
		return "This password is too common. A short phrase works well."
	}
	return ""
}

func isDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// tooSimilar is Django's UserAttributeSimilarityValidator (max_similarity 0.7).
func tooSimilar(password string, attrs []string) bool {
	const maxSimilarity = 0.7
	p := []rune(strings.ToLower(password))
	for _, v := range attrs {
		if v == "" {
			continue
		}
		v = strings.ToLower(v)
		for _, part := range append(nonWord.Split(v, -1), v) {
			q := []rune(part)
			// exceeds_maximum_length_ratio: a much shorter value can never be similar enough.
			if len(p) >= 10*len(q) && float64(len(q)) < maxSimilarity/2*float64(len(p)) {
				continue
			}
			if quickRatio(p, q) >= maxSimilarity {
				return true
			}
		}
	}
	return false
}

// quickRatio is difflib.SequenceMatcher.quick_ratio: twice the characters in common (as
// multisets) over the total length.
func quickRatio(a, b []rune) float64 {
	if len(a)+len(b) == 0 {
		return 1
	}
	count := map[rune]int{}
	for _, r := range b {
		count[r]++
	}
	matches := 0
	for _, r := range a {
		if count[r] > 0 {
			count[r]--
			matches++
		}
	}
	return 2 * float64(matches) / float64(len(a)+len(b))
}
