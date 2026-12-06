---
title: Themes
description: Theme files and scopes
weight: 50
---

# Themes

Built in themes:

| Name                                 | Look                                                                         |
| ------------------------------------ | ---------------------------------------------------------------------------- |
| `default`, `catppuccin-mocha`        | Catppuccin Mocha, dark                                                       |
| `catppuccin-latte`                   | Catppuccin Latte, light                                                      |
| `gruvbox-dark` `gruvbox-light`       | Gruvbox, medium contrast                                                     |
| `tokyonight`                         | Tokyo Night, dark                                                            |
| `nord`                               | Nord, dark                                                                   |
| `one-dark` `one-light`               | Atom One                                                                     |
| `rose-pine`                          | Rose Pine, dark                                                              |
| `kanagawa`                           | Kanagawa wave, dark                                                          |
| `everforest`                         | Everforest, dark                                                             |
| `solarized-dark` `solarized-light`   | Solarized                                                                    |
| `terminal`                           | the 16 colors and the background of the terminal, follows the terminal theme |

Every one but the default inherits the default theme and replaces its
palette. Duck starts with `terminal` unless `config.yaml` names another
one. Your own go into `~/.config/duck/themes/<name>.yaml`, a file
named like a built in theme takes its place. A theme is chosen in
`config.yaml`:

```yaml
theme: gruvbox-dark
```

`:theme name` switches for the session, `tab` completes the names. The
setting also takes a table, `{ light: ..., dark: ... }`, in which case the
dark theme is used.

To start from the default theme rather than from scratch:

```sh
dk export theme my-theme                  # writes ~/.config/duck/themes/my-theme.yaml
dk export theme -from nord my-theme       # the palette of nord to change
```

The copy of the default theme names every scope the editor uses and, in
comments, the child scopes the language queries use, so a change is a
matter of editing a color. The copy of another built in theme holds its
palette and `inherits: default`.

## Format

A theme maps scopes to styles. Scopes nest: inside a scope `fg`, `bg`,
`modifiers` and `underline` style the scope itself, any other key is a
child scope. Dotted keys work too, `keyword.control: mauve` is the same as
the nested form. A plain color is short for `{ fg: color }`.

```yaml
keyword:
  fg: mauve
  control:
    conditional: { fg: mauve, modifiers: [italic] }
comment: { fg: overlay2, modifiers: [italic] }
diagnostic:
  error: { underline: { color: red, style: curl } }
ui:
  background: { fg: text, bg: base }
  selection: { bg: surface1 }

palette:
  mauve: "#cba6f7"
  overlay2: "#9399b2"
  red: "#f38ba8"
  text: "#cdd6f4"
  base: "#1e1e2e"
  surface1: "#45475a"
```

A scope without a style of its own takes the one of its parent:
`keyword.control.conditional` falls back to `keyword.control`, then to
`keyword`. A theme can stay small and still color everything.

### Colors

| Form                   | Example                                                                                                                        |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| a palette name         | `mauve`, defined in the `palette` table                                                                                        |
| hex                    | `"#cba6f7"`, quoted                                                                                                            |
| terminal palette index | `208`                                                                                                                          |
| terminal color name    | `black` `red` `green` `yellow` `blue` `magenta` `cyan` `gray` `white`, `light-` variants of all but black and white, `default` |

A palette entry takes the same forms, `base: default` keeps the terminal
background wherever the theme uses `base`.

### Styles

| Key         | Value                                                                                                   |
| ----------- | ------------------------------------------------------------------------------------------------------- |
| `fg` `bg`   | a color                                                                                                 |
| `modifiers` | list of `bold` `dim` `italic` `underlined` `slow_blink` `rapid_blink` `reversed` `hidden` `crossed_out` |
| `underline` | `{ color, style }`, style is `line`, `curl`, `double`, `dotted` or `dashed`                             |

Curly underlines show when the terminal supports them, `editor.undercurl`
turns them on.

## Scopes

Syntax scopes come from the tree-sitter queries: `keyword`, `function`,
`type`, `string`, `comment`, `variable.parameter`, `markup.heading.1` and so
on. The default theme is a complete example:
[`runtime/themes/catppuccin-mocha.yaml`](https://github.com/YouSysAdmin/duck-editor/blob/master/runtime/themes/catppuccin-mocha.yaml).

The editor itself uses these. A theme may leave some out: most follow a
related scope, such as `ui.menu` the popup, and the colored ones
`ui.selection`, `ui.cursorline.primary`, `ui.virtual.ruler`,
`ui.virtual.jump-label` and `diff.*` come from the built in theme.

| Scope                                                                                  | Styles                                                                             |
| -------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `ui.background` `ui.background.separator`                                              | the text area, the line under a picker prompt                                      |
| `ui.text` `ui.text.focus` `ui.text.inactive` `ui.text.info` `ui.text.directory`        | picker and menu text, selected entry, dimmed text, info boxes, directories         |
| `ui.selection` `ui.selection.primary`                                                  | selections                                                                         |
| `ui.cursor` `ui.cursor.primary`                                                        | cursors                                                                            |
| `ui.cursorline.primary` `ui.cursorline.secondary` `ui.cursorcolumn.primary`            | cursor line and column                                                             |
| `ui.linenr` `ui.linenr.selected`                                                       | line numbers                                                                       |
| `ui.statusline` `ui.statusline.inactive` `ui.statusline.separator`                     | statusline                                                                         |
| `ui.statusline.normal` `ui.statusline.insert` `ui.statusline.select`                   | mode in the statusline, with `color-modes`                                         |
| `ui.bufferline` `ui.bufferline.active` `ui.bufferline.background`                      | buffer tabs                                                                        |
| `ui.popup` `ui.popup.info` `ui.window` `ui.picker` `ui.picker.border`                  | popups, split borders, picker body and border                                      |
| `ui.picker.title`                                                                      | the title in the frame of pickers and key help                                     |
| `ui.file-tree` `ui.file-tree.title` `ui.file-tree.selected`                            | file tree panel, its title row, its selected entry without the focus               |
| `ui.menu` `ui.menu.selected`                                                           | completion and other menus                                                         |
| `ui.highlight` `ui.highlight.search`                                                   | picker preview line, search matches                                                |
| `ui.virtual`                                                                           | base of the virtual text below                                                     |
| `ui.virtual.ruler` `ui.virtual.whitespace` `ui.virtual.indent-guide` `ui.virtual.wrap` | rulers, visible whitespace, indent guides, wrap indicator                          |
| `ui.virtual.inlay-hint` `.parameter` `.type`                                           | inlay hints                                                                        |
| `ui.virtual.jump-label` `ui.virtual.blame`                                             | `gw` labels, inline blame                                                          |
| `diagnostic.error` `.warning` `.info` `.hint`                                          | diagnostic underlines                                                              |
| `error` `warning` `info` `hint`                                                        | diagnostic messages and gutter signs                                               |
| `diff.plus` `diff.minus` `diff.delta`                                                  | git gutter                                                                         |
| `special`                                                                              | matched characters in pickers                                                      |
| `rainbow`                                                                              | a list of bracket colors by depth, `[red, peach, yellow]`, with `rainbow-brackets` |
