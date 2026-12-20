//go:build cgo

package syntax

import (
	"cmp"
	"slices"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
)

const maxInjectionDepth = 8

type injection struct {
	lang    *Language
	ranges  []tree_sitter.Range
	pattern uint
}

// injectionKey identifies an injection match across overlapping spans.
type injectionKey struct {
	lang       *Language
	pattern    uint
	start, end uint
	count      int
}

func keyOfInjection(inj injection) injectionKey {
	return injectionKey{inj.lang, inj.pattern, inj.ranges[0].StartByte, inj.ranges[0].EndByte, len(inj.ranges)}
}

// buildInjections parses every injected region of a layer as a child
// layer, recursively.
func (s *Syntax) buildInjections(ly *layer) {
	for _, inj := range s.collectInjections(ly, nil) {
		if child := s.createLayer(ly, inj); child != nil {
			ly.children = append(ly.children, child)
		}
	}

	sortLayers(ly.children)
}

func (s *Syntax) createLayer(parent *layer, inj injection) *layer {
	data, err := s.loader.acquire(inj.lang)
	if err != nil {
		return nil
	}

	if data.highlights == nil {
		data.release()

		return nil
	}

	child, err := s.newLayer(data, inj.ranges, parent.depth+1)
	if err != nil {
		return nil
	}

	child.pattern = inj.pattern
	s.parseLayer(child, nil)
	s.buildInjections(child)

	return child
}

// refreshInjections recomputes the injections of a reparsed layer within
// the spans, the whole layer when spans is nil. Child layers with
// unchanged language and ranges are kept, dirty ones are reparsed
// incrementally, the rest are rebuilt.
func (s *Syntax) refreshInjections(ly *layer, spans []byteSpan) {
	if ly.data.combined {
		spans = nil
	}

	// Old children by language and first range, a file with thousands of
	// comment layers must not compare every pair.
	type key struct {
		lang       *Language
		start, end uint
	}
	keyOf := func(lang *Language, ranges []tree_sitter.Range) key {
		return key{lang, ranges[0].StartByte, ranges[0].EndByte}
	}
	old := map[key][]*layer{}
	for _, c := range ly.children {
		k := keyOf(c.data.lang, c.ranges)
		old[k] = append(old[k], c)
	}

	children := make([]*layer, 0, len(ly.children))
	used := map[*layer]bool{}
	for _, inj := range s.collectInjections(ly, spans) {
		var reused *layer
		for _, c := range old[keyOf(inj.lang, inj.ranges)] {
			if !used[c] && rangesEqual(c.ranges, inj.ranges) {
				reused = c

				break
			}
		}

		if reused == nil {
			if child := s.createLayer(ly, inj); child != nil {
				children = append(children, child)
			}

			continue
		}

		used[reused] = true
		if reused.dirty {
			reused.dirty = false
			s.reparse(reused)
			s.refreshInjections(reused, nil)
		}

		children = append(children, reused)
	}

	// Children outside the refreshed bytes stay as they are.
	for _, c := range ly.children {
		switch {
		case used[c]:
		case spans == nil || c.dirty || slices.ContainsFunc(spans, func(sp byteSpan) bool { return c.intersects(sp.lo, sp.hi) }):
			c.close()
		default:
			children = append(children, c)
		}
	}

	sortLayers(children)
	ly.children = children
}

// collectInjections runs the injection query of a layer within each of
// the spans, over the whole tree when spans is nil, and returns the
// injected languages with their ranges. A match reaching into two spans
// counts once.
func (s *Syntax) collectInjections(ly *layer, spans []byteSpan) []injection {
	if spans == nil {
		return s.collectInjectionsIn(ly, -1, -1)
	}

	var out []injection
	seen := map[injectionKey]bool{}
	for _, sp := range spans {
		for _, inj := range s.collectInjectionsIn(ly, sp.lo, sp.hi) {
			k := keyOfInjection(inj)
			if !seen[k] {
				seen[k] = true
				out = append(out, inj)
			}
		}
	}

	return out
}

