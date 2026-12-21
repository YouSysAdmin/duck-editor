package config

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/YouSysAdmin/duck-editor/internal/yamlnode"
)

// AutoPairs is the auto-pairs option: true, false or a table of open
// to close chars.
type AutoPairs struct {
	Enable bool

	// Pairs replaces the default pairs when set, open char to close char.
	Pairs map[rune]rune
}

// UnmarshalYAML reads true, false or the table of pairs.
func (a *AutoPairs) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		var on bool
		if err := n.Decode(&on); err != nil {
			return optionError(n, "auto-pairs", "true, false or a table of open and close chars")
		}

		*a = AutoPairs{Enable: on}

		return nil
	}

	pairs := map[rune]rune{}
	for k, v := range yamlnode.Pairs(n) {
		if v.Kind != yaml.ScalarNode || utf8.RuneCountInString(k.Value) != 1 || utf8.RuneCountInString(v.Value) != 1 {
			return optionError(k, "auto-pairs", "one open and one close char per entry")
		}

		open, _ := utf8.DecodeRuneInString(k.Value)
		pairs[open], _ = utf8.DecodeRuneInString(v.Value)
	}

	*a = AutoPairs{Enable: true, Pairs: pairs}

	return nil
}

// MarshalYAML writes the form UnmarshalYAML reads.
func (a AutoPairs) MarshalYAML() (any, error) {
	if !a.Enable || a.Pairs == nil {
		return a.Enable, nil
	}

	out := map[string]string{}
	for open, closing := range a.Pairs {
		out[string(open)] = string(closing)
	}

	return out, nil
}

// SmartTab is the smart-tab option: true, false or a table with enable
// and supersede-menu.
type SmartTab struct {
	// Enable makes tab in insert mode move to the end of the parent node
	// when the line already has text.
	Enable bool

	// SupersedeMenu sends tab to the editor also while the completion
	// menu is open.
	SupersedeMenu bool
}

// UnmarshalYAML reads true, false or the table, which enables the
// option unless it says otherwise.
func (s *SmartTab) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		var on bool
		if err := n.Decode(&on); err != nil {
			return optionError(n, "smart-tab", "true, false or a table with enable and supersede-menu")
		}

		*s = SmartTab{Enable: on}

		return nil
	}

	if err := checkKeys(n, "smart-tab", "enable", "supersede-menu"); err != nil {
		return err
	}

	table := struct {
		Enable        bool `yaml:"enable"`
		SupersedeMenu bool `yaml:"supersede-menu"`
	}{Enable: true}
	if err := n.Decode(&table); err != nil {
		return err
	}

	*s = SmartTab{Enable: table.Enable, SupersedeMenu: table.SupersedeMenu}

	return nil
}

// MarshalYAML writes the form UnmarshalYAML reads.
func (s SmartTab) MarshalYAML() (any, error) {
	if !s.SupersedeMenu {
		return s.Enable, nil
	}

	return map[string]bool{"enable": s.Enable, "supersede-menu": true}, nil
}

// whitespaceKinds are the kinds of whitespace drawn on their own.
var whitespaceKinds = []string{"space", "nbsp", "nnbsp", "tab", "newline"}

// WhitespaceRender is the whitespace.render option: none, all or a
// table of those per kind with an optional default.
type WhitespaceRender struct {
	// All draws every kind Kinds does not name.
	All bool

	// Kinds says for a kind whether it is drawn.
	Kinds map[string]bool
}

// UnmarshalYAML reads none, all or the table per kind.
func (w *WhitespaceRender) UnmarshalYAML(n *yaml.Node) error {
	const takes = "none, all or a table of those per kind"
	if n.Kind == yaml.ScalarNode {
		all, ok := renderValue(n)
		if !ok {
			return optionError(n, "whitespace.render", takes)
		}

		*w = WhitespaceRender{All: all}

		return nil
	}

	if n.Kind != yaml.MappingNode {
		return optionError(n, "whitespace.render", takes)
	}

	if err := checkKeys(n, "whitespace.render", append([]string{"default"}, whitespaceKinds...)...); err != nil {
		return err
	}

	out := WhitespaceRender{Kinds: map[string]bool{}}
	for k, v := range yamlnode.Pairs(n) {
		on, ok := renderValue(v)
		if !ok {
			return optionError(v, "whitespace.render."+k.Value, "none or all")
		}

		if k.Value == "default" {
			out.All = on
		} else {
			out.Kinds[k.Value] = on
		}
	}

	*w = out

	return nil
}

// renderValue reads none or all.
func renderValue(n *yaml.Node) (all, ok bool) {
	if n.Kind != yaml.ScalarNode || n.Value != "none" && n.Value != "all" {
		return false, false
	}

	return n.Value == "all", true
}

// renderName is the word for a drawn or hidden kind.
func renderName(all bool) string {
	if all {
		return "all"
	}

	return "none"
}

// MarshalYAML writes the form UnmarshalYAML reads.
func (w WhitespaceRender) MarshalYAML() (any, error) {
	if w.Kinds == nil {
		return renderName(w.All), nil
	}

	out := map[string]string{"default": renderName(w.All)}
	for kind, on := range w.Kinds {
		out[kind] = renderName(on)
	}

	return out, nil
}

// Kind reports whether whitespace of a kind is drawn.
func (w WhitespaceRender) Kind(kind string) bool {
	if on, ok := w.Kinds[kind]; ok {
		return on
	}

	return w.All
}

// gutterNames are the gutters a layout is made of.
var gutterNames = []string{"diagnostics", "spacer", "line-numbers", "diff"}

