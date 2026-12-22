package session

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only completion metadata crosses the socket. The server resolves references
// against the chat's own working directory when submitting a prompt.
type Skill struct {
	Name, Description string
	Path              string `json:"-"`
	Native            bool   `json:"-"`
}

func skillChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_.:", r)
}

// SkillToken returns the byte range of the $name at the cursor, including
// any remaining name to its right. A bare $ starts completion.
func SkillToken(text string, cursor int) (start, end int, ok bool) {
	start = cursor
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		if !skillChar(r) {
			break
		}
		start -= size
	}
	if start == 0 || text[start-1] != '$' {
		return 0, 0, false
	}
	start--
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		if !unicode.IsSpace(r) && !strings.ContainsRune("([{", r) {
			return 0, 0, false
		}
	}
	end = cursor
	for end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		if !skillChar(r) {
			break
		}
		end += size
	}
	for end > start+1 && (text[end-1] == '.' || text[end-1] == ':') {
		end--
	}
	if cursor > end || (end < len(text) && strings.IndexByte("/=$", text[end]) >= 0) {
		return 0, 0, false
	}
	return start, end, true
}
