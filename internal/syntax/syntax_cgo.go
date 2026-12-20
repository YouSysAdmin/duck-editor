//go:build cgo

package syntax

import (
	"fmt"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/YouSysAdmin/duck-editor/internal/buffer"
	"github.com/YouSysAdmin/duck-editor/internal/edit"
)

// Supported reports whether tree-sitter is compiled in.
const Supported = true

// Syntax is the parsed tree of one document with its injection layers.
type Syntax struct {
	loader     *Loader
	root       *layer
	text       buffer.Rope
	textBytes  []byte
	bytesValid bool
	cursor     *tree_sitter.QueryCursor
}

// New parses text as lang and resolves its injections.
func New(loader *Loader, lang *Language, text buffer.Rope) (*Syntax, error) {
	data, err := loader.acquire(lang)
	if err != nil {
		return nil, err
	}

	if data.highlights == nil {
		data.release()

		return nil, fmt.Errorf("no highlights query for %s", lang.Name)
	}

	s := &Syntax{loader: loader, text: text, cursor: tree_sitter.NewQueryCursor()}
	s.root, err = s.newLayer(data, nil, 0)
	if err != nil {
		return nil, err
	}

	s.parseLayer(s.root, nil)
	s.buildInjections(s.root)

	return s, nil
}

// Language returns the root language of the document.
func (s *Syntax) Language() *Language {
	return s.root.data.lang
}

// Close frees the tree-sitter resources.
func (s *Syntax) Close() {
	s.root.close()
	s.cursor.Close()
}

// Update applies the edits of changes, which turned oldText into
// newText, reparses the root incrementally and refreshes the injections
// in the part of the tree that changed, reusing the other child layers.
func (s *Syntax) Update(oldText, newText buffer.Rope, changes *edit.ChangeSet) {
	edits := inputEdits(oldText, newText, changes)
	s.text = newText
	s.patchBytes(edits)
	s.root.applyEdits(edits)
	changed, ok := s.reparse(s.root)
	if !ok {
		s.refreshInjections(s.root, nil)

		return
	}

	// The edits and the syntax changes they caused, in new coordinates.
	// Each stays its own span, an edit at the start and one at the end
	// must not refresh everything between them.
	var spans []byteSpan
	for _, e := range edits {
		spans = append(spans, byteSpan{int(e.StartByte), int(e.NewEndByte)})
	}

	for _, r := range changed {
		spans = append(spans, byteSpan{int(r.StartByte), int(r.EndByte)})
	}

	if spans = mergeSpans(spans); len(spans) > 0 {
		s.refreshInjections(s.root, spans)
	}
}
