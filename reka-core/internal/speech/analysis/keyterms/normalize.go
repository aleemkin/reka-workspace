package keyterms

import (
	"strings"
	"unicode"
)

var numberWordMap = map[string]string{
	"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4",
	"five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9",
	"ten": "10", "eleven": "11", "twelve": "12", "thirteen": "13",
	"fourteen": "14", "fifteen": "15", "sixteen": "16", "seventeen": "17",
	"eighteen": "18", "nineteen": "19", "twenty": "20",
	"first": "1st", "second": "2nd", "third": "3rd", "fourth": "4th",
	"fifth": "5th", "sixth": "6th", "seventh": "7th", "eighth": "8th",
	"ninth": "9th", "tenth": "10th",
}

// NormalizeText lowercases text, converts spoken number words to digits, and removes punctuation.
func NormalizeText(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			sb.WriteRune(r)
		} else {
			sb.WriteRune(' ')
		}
	}

	rawTokens := strings.Fields(sb.String())
	normTokens := make([]string, 0, len(rawTokens))
	for _, tok := range rawTokens {
		if num, ok := numberWordMap[tok]; ok {
			normTokens = append(normTokens, num)
		} else {
			normTokens = append(normTokens, tok)
		}
	}

	return strings.Join(normTokens, " ")
}
