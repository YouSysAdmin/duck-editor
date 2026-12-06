; inherits: ecma,_typescript

; Imports and pragmas

(ui_import
  source: [
    (identifier) @namespace
    (nested_identifier (identifier) @namespace)
  ])

(ui_import
  alias: (identifier) @namespace)

(ui_version_specifier
  (number) @constant.numeric)

(ui_pragma
  name: (identifier) @attribute)

; Object types

(ui_object_definition
  type_name: [
    (identifier) @type
    (nested_identifier (identifier) @type)
  ])

(ui_object_definition_binding
  type_name: [
    (identifier) @type
    (nested_identifier (identifier) @type)
  ])

(ui_inline_component
  name: (identifier) @type)

; Annotations

(ui_annotation
  "@" @operator
  type_name: [
    (identifier) @attribute
    (nested_identifier (identifier) @attribute)
  ])

; Properties

(ui_object_definition_binding
  name: [
    (identifier) @property
    (nested_identifier (identifier) @property)
  ])

(ui_binding
  name: [
    (identifier) @property
    (nested_identifier (identifier) @property)
  ])

(ui_binding
  name: (identifier) @keyword
  (#eq? @keyword "id"))

(ui_binding
  name: (identifier) @_name
  (#eq? @_name "id")
  value: (expression_statement (identifier) @label))

(ui_property
  name: (identifier) @property)

(ui_required
  name: (identifier) @property)

(ui_list_property_type
  ["<" ">"] @punctuation.bracket)

; Signals

(ui_signal
  name: (identifier) @function)

(ui_signal_parameter
  name: (identifier) @variable.parameter)

; Keywords

(ui_property_modifier) @keyword.storage.modifier

[
  "as"
  "component"
  "import"
  "on"
  "pragma"
  "property"
  "required"
  "signal"
] @keyword
