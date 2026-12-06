; inherits: _typescript,ecma

(ui_object_definition
  initializer: (ui_object_initializer) @class.inside) @class.around

(ui_inline_component) @class.around

(ui_signal_parameters
  ((_) @parameter.inside . ","? @parameter.around) @parameter.around)
