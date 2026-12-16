package command

import "strings"

func MapUnquoted(s string, f func(string) string) string {
	var b strings.Builder
	for {
		open := strings.IndexByte(s, '"')
		if open < 0 {
			b.WriteString(f(s))
			return b.String()
		}
		b.WriteString(f(s[:open]))
		end := closingQuote(s, open+1)
		if end < 0 {
			b.WriteString(s[open:])
			return b.String()
		}
		b.WriteString(s[open : end+1])
		s = s[end+1:]
	}
}

func closingQuote(s string, from int) int {
	for i := from; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}