// collectInjectionsIn runs the injection query within the bytes lo to
// hi, the whole tree when lo is negative.
func (s *Syntax) collectInjectionsIn(ly *layer, lo, hi int) []injection {
	if ly.data.injections == nil || ly.depth >= maxInjectionDepth || ly.tree == nil {
		return nil
	}

	query := ly.data.injections
	contentIdx, hasContent := query.CaptureIndexForName("injection.content")
	if !hasContent {
		return nil
	}

	languageIdx, hasLanguage := query.CaptureIndexForName("injection.language")

	var injections []injection
	combined := map[string]int{}

	text := s.bytes()
	cursor := tree_sitter.NewQueryCursor()
	defer cursor.Close()
	if lo >= 0 {
		// The spans include both ends and tree-sitter leaves out a node
		// that only touches the range, so it is widened by a byte.
		cursor.SetByteRange(uint(max(lo-1, 0)), uint(hi+1))
	}

	matches := cursor.Matches(query, ly.tree.RootNode(), text)
	for {
		match := matches.Next()
		if match == nil {
			break
		}

		var langName string
		includeChildren := false
		includeUnnamed := false
		isCombined := false
		for _, prop := range query.PropertySettings(match.PatternIndex) {
			switch prop.Key {
			case "injection.language":
				if prop.Value != nil {
					langName = *prop.Value
				}
			case "injection.include-children":
				includeChildren = true
			case "injection.include-unnamed-children":
				includeUnnamed = true
			case "injection.combined":
				isCombined = true
			}
		}

		if langName == "" && hasLanguage {
			for _, node := range match.NodesForCaptureIndex(languageIdx) {
				langName = node.Utf8Text(text)
			}
		}

		if langName == "" {
			continue
		}

		lang := s.loader.languageForInjection(langName)
		if lang == nil {
			continue
		}

		var ranges []tree_sitter.Range
		for _, node := range match.NodesForCaptureIndex(contentIdx) {
			ranges = append(ranges, contentRanges(&node, includeChildren, includeUnnamed)...)
		}

		if len(ranges) == 0 {
			continue
		}

		if isCombined {
			if idx, ok := combined[lang.Name]; ok {
				injections[idx].ranges = append(injections[idx].ranges, ranges...)

				continue
			}

			combined[lang.Name] = len(injections)
		}

		injections = append(injections, injection{lang: lang, ranges: ranges, pattern: match.PatternIndex})
	}

	return injections
}

// contentRanges returns the byte ranges of an injection content node.
// Without include-children the ranges of its child nodes are cut out.
func contentRanges(node *tree_sitter.Node, includeChildren, includeUnnamed bool) []tree_sitter.Range {
	if includeChildren {
		return []tree_sitter.Range{node.Range()}
	}

	var out []tree_sitter.Range
	cursor := node.Walk()
	defer cursor.Close()
	start := node.StartByte()
	startPoint := node.StartPosition()
	for _, child := range node.Children(cursor) {
		if includeUnnamed && !child.IsNamed() {
			continue
		}

		if child.StartByte() > start {
			out = append(out, tree_sitter.Range{
				StartByte: start, EndByte: child.StartByte(),
				StartPoint: startPoint, EndPoint: child.StartPosition(),
			})
		}

		start = child.EndByte()
		startPoint = child.EndPosition()
	}

	if node.EndByte() > start {
		out = append(out, tree_sitter.Range{
			StartByte: start, EndByte: node.EndByte(),
			StartPoint: startPoint, EndPoint: node.EndPosition(),
		})
	}

	return out
}

// sortLayers orders child layers by their start and then by the pattern
// that made them, the same order whether built at once or refreshed.
func sortLayers(layers []*layer) {
	slices.SortStableFunc(layers, func(a, b *layer) int {
		return cmp.Or(cmp.Compare(a.ranges[0].StartByte, b.ranges[0].StartByte), cmp.Compare(a.pattern, b.pattern))
	})
}
