//go:build cgo

package syntax

import (
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
)

// indentSamples are sources with the constructs the indent queries
// capture: blocks, alignment, bodies that extend past their end.
var indentSamples = map[string]string{
	"python": "def f(a,\n      b):\n    if a:\n        return b\n    for x in [1,\n              2]:\n        pass\n\n    return {\n        'k': (a,\n              b),\n    }\n\nclass C:\n    def m(self):\n        try:\n            pass\n        except E:\n            raise\n",
	"rust":   "fn main() {\n    let v = vec![\n        1,\n        2,\n    ];\n    match v.len() {\n        0 => {}\n        _ => foo(a,\n                 b),\n    }\n    let s = if x { 1 } else {\n        2\n    };\n}\n",
	"c":      "int main(int argc,\n         char **argv)\n{\n\tif (argc > 1) {\n\t\tfoo(a,\n\t\t    b);\n\t} else\n\t\tbar();\n\tswitch (x) {\n\tcase 1:\n\t\tbreak;\n\tdefault:\n\t\treturn 0;\n\t}\n}\n",
	"bash":   "f() {\n  if [ -n \"$1\" ]; then\n    echo a\n  else\n    for x in a b; do\n      echo \"$x\"\n    done\n  fi\n  case $1 in\n    a) echo a ;;\n  esac\n}\n",
	"yaml":   "a:\n  b:\n    - c: 1\n      d: 2\n    - e\n  f: |\n    text\n    more\ng: [1,\n    2]\n",
}

// TestIndentRangeMatchesWholeQuery compares the indent computed from
// the query run for one line with the one from the whole tree, at the
// start, the first char and the end of every line.
func TestIndentRangeMatchesWholeQuery(t *testing.T) {
	dirs := runtimeDirs(t)
	langs, err := LoadLanguages("")
	if err != nil {
		t.Fatal(err)
	}

	own, err := os.ReadFile("indent_cgo.go")
	if err != nil {
		t.Fatal(err)
	}

	samples := map[string]string{"go": string(own)}
	maps.Copy(samples, indentSamples)

	loader := NewLoader(dirs, langs)
	for name, src := range samples {
		lang, ok := langs.Get(name)
		if !ok {
			t.Fatalf("no language %s", name)
		}

		text := buffer.NewRope(src)
		s, err := New(loader, lang, text)
		if err != nil {
			t.Logf("%s: %v, skipped", name, err)

			continue
		}

		checked := 0
		for line := range text.LenLines() {
			start := text.LineToChar(line)
			lineText := text.Line(line)
			first := start + len([]rune(lineText)) - len([]rune(strings.TrimLeft(lineText, " \t")))
			end := text.LineEndCharIndex(line)
			for _, pos := range []int{start, first, end, min(end+1, text.Len())} {
				for _, newLine := range []bool{false, true} {
					got, gotOK := s.indentFor(text, pos, newLine, false)
					want, wantOK := s.indentFor(text, pos, newLine, true)
					if got != want || gotOK != wantOK {
						t.Errorf("%s line %d pos %d new line %v: %+v %v, the whole query gives %+v %v", name, line+1, pos, newLine, got, gotOK, want, wantOK)
					}

					checked++
				}
			}
		}

		s.Close()
		t.Logf("%s: %d positions", name, checked)
	}
}

// BenchmarkIndentFor computes the indent of a new line in the middle of
// a file of some thousand lines.
func BenchmarkIndentFor(b *testing.B) {
	dirs := []string{"../../runtime"}
	langs, err := LoadLanguages("")
	if err != nil {
		b.Fatal(err)
	}

	own, err := os.ReadFile("indent_cgo.go")
	if err != nil {
		b.Fatal(err)
	}

	src := "package syntax\n" + strings.Repeat(strings.SplitN(string(own), "\n)\n", 2)[1], 20)
	lang, _ := langs.Get("go")
	text := buffer.NewRope(src)
	s, err := New(NewLoader(dirs, langs), lang, text)
	if err != nil {
		b.Skip(err)
	}

	defer s.Close()

	pos := text.LineEndCharIndex(text.LenLines() / 2)
	for _, mode := range []struct {
		name  string
		whole bool
	}{{"line", false}, {"whole", true}} {
		b.Run(mode.name, func(b *testing.B) {
			for b.Loop() {
				s.indentFor(text, pos, true, mode.whole)
			}
		})
	}
}
