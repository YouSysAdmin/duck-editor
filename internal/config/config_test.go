package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/YouSysAdmin/duck-editor/internal/keymap"
	"go.yaml.in/yaml/v3"
)

func TestParse(t *testing.T) {
	t.Parallel()

	cfg, err := Parse(`
theme: onedark
editor:
  scrolloff: 8
  line-number: relative
  lsp:
    display-messages: true
keys:
  normal:
    C-s: ":w"
    g: { q: goto_quit }
    space:
      B:
        name: Git blame
        command: ":sh git blame"
  insert:
    j: { k: normal_mode }
`)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Theme != "onedark" || cfg.Editor.Scrolloff != 8 {
		t.Fatalf("theme %q scrolloff %d", cfg.Theme, cfg.Editor.Scrolloff)
	}

	km := keymap.New(cfg.Keys)
	if res := km.Get(keymap.Normal, keymap.Ctrl('s')); res.Command != ":w" {
		t.Fatalf("C-s = %+v", res)
	}

	km.Get(keymap.Insert, keymap.Char('j'))
	if res := km.Get(keymap.Insert, keymap.Char('k')); res.Command != "normal_mode" {
		t.Fatalf("jk = %+v", res)
	}

	if res := km.Get(keymap.Normal, keymap.Char('h')); res.Command != "move_char_left" {
		t.Fatalf("defaults lost: %+v", res)
	}

	res := km.Get(keymap.Normal, keymap.Char(' '))
	named, ok := res.Node.Get(keymap.Char('B'))
	if res.Kind != keymap.Pending || !ok || named.Label != "Git blame" || named.Command != ":sh git blame" {
		t.Fatalf("named binding = %+v", named)
	}

	km.Get(keymap.Normal, keymap.Key{Code: keymap.KeyEsc})
	if _, err := Parse("keys:\n  normal:\n    B: { name: x, command: { y: z } }\n"); err == nil {
		t.Fatal("named binding with a sub keymap must fail")
	}
}

func TestParseDefaultsWhenEmpty(t *testing.T) {
	t.Parallel()

	cfg, err := Parse("")
	if err != nil || cfg.Editor.Scrolloff != 5 {
		t.Fatalf("cfg %+v err %v", cfg.Editor, err)
	}
}

func TestParseRejectsBadKeys(t *testing.T) {
	t.Parallel()

	if _, err := Parse("keys:\n  normal:\n    X-a: foo\n"); err == nil {
		t.Fatal("expected error for bad modifier")
	}

	if _, err := Parse("keys:\n  visual:\n    a: foo\n"); err == nil {
		t.Fatal("expected error for unknown mode")
	}
}

// TestParseValidates refuses in a file what :set refuses.
func TestParseValidates(t *testing.T) {
	t.Parallel()

	_, err := Parse("editor:\n  line-number: relativ\n")
	if err == nil || !strings.Contains(err.Error(), "line-number") {
		t.Fatalf("misspelled value: %v", err)
	}

	if _, err := Parse("editor:\n  line-number: relative\n"); err != nil {
		t.Fatal(err)
	}
}

func TestAdaptiveTheme(t *testing.T) {
	t.Parallel()

	cfg, err := Parse("theme: { light: l, dark: d }\n")
	if err != nil || cfg.Theme != "d" {
		t.Fatalf("theme %q err %v", cfg.Theme, err)
	}
}

func TestWorkspaceOverlay(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	user := filepath.Join(dir, "user.yaml")
	ws := filepath.Join(dir, "ws.yaml")
	if err := os.WriteFile(user, []byte("theme: one\neditor:\n  scrolloff: 9\n  cursorline: true\nkeys:\n  normal:\n    C-s: \":w\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(ws, []byte("editor:\n  scrolloff: 2\nkeys:\n  normal:\n    C-q: \":q\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadFiles(user, ws, filepath.Join(dir, "missing.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	// The workspace file overrides only what it mentions.
	if cfg.Theme != "one" || cfg.Editor.Scrolloff != 2 || !cfg.Editor.Cursorline {
		t.Fatalf("merged = theme %q scrolloff %d cursorline %v", cfg.Theme, cfg.Editor.Scrolloff, cfg.Editor.Cursorline)
	}

	km := keymap.New(cfg.Keys)
	if km.Get(keymap.Normal, keymap.Ctrl('s')).Command != ":w" || km.Get(keymap.Normal, keymap.Ctrl('q')).Command != ":q" {
		t.Fatal("key bindings of both files must apply")
	}
}

func TestUnknownConfigKeys(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		"editor:\n  true-color: true\n",
		"editor:\n  kitty-keyboard-protocol: auto\n",
		"editor:\n  file-picker:\n    parents: false\n",
		"bogus: 1\n",
	} {
		if _, err := Parse(text); err == nil {
			t.Errorf("%q should be rejected", text)
		}
	}

	if _, err := Parse(""); err != nil {
		t.Errorf("an empty file is fine: %v", err)
	}
}

// TestValidate accepts the defaults and names the option of a bad value.
func TestValidate(t *testing.T) {
	t.Parallel()

	if err := Default().Editor.Validate(); err != nil {
		t.Fatalf("defaults: %v", err)
	}

	bad := Default().Editor
	bad.LineNumber = "garbage"
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "line-number") {
		t.Fatalf("bad line-number: %v", err)
	}

	bad = Default().Editor
	bad.Scrolloff = -5
	if err := bad.Validate(); err == nil {
		t.Fatal("negative scrolloff passed")
	}
}

