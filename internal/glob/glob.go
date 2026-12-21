// Package glob converts path globs to regular expressions. The dialects
// of editorconfig, gitignore and language server document filters share
// one syntax and differ in the options.
package glob

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Options select the dialect of a glob.
type Options struct {
	// Braces turns {a,b} into alternatives, otherwise braces are literal.
	Braces bool

	// NumericRanges turns {1..3} into the numbers of the range.
	NumericRanges bool

	// OptionalDirs lets a leading **/ match no directory at all.
	OptionalDirs bool
}

// never matches no text at all, not even the empty one.
var never = regexp.MustCompile(`[^\x00-\x{10FFFF}]`)

// Compile converts a glob to a regexp over a whole slash separated path.
// A glob without a slash outside its character classes matches the file
// name in any directory. A glob that makes no valid regexp matches
// nothing.
func Compile(glob string, opts Options) *regexp.Regexp {
	if !hasSeparator(glob) {
		return compile("^(?:.*/)?" + Body(glob, opts) + "$")
	}

	return Anchored(glob, opts)
}

// Anchored converts a glob to a regexp that matches the whole path from
// its start, also for a glob without a slash.
func Anchored(glob string, opts Options) *regexp.Regexp {
	return compile("^" + Body(glob, opts) + "$")
}

// hasSeparator reports whether a glob holds a slash outside its
// character classes.
func hasSeparator(glob string) bool {
	runes := []rune(glob)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '/':
			return true
		case '[':
			if end := slices.Index(runes[i:], ']'); end >= 0 {
				i += end
			}
		}
	}

	return false
}

func compile(expr string) *regexp.Regexp {
	re, err := regexp.Compile(expr)
	if err != nil {
		return never
	}

	return re
}

// Body converts a glob to an unanchored regexp body: * and ? stay inside
// a path segment, ** crosses them, [...] is a character class.
func Body(glob string, opts Options) string {
	var sb strings.Builder
	runes := []rune(glob)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		switch {
		case ch == '*':
			if i+1 >= len(runes) || runes[i+1] != '*' {
				sb.WriteString("[^/]*")

				continue
			}

			i++
			if opts.OptionalDirs && i+1 < len(runes) && runes[i+1] == '/' {
				sb.WriteString("(?:.*/)?")
				i++

				continue
			}

			sb.WriteString(".*")
		case ch == '?':
			sb.WriteString("[^/]")
		case ch == '[':
			end := slices.Index(runes[i:], ']')
			if end < 0 {
				sb.WriteString(`\[`)

				continue
			}

			// A class stays inside a path segment like ? does.
			class := string(runes[i+1 : i+end])
			if rest, ok := strings.CutPrefix(class, "!"); ok {
				class = "^/" + rest
			}

			sb.WriteString("[" + class + "]")
			i += end
		case ch == '{' && opts.Braces:
			end := closingBrace(runes[i:])
			if end < 0 {
				sb.WriteString(`\{`)

				continue
			}

			sb.WriteString(braces(string(runes[i+1:i+end]), opts))
			i += end
		default:
			sb.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}

	return sb.String()
}

// maxRange is the widest numeric range that expands, a wider one is
// matched as the text it is.
const maxRange = 10000

// braces converts the inside of a brace group to a regexp group.
func braces(body string, opts Options) string {
	if lo, hi, ok := strings.Cut(body, ".."); ok && opts.NumericRanges {
		a, errA := strconv.Atoi(lo)
		b, errB := strconv.Atoi(hi)
		if errA == nil && errB == nil && b-a < maxRange {
			var nums []string
			for n := a; n <= b; n++ {
				nums = append(nums, strconv.Itoa(n))
			}

			return "(?:" + strings.Join(nums, "|") + ")"
		}
	}

	var alts []string
	for _, alt := range splitAlternatives(body) {
		alts = append(alts, Body(alt, opts))
	}

	return "(?:" + strings.Join(alts, "|") + ")"
}

// closingBrace returns the index of the brace closing the one runes
// starts with, -1 when it is not closed.
func closingBrace(runes []rune) int {
	depth := 0
	for i, ch := range runes {
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}

	return -1
}

// splitAlternatives splits the inside of a brace group at the commas
// outside nested groups.
func splitAlternatives(body string) []string {
	var alts []string
	depth, start := 0, 0
	for i, ch := range body {
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				alts = append(alts, body[start:i])
				start = i + 1
			}
		}
	}

	return append(alts, body[start:])
}
