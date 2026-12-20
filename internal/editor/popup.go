package editor

import (
	"github.com/YouSysAdmin/duck-editor/internal/ui"
)

// popupScrollStep is how many rows C-d and C-u scroll a popup.
const popupScrollStep = 5

// Popup is a transient text box shown near the cursor.
type Popup struct {
	Lines []ui.Line

	// Scroll is how many wrapped rows scrolled out at the top, C-d and
	// C-u move it.
	Scroll int
}
