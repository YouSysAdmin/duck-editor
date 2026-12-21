package cmdline

import (
	"slices"
	"testing"
)

func TestSplit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"  a   b ", []string{"a", "b"}},
		{`a\ b c`, []string{"a b", "c"}},
		{`'a b' c`, []string{"a b", "c"}},
		{`"a \"b\"" c`, []string{`a "b"`, "c"}},
		{`''`, []string{""}},
		{`'50%' 50\%`, []string{"50%%", "50%%"}},
		{`%% x`, []string{"%%", "x"}},
		{`%sh{echo a b} x`, []string{"%sh{echo a b}", "x"}},
		{`pre%{buffer_name}post`, []string{"pre%{buffer_name}post"}},
	}
	for _, tt := range tests {
		got, err := Split(tt.in)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("Split(%q) = %q, %v, want %q", tt.in, got, err, tt.want)
		}
	}

	for _, in := range []string{`'open`, `"open`, `%sh{open`, `%sh`, `%sh x`} {
		if got, err := Split(in); err == nil {
			t.Errorf("Split(%q) = %q, want an error", in, got)
		}
	}
}

// TestEscapeRoundTrip reads an escaped word back as one argument.
func TestEscapeRoundTrip(t *testing.T) {
	t.Parallel()

	for _, word := range []string{"plain", "two words", `it's "quoted"`, `back\slash`, "tab\there"} {
		if got := Unescape(Escape(word)); got != word {
			t.Errorf("Unescape(Escape(%q)) = %q", word, got)
		}

		got, err := Split("cmd " + Escape(word))
		if err != nil || !slices.Equal(got, []string{"cmd", word}) {
			t.Errorf("Split of escaped %q = %q, %v", word, got, err)
		}
	}
}

func TestParseExpansion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in            string
		kind, content string
		end           int
	}{
		{"%{name}", "", "name", 6},
		{"%sh{a {b} c} rest", "sh", "a {b} c", 11},
		{"%reg|x|", "reg", "x", 6},
		{"%u(1F600)", "u", "1F600", 8},
	}
	for _, tt := range tests {
		kind, content, end, err := ParseExpansion([]rune(tt.in), 0)
		if err != nil || kind != tt.kind || content != tt.content || end != tt.end {
			t.Errorf("ParseExpansion(%q) = %q, %q, %d, %v", tt.in, kind, content, end, err)
		}
	}
}

func TestLastArgStart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in    string
		start int
		quote rune
	}{
		{"open", 0, 0},
		{"open ", 5, 0},
		{`open a\ b`, 5, 0},
		{`open "a b`, 5, '"'},
		{`open 'a b`, 5, '\''},
		{`open "a b" c`, 11, 0},
	}
	for _, tt := range tests {
		start, quote := LastArgStart([]rune(tt.in))
		if start != tt.start || quote != tt.quote {
			t.Errorf("LastArgStart(%q) = %d, %q, want %d, %q", tt.in, start, quote, tt.start, tt.quote)
		}
	}
}
