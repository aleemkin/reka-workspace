package phonetic

import (
	"strings"
	"unicode"
)

// DoubleMetaphone computes the primary and secondary phonetic encoding keys for an English word.
func DoubleMetaphone(s string) (primary, secondary string) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) == 0 {
		return "", ""
	}

	var p, sec strings.Builder
	length := len(s)
	current := 0

	for current < length && !unicode.IsLetter(rune(s[current])) {
		current++
	}

	for current < length && p.Len() < 4 {
		c := s[current]
		switch c {
		case 'A', 'E', 'I', 'O', 'U', 'Y':
			if current == 0 {
				p.WriteByte('A')
				sec.WriteByte('A')
			}
			current++
		case 'B':
			p.WriteByte('P')
			sec.WriteByte('P')
			if current+1 < length && s[current+1] == 'B' {
				current += 2
			} else {
				current++
			}
		case 'C':
			if current > 1 && !isVowel(s, current-2) && s[current-1] == 'A' && s[current] == 'C' && current+1 < length && s[current+1] == 'H' && s[current+2] != 'I' && (current+2 >= length || s[current+2] != 'E') {
				p.WriteByte('K')
				sec.WriteByte('K')
				current += 2
			} else if current+1 < length && s[current+1] == 'H' {
				p.WriteByte('X')
				sec.WriteByte('X')
				current += 2
			} else if current+1 < length && (s[current+1] == 'I' || s[current+1] == 'E' || s[current+1] == 'Y') {
				p.WriteByte('S')
				sec.WriteByte('S')
				current += 2
			} else {
				p.WriteByte('K')
				sec.WriteByte('K')
				if current+1 < length && (s[current+1] == 'C' || s[current+1] == 'K' || s[current+1] == 'Q') {
					current += 2
				} else {
					current++
				}
			}
		case 'D':
			if current+1 < length && s[current+1] == 'G' {
				if current+2 < length && (s[current+2] == 'I' || s[current+2] == 'E' || s[current+2] == 'Y') {
					p.WriteByte('J')
					sec.WriteByte('J')
					current += 3
				} else {
					p.WriteString("TK")
					sec.WriteString("TK")
					current += 2
				}
			} else {
				p.WriteByte('T')
				sec.WriteByte('T')
				if current+1 < length && s[current+1] == 'D' {
					current += 2
				} else {
					current++
				}
			}
		case 'F':
			p.WriteByte('F')
			sec.WriteByte('F')
			if current+1 < length && s[current+1] == 'F' {
				current += 2
			} else {
				current++
			}
		case 'G':
			if current+1 < length && s[current+1] == 'H' {
				if current > 0 && !isVowel(s, current-1) {
					p.WriteByte('K')
					sec.WriteByte('K')
				}
				current += 2
			} else if current+1 < length && (s[current+1] == 'I' || s[current+1] == 'E' || s[current+1] == 'Y') {
				p.WriteByte('J')
				sec.WriteByte('K')
				current += 2
			} else {
				p.WriteByte('K')
				sec.WriteByte('K')
				if current+1 < length && s[current+1] == 'G' {
					current += 2
				} else {
					current++
				}
			}
		case 'H':
			if current+1 < length && isVowel(s, current+1) && (current == 0 || isVowel(s, current-1)) {
				p.WriteByte('H')
				sec.WriteByte('H')
				current += 2
			} else {
				current++
			}
		case 'J':
			p.WriteByte('J')
			sec.WriteByte('A')
			if current+1 < length && s[current+1] == 'J' {
				current += 2
			} else {
				current++
			}
		case 'K':
			p.WriteByte('K')
			sec.WriteByte('K')
			if current+1 < length && s[current+1] == 'K' {
				current += 2
			} else {
				current++
			}
		case 'L':
			p.WriteByte('L')
			sec.WriteByte('L')
			if current+1 < length && s[current+1] == 'L' {
				current += 2
			} else {
				current++
			}
		case 'M':
			p.WriteByte('M')
			sec.WriteByte('M')
			if current+1 < length && s[current+1] == 'M' {
				current += 2
			} else {
				current++
			}
		case 'N':
			p.WriteByte('N')
			sec.WriteByte('N')
			if current+1 < length && s[current+1] == 'N' {
				current += 2
			} else {
				current++
			}
		case 'P':
			if current+1 < length && s[current+1] == 'H' {
				p.WriteByte('F')
				sec.WriteByte('F')
				current += 2
			} else {
				p.WriteByte('P')
				sec.WriteByte('P')
				if current+1 < length && s[current+1] == 'P' {
					current += 2
				} else {
					current++
				}
			}
		case 'Q':
			p.WriteByte('K')
			sec.WriteByte('K')
			if current+1 < length && s[current+1] == 'Q' {
				current += 2
			} else {
				current++
			}
		case 'R':
			p.WriteByte('R')
			sec.WriteByte('R')
			if current+1 < length && s[current+1] == 'R' {
				current += 2
			} else {
				current++
			}
		case 'S':
			if current+1 < length && s[current+1] == 'H' {
				p.WriteByte('X')
				sec.WriteByte('X')
				current += 2
			} else {
				p.WriteByte('S')
				sec.WriteByte('S')
				if current+1 < length && (s[current+1] == 'S' || s[current+1] == 'Z') {
					current += 2
				} else {
					current++
				}
			}
		case 'T':
			if current+1 < length && s[current+1] == 'H' {
				p.WriteByte('0')
				sec.WriteByte('T')
				current += 2
			} else if current+1 < length && s[current+1] == 'I' && current+2 < length && (s[current+2] == 'O' || s[current+2] == 'A') {
				p.WriteByte('X')
				sec.WriteByte('X')
				current += 3
			} else {
				p.WriteByte('T')
				sec.WriteByte('T')
				if current+1 < length && s[current+1] == 'T' {
					current += 2
				} else {
					current++
				}
			}
		case 'V':
			p.WriteByte('F')
			sec.WriteByte('F')
			if current+1 < length && s[current+1] == 'V' {
				current += 2
			} else {
				current++
			}
		case 'W':
			if current+1 < length && isVowel(s, current+1) {
				p.WriteByte('A')
				sec.WriteByte('A')
			}
			current++
		case 'X':
			p.WriteString("KS")
			sec.WriteString("KS")
			current++
		case 'Z':
			p.WriteByte('S')
			sec.WriteByte('S')
			if current+1 < length && s[current+1] == 'Z' {
				current += 2
			} else {
				current++
			}
		default:
			current++
		}
	}

	return p.String(), sec.String()
}

func isVowel(s string, idx int) bool {
	if idx < 0 || idx >= len(s) {
		return false
	}
	switch s[idx] {
	case 'A', 'E', 'I', 'O', 'U', 'Y':
		return true
	default:
		return false
	}
}
