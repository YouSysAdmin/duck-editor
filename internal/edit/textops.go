package edit

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
)

// CommentStyle holds the comment tokens HardWrap keeps at the start of
// the lines it refills.
type CommentStyle struct {
	Line  []string
	Block [][2]string
}

// wrapLine is a line split into the prefix HardWrap keeps and its text.
type wrapLine struct {
	prefix, body string

	// group tells apart runs of lines that refill together: plain text,
	// one line comment token or block comment lines.
	group string

	// opener marks a line that starts a block comment.
	opener bool
}

// HardWrap refills each paragraph to width. A paragraph is a run of
// lines with text and the same comment kind. Lines holding only a comment
// token, blanks or a block comment end stay as they are. The first line
// keeps its prefix (indent and comment token), the following lines take
// the prefix of the second line, if any, and a trailing newline is kept.
// Lines are joined with nl, the line ending of the document.
func HardWrap(s string, width int, nl string, style CommentStyle) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	trailing := strings.HasSuffix(s, "\n")
	var out []string
	var para []wrapLine
	flush := func() {
		if len(para) > 0 {
			out = append(out, refill(para, width)...)
			para = nil
		}
	}

	for raw := range strings.SplitSeq(strings.TrimSuffix(s, "\n"), "\n") {
		l, ok := splitWrapLine(raw, style)
		if !ok {
			flush()
			out = append(out, raw)

			continue
		}

		if len(para) > 0 && (para[0].group != l.group || l.opener) {
			flush()
		}

		para = append(para, l)
	}

	flush()
	result := strings.Join(out, nl)
	if trailing {
		result += nl
	}

	return result
}

// refill fills the words of a paragraph into lines of at most width.
func refill(para []wrapLine, width int) []string {
	first := para[0]
	next := first.prefix
	switch {
	case len(para) > 1:
		next = para[1].prefix
	case first.opener:
		indent := first.prefix[:len(first.prefix)-len(strings.TrimLeft(first.prefix, " \t"))]
		next = indent + strings.Repeat(" ", utf8.RuneCountInString(first.prefix)-len(indent))
	}

	var words []string
	for _, l := range para {
		words = append(words, strings.Fields(l.body)...)
	}

	var wrapped []string
	prefix, line := first.prefix, ""
	for _, w := range words {
		switch {
		case line == "":
			line = w
		case utf8.RuneCountInString(prefix+line)+1+utf8.RuneCountInString(w) > width:
			wrapped = append(wrapped, prefix+line)
			prefix, line = next, w
		default:
			line += " " + w
		}
	}

	return append(wrapped, prefix+line)
}

// splitWrapLine splits a line into its prefix and text. It reports false
// for a line without text, which HardWrap keeps as it is.
func splitWrapLine(raw string, style CommentStyle) (wrapLine, bool) {
	rest := strings.TrimLeft(raw, " \t")
	indent := raw[:len(raw)-len(rest)]
	var l wrapLine
	for _, b := range style.Block {
		if b[1] != "" && strings.HasPrefix(rest, b[1]) {
			return l, false
		}
	}

	token := ""
	for _, t := range style.Line {
		if strings.HasPrefix(rest, t) && len(t) > len(token) {
			token, l.group = t, "line "+t
		}
	}

	for _, b := range style.Block {
		if b[0] == "" || !strings.HasPrefix(rest, b[0]) || len(b[0]) <= len(token) {
			continue
		}

		token, l.group, l.opener = b[0], "block", true
		// Doc comment openers repeat their last character, as in /**.
		last := b[0][len(b[0])-1:]
		for strings.HasPrefix(rest[len(token):], last) {
			token += last
		}
	}

	if token == "" && starredBlock(style) && (rest == "*" || strings.HasPrefix(rest, "* ")) {
		token, l.group = "*", "block"
	}

	body := rest[len(token):]
	text := strings.TrimLeft(body, " \t")
	l.prefix = indent + token + body[:len(body)-len(text)]
	l.body = text
	if strings.TrimSpace(text) == "" {
		return l, false
	}

	return l, true
}

// starredBlock reports whether a block comment opener ends with a star,
// whose continuation lines start with one too.
func starredBlock(style CommentStyle) bool {
	return slices.ContainsFunc(style.Block, func(b [2]string) bool { return strings.HasSuffix(b[0], "*") })
}

// CompareNumeric orders fragments by their leading number. Fragments
// without one go after the numbers, in text order.
func CompareNumeric(a, b string) int {
	na, okA := parseLeadingNumber(a)
	nb, okB := parseLeadingNumber(b)
	switch {
	case okA && okB:
		return cmp.Or(cmp.Compare(na, nb), strings.Compare(a, b))
	case okA:
		return -1
	case okB:
		return 1
	}

	return strings.Compare(a, b)
}

func parseLeadingNumber(s string) (float64, bool) {
	m := leadingNumber.FindString(s)
	if m == "" {
		return 0, false
	}

	n, err := strconv.ParseFloat(strings.TrimSpace(m), 64)

	return n, err == nil
}

// TrailingWhitespace returns deletions of the spaces and tabs ending the
// lines first to last.
func TrailingWhitespace(text buffer.Rope, first, last int) []Change {
	var changes []Change
	for i := first; i <= last; i++ {
		line := text.LineWithoutEnding(i)
		trimmed := strings.TrimRight(line, " \t")
		if len(trimmed) == len(line) {
			continue
		}

		start := text.LineToChar(i) + utf8.RuneCountInString(trimmed)
		changes = append(changes, Change{From: start, To: text.LineToChar(i) + utf8.RuneCountInString(line)})
	}

	return changes
}

// leadingNumber matches the number a fragment starts with for a numeric
// sort, after leading blanks.
var leadingNumber = regexp.MustCompile(`^\s*[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?`)