// TestOverlayKeys rebinds and removes picker keys and rejects what an
// overlay cannot run.
func TestOverlayKeys(t *testing.T) {
	t.Parallel()

	cfg, err := Parse("keys:\n  picker:\n    A-a: picker_toggle_all\n    C-i: no_op\n")
	if err != nil {
		t.Fatal(err)
	}

	km := keymap.New(cfg.Keys)
	if action, _ := km.Action(keymap.Picker, keymap.Alt('a')); action != "picker_toggle_all" {
		t.Fatalf("A-a runs %q", action)
	}

	if action, _ := km.Action(keymap.Picker, keymap.Ctrl('i')); action != "no_op" {
		t.Fatalf("C-i runs %q", action)
	}

	if action, _ := km.Action(keymap.Picker, keymap.Ctrl('t')); action != "picker_toggle_preview" {
		t.Fatalf("defaults must stay, C-t runs %q", action)
	}

	for _, text := range []string{
		"keys:\n  picker:\n    A-a: move_char_left\n",
		"keys:\n  picker:\n    A-a: prompt_accept\n",
		"keys:\n  picker:\n    A-a: [picker_next, picker_next]\n",
		"keys:\n  picker:\n    A-a:\n      b: picker_next\n",
		"keys:\n  prompt: prompt_accept\n",
	} {
		if _, err := Parse(text); err == nil {
			t.Errorf("%q should be rejected", text)
		}
	}
}

// TestOptionForms reads both forms of the options that take a value or
// a table, and writes them back the way they were read.
func TestOptionForms(t *testing.T) {
	t.Parallel()

	cfg, err := Parse(`
editor:
  auto-pairs:
    "<": ">"
  smart-tab:
    supersede-menu: true
  gutters:
    layout: [diff, line-numbers]
    line-numbers:
      min-width: 5
  clipboard-provider:
    yank: { command: pbpaste }
    paste: { command: pbcopy, args: [-x] }
  whitespace:
    render:
      default: all
      tab: none
`)
	if err != nil {
		t.Fatal(err)
	}

	e := cfg.Editor
	if !e.AutoPairs.Enable || e.AutoPairs.Pairs['<'] != '>' || len(e.AutoPairs.Pairs) != 1 {
		t.Errorf("auto-pairs: %+v", e.AutoPairs)
	}

	if !e.SmartTab.Enable || !e.SmartTab.SupersedeMenu {
		t.Errorf("smart-tab: %+v", e.SmartTab)
	}

	if layout, width := e.GutterLayout(); !slices.Equal(layout, []string{"diff", "line-numbers"}) || width != 5 {
		t.Errorf("gutters: %q, %d", layout, width)
	}

	if c := e.ClipboardProvider; !c.Custom || c.Yank.Command != "pbpaste" || c.Paste.Command != "pbcopy" || !slices.Equal(c.Paste.Args, []string{"-x"}) {
		t.Errorf("clipboard-provider: %+v", c)
	}

	if ws := e.Whitespace; !ws.RenderKind("space") || ws.RenderKind("tab") {
		t.Errorf("whitespace.render: %+v", ws.Render)
	}

	// What is written reads back as the same value.
	for name, value := range map[string]any{
		"auto-pairs": &e.AutoPairs, "smart-tab": &e.SmartTab, "gutters": &e.Gutters,
		"clipboard-provider": &e.ClipboardProvider, "whitespace.render": &e.Whitespace.Render,
	} {
		text, err := yaml.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}

		back := reflect.New(reflect.TypeOf(value).Elem())
		if err := yaml.Unmarshal(text, back.Interface()); err != nil || !reflect.DeepEqual(back.Interface(), value) {
			t.Errorf("%s: %s read back as %+v, %v", name, text, back.Elem().Interface(), err)
		}
	}

	short, err := Parse("editor:\n  auto-pairs: false\n  smart-tab: false\n  gutters: [diff]\n  clipboard-provider: tmux\n  whitespace:\n    render: all\n")
	if err != nil {
		t.Fatal(err)
	}

	s := short.Editor
	if s.AutoPairs.Enable || s.SmartTab.Enable || !slices.Equal(s.Gutters.Layout, []string{"diff"}) || s.ClipboardProvider.Name != "tmux" || !s.Whitespace.RenderKind("newline") {
		t.Errorf("short forms: %+v", s)
	}
}

// TestOptionFormErrors refuses a value or a key the options cannot take.
func TestOptionFormErrors(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		"auto-pairs: 5",
		"auto-pairs: { ab: c }",
		"smart-tab: { enabled: true }",
		"smart-tab: maybe",
		"gutters: [diff, numbers]",
		"gutters: { layuot: [diff] }",
		"gutters: { line-numbers: { width: 3 } }",
		"gutters: diff",
		"clipboard-provider: { copy: { command: x } }",
		"clipboard-provider: { yank: { cmd: x } }",
		"clipboard-provider: [a]",
		"whitespace: { render: some }",
		"whitespace: { render: { tabs: all } }",
		"whitespace: { render: { tab: yes } }",
	} {
		if _, err := Parse("editor:\n  " + text + "\n"); err == nil {
			t.Errorf("%s: no error", text)
		}
	}
}