// Gutters is the gutters option: a list of gutter names or a table with
// layout and line-numbers.
type Gutters struct {
	// Layout names the gutters from the left, nil keeps the default.
	Layout []string

	// MinWidth is the least width of the line number column, zero keeps
	// the default.
	MinWidth int
}

// UnmarshalYAML reads the list or the table.
func (g *Gutters) UnmarshalYAML(n *yaml.Node) error {
	var out Gutters
	layout := n
	if n.Kind == yaml.MappingNode {
		if err := checkKeys(n, "gutters", "layout", "line-numbers"); err != nil {
			return err
		}

		layout = yamlnode.Value(n, "layout")
		if ln := yamlnode.Value(n, "line-numbers"); ln != nil {
			if ln.Kind != yaml.MappingNode {
				return optionError(ln, "gutters.line-numbers", "a table with min-width")
			}

			if err := checkKeys(ln, "gutters.line-numbers", "min-width"); err != nil {
				return err
			}

			table := struct {
				MinWidth int `yaml:"min-width"`
			}{}
			if err := ln.Decode(&table); err != nil || table.MinWidth < 0 {
				return optionError(ln, "gutters.line-numbers.min-width", "a number of columns")
			}

			out.MinWidth = table.MinWidth
		}
	}

	if layout != nil {
		if layout.Kind != yaml.SequenceNode {
			return optionError(layout, "gutters", "a list of "+strings.Join(gutterNames, ", ")+" or a table with layout and line-numbers")
		}

		out.Layout = []string{}
		for _, item := range layout.Content {
			if item.Kind != yaml.ScalarNode || !slices.Contains(gutterNames, item.Value) {
				return optionError(item, "gutters", strings.Join(gutterNames, ", "))
			}

			out.Layout = append(out.Layout, item.Value)
		}
	}

	*g = out

	return nil
}

// MarshalYAML writes the form UnmarshalYAML reads.
func (g Gutters) MarshalYAML() (any, error) {
	if g.MinWidth == 0 {
		return g.Layout, nil
	}

	out := map[string]any{"line-numbers": map[string]int{"min-width": g.MinWidth}}
	if g.Layout != nil {
		out["layout"] = g.Layout
	}

	return out, nil
}

// ClipboardCommand is a program of a custom clipboard provider.
type ClipboardCommand struct {
	Command string   `yaml:"command"`
	Args    []string `yaml:"args,omitempty"`
}

// ClipboardProvider is the clipboard-provider option: a provider name or
// a table of yank and paste commands. The zero value detects one.
type ClipboardProvider struct {
	Name string

	// Custom is set for the table of commands.
	Custom       bool
	Yank         ClipboardCommand
	Paste        ClipboardCommand
	PrimaryYank  ClipboardCommand
	PrimaryPaste ClipboardCommand
}

// clipboardTable is the table form of the option.
type clipboardTable struct {
	Yank         *ClipboardCommand `yaml:"yank,omitempty"`
	Paste        *ClipboardCommand `yaml:"paste,omitempty"`
	PrimaryYank  *ClipboardCommand `yaml:"primary-yank,omitempty"`
	PrimaryPaste *ClipboardCommand `yaml:"primary-paste,omitempty"`
}

// UnmarshalYAML reads the name or the table of commands.
func (c *ClipboardProvider) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*c = ClipboardProvider{}
		if n.Tag != "!!null" {
			c.Name = n.Value
		}

		return nil
	}

	if n.Kind != yaml.MappingNode {
		return optionError(n, "clipboard-provider", "a provider name or a table of yank and paste commands")
	}

	if err := checkKeys(n, "clipboard-provider", "yank", "paste", "primary-yank", "primary-paste"); err != nil {
		return err
	}

	for k, v := range yamlnode.Pairs(n) {
		if v.Kind != yaml.MappingNode {
			return optionError(v, "clipboard-provider."+k.Value, "a table with command and args")
		}

		if err := checkKeys(v, "clipboard-provider."+k.Value, "command", "args"); err != nil {
			return err
		}
	}

	var table clipboardTable
	if err := n.Decode(&table); err != nil {
		return err
	}

	out := ClipboardProvider{Custom: true}
	for from, to := range map[*ClipboardCommand]*ClipboardCommand{
		table.Yank: &out.Yank, table.Paste: &out.Paste, table.PrimaryYank: &out.PrimaryYank, table.PrimaryPaste: &out.PrimaryPaste,
	} {
		if from != nil {
			*to = *from
		}
	}

	*c = out

	return nil
}

// MarshalYAML writes the form UnmarshalYAML reads.
func (c ClipboardProvider) MarshalYAML() (any, error) {
	if !c.Custom {
		return c.Name, nil
	}

	var table clipboardTable
	for from, to := range map[*ClipboardCommand]**ClipboardCommand{
		&c.Yank: &table.Yank, &c.Paste: &table.Paste, &c.PrimaryYank: &table.PrimaryYank, &c.PrimaryPaste: &table.PrimaryPaste,
	} {
		if from.Command != "" {
			*to = from
		}
	}

	return table, nil
}

// checkKeys reports the first key of a table that option does not have.
func checkKeys(n *yaml.Node, option string, allowed ...string) error {
	for k := range yamlnode.Pairs(n) {
		if !slices.Contains(allowed, k.Value) {
			return fmt.Errorf("line %d: %s has no key %q, it takes %s", k.Line, option, k.Value, strings.Join(allowed, ", "))
		}
	}

	return nil
}

// optionError says what an option takes, at the line of the bad value.
func optionError(n *yaml.Node, option, takes string) error {
	return fmt.Errorf("line %d: %s takes %s", n.Line, option, takes)
}
