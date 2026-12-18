package edit

import "testing"

func TestHardWrapComments(t *testing.T) {
	c := CommentStyle{Line: []string{"//"}, Block: [][2]string{{"/*", "*/"}}}
	sh := CommentStyle{Line: []string{"#"}}
	tests := []struct {
		name  string
		style CommentStyle
		in    string
		width int
		want  string
	}{
		{
			name:  "line comment",
			style: c,
			in:    "\t// aaa bbb ccc ddd eee\n\t// fff\n",
			width: 16,
			want:  "\t// aaa bbb ccc\n\t// ddd eee fff\n",
		},
		{
			name:  "block comment with stars",
			style: c,
			in:    "/*\n * aaa bbb ccc ddd eee\n * fff\n *\n * ggg hhh\n */\n",
			width: 14,
			want:  "/*\n * aaa bbb ccc\n * ddd eee fff\n *\n * ggg hhh\n */\n",
		},
		{
			name:  "doc comment opener with text",
			style: c,
			in:    "/** aaa bbb ccc ddd\n * eee */",
			width: 12,
			want:  "/** aaa bbb\n * ccc ddd\n * eee */",
		},
		{
			name:  "single line block comment",
			style: c,
			in:    "/* aaa bbb ccc */",
			width: 10,
			want:  "/* aaa bbb\n   ccc */",
		},
		{
			name:  "comment then code",
			style: c,
			in:    "// aaa bbb\nx := 1\n",
			width: 80,
			want:  "// aaa bbb\nx := 1\n",
		},
		{
			name:  "blank line with spaces separates",
			style: CommentStyle{},
			in:    "a b\n  \nc d\n",
			width: 80,
			want:  "a b\n  \nc d\n",
		},
		{
			name:  "hanging indent",
			style: CommentStyle{},
			in:    "- aaa bbb\n  ccc ddd\n",
			width: 9,
			want:  "- aaa bbb\n  ccc ddd\n",
		},
		{
			name:  "star is text without block comments",
			style: sh,
			in:    "# a\n* b\n",
			width: 80,
			want:  "# a\n* b\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HardWrap(tt.in, tt.width, "\n", tt.style); got != tt.want {
				t.Errorf("HardWrap(%q) =\n%q\nwant\n%q", tt.in, got, tt.want)
			}
		})
	}
}
