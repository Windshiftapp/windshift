package scm

import (
	"regexp"
	"strings"

	"windshift/internal/models"
)

// agentMentionRE finds the trigger token as a whole word, case-insensitively.
// "@agentic" does not match. Markdown context and email shape are checked
// separately so a quoted, coded, or addressed token is not a request.
var agentMentionRE = regexp.MustCompile(`(?i)` + regexp.QuoteMeta(models.DefaultAgentTriggerToken) + `\b`)

// hasAgentTrigger reports whether body contains an agent mention that should
// start a continuation. Fenced code (``` or ~~~, through EOF if unclosed),
// blockquote lines, and inline code spans are ignored. The token must not be
// an email local-part or a domain.
func hasAgentTrigger(body string) bool {
	visible := stripTriggerNoise(body)
	for _, loc := range agentMentionRE.FindAllStringIndex(visible, -1) {
		if agentMentionIsRequest(visible, loc[0], loc[1]) {
			return true
		}
	}
	return false
}

// agentMentionIsRequest reports whether the mention is a request rather than
// an address. "@agent.example" is a domain; "please @agent." is the end of a
// sentence.
func agentMentionIsRequest(text string, start, end int) bool {
	if start > 0 && isEmailPrefixByte(text[start-1]) {
		return false
	}
	if end < len(text) && text[end] == '.' && end+1 < len(text) && isASCIIAlnum(text[end+1]) {
		return false
	}
	return true
}

func isEmailPrefixByte(b byte) bool {
	return isASCIIWord(b) || b == '.' || b == '+' || b == '-'
}

func isASCIIWord(b byte) bool {
	return isASCIIAlnum(b) || b == '_'
}

func isASCIIAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

// stripTriggerNoise drops text that cannot be a request: fenced code blocks,
// blockquote lines (0-3 leading spaces, then '>'), and inline code spans.
// Indented code blocks of 4 spaces are left alone.
func stripTriggerNoise(body string) string {
	var b strings.Builder
	b.Grow(len(body))
	rest := body
	for len(rest) > 0 {
		line, next, nl := cutTriggerLine(rest)
		rest = next
		if char, n, ok := openingFence(line); ok {
			for len(rest) > 0 {
				fl, n2, _ := cutTriggerLine(rest)
				rest = n2
				if closingFence(fl, char, n) {
					break
				}
			}
			b.WriteByte('\n')
			continue
		}
		if isBlockquoteLine(line) {
			b.WriteByte('\n')
			continue
		}
		b.WriteString(line)
		if nl {
			b.WriteByte('\n')
		}
	}
	return stripInlineCode(b.String())
}

func cutTriggerLine(s string) (line, rest string, nl bool) {
	i := strings.IndexByte(s, '\n')
	if i < 0 {
		return strings.TrimRight(s, "\r"), "", false
	}
	return strings.TrimRight(s[:i], "\r"), s[i+1:], true
}

// openingFence reports the fence character and run length when line opens a
// code fence. A backtick fence's info string cannot itself contain a backtick.
func openingFence(line string) (char byte, n int, ok bool) {
	i := leadingFenceSpaces(line)
	if i >= len(line) {
		return 0, 0, false
	}
	c := line[i]
	if c != '`' && c != '~' {
		return 0, 0, false
	}
	j := i
	for j < len(line) && line[j] == c {
		j++
	}
	if j-i < 3 {
		return 0, 0, false
	}
	if c == '`' && strings.Contains(line[j:], "`") {
		return 0, 0, false
	}
	return c, j - i, true
}

func closingFence(line string, char byte, n int) bool {
	i := leadingFenceSpaces(line)
	j := i
	for j < len(line) && line[j] == char {
		j++
	}
	if j-i < n {
		return false
	}
	for k := j; k < len(line); k++ {
		if line[k] != ' ' && line[k] != '\t' {
			return false
		}
	}
	return true
}

func leadingFenceSpaces(line string) int {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	return i
}

func isBlockquoteLine(line string) bool {
	i := leadingFenceSpaces(line)
	return i < len(line) && line[i] == '>'
}

// stripInlineCode blanks matched inline code spans, leaving a space so text
// on either side cannot join into a token. A span cannot cross a blank line.
func stripInlineCode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '`' {
			b.WriteByte(s[i])
			i++
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		if j := backtickRun(s, i+n, n); j >= 0 {
			b.WriteByte(' ')
			i = j + n
			continue
		}
		b.WriteString(s[i : i+n])
		i += n
	}
	return b.String()
}

// backtickRun returns the index of a run of n backticks at or after from.
// The search stays in that paragraph: a blank line means there is no closer.
func backtickRun(s string, from, n int) int {
	for i := from; i < len(s); {
		if s[i] == '\n' || s[i] == '\r' {
			if blankLineAt(s, i) {
				return -1
			}
			i += newlineLen(s, i)
			continue
		}
		if s[i] != '`' {
			i++
			continue
		}
		m := 0
		for i+m < len(s) && s[i+m] == '`' {
			m++
		}
		if m == n {
			return i
		}
		i += m
	}
	return -1
}

// blankLineAt reports whether a blank line begins at i. A blank line is
// "\n\n", "\r\n\r\n", or a line break plus a line of only spaces and tabs.
func blankLineAt(s string, i int) bool {
	n := newlineLen(s, i)
	if n == 0 {
		return false
	}
	j := i + n
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	return newlineLen(s, j) > 0
}

func newlineLen(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	if s[i] == '\n' {
		return 1
	}
	if s[i] == '\r' {
		if i+1 < len(s) && s[i+1] == '\n' {
			return 2
		}
		return 1
	}
	return 0
}
