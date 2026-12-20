//go:build cgo

package syntax

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
)

// Loader resolves languages to grammars and queries, caching them.
type Loader struct {
	runtimeDirs []string
	embedded    EmbeddedGrammars

	// mu guards the fields below, parsing runs in background jobs.
	mu     sync.Mutex
	langs  *Languages
	data   map[string]*langData
	failed map[string]error

	// retired holds the data of earlier language sets still used by
	// layers.
	retired []*langData
}

type langData struct {
	lang           *Language
	grammar        *tree_sitter.Language
	highlights     *tree_sitter.Query
	highlightNames []string
	injections     *tree_sitter.Query

	// combined is set when an injection pattern joins its matches into
	// one layer, which needs the whole tree to refresh.
	combined    bool
	textobjects *tree_sitter.Query
	tags        *tree_sitter.Query
	indents     *tree_sitter.Query
	rainbows    *tree_sitter.Query

	// queryErrs are the optional queries that did not compile.
	queryErrs []error

	// layers counts the uses of these queries: the layers parsed with
	// them and the ones being made.
	layers atomic.Int32
}

// NewLoader creates a loader over the runtime dirs and language config.
func NewLoader(runtimeDirs []string, langs *Languages) *Loader {
	return &Loader{
		runtimeDirs: runtimeDirs,
		langs:       langs,
		data:        map[string]*langData{},
		failed:      map[string]error{},
	}
}

// ReplaceLanguages swaps the language configuration, used by config
// reloads. Queries are loaded again, compiled grammars stay cached.
func (l *Loader) ReplaceLanguages(langs *Languages) {
	l.mu.Lock()
	defer l.mu.Unlock()

	// Queries of the old set are freed once no layer uses them, which
	// is checked now and on later reloads.
	for _, d := range l.data {
		l.retired = append(l.retired, d)
	}

	l.retired = slices.DeleteFunc(l.retired, func(d *langData) bool {
		if d.layers.Load() > 0 {
			return false
		}

		d.close()

		return true
	})
	l.langs = langs
	l.data = map[string]*langData{}
	l.failed = map[string]error{}
}

// close frees the compiled queries, the grammar stays loaded.
func (d *langData) close() {
	for _, q := range []*tree_sitter.Query{d.highlights, d.injections, d.textobjects, d.tags, d.indents, d.rainbows} {
		if q != nil {
			q.Close()
		}
	}
}

// Languages returns the language configuration.
func (l *Loader) Languages() *Languages {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.langs
}

// RuntimeDirs returns the runtime search path.
func (l *Loader) RuntimeDirs() []string {
	return l.runtimeDirs
}

// acquire returns the grammar and queries of a language with one use
// counted, so a reload keeps them until release or the close of the
// layer that takes them over.
func (l *Loader) acquire(lang *Language) (*langData, error) {
	return l.get(lang, true)
}

// release gives back a use taken by acquire.
func (d *langData) release() {
	d.layers.Add(-1)
}

// get returns the grammar and queries of a language, counting a use
// under the lock when hold is set. Loading happens outside the lock, so
// two callers may load the same language once each.
func (l *Loader) get(lang *Language, hold bool) (*langData, error) {
	l.mu.Lock()
	d, ok := l.data[lang.Name]
	err := l.failed[lang.Name]
	if ok && hold {
		d.layers.Add(1)
	}

	l.mu.Unlock()
	if ok {
		return d, nil
	}

	if err != nil {
		return nil, err
	}

	d, err = l.load(lang)
	l.mu.Lock()
	defer l.mu.Unlock()

	if err != nil {
		l.failed[lang.Name] = err

		return nil, err
	}

	if cached, ok := l.data[lang.Name]; ok {
		// Another caller loaded it first, this copy is not needed.
		d.close()
		d = cached
	} else {
		l.data[lang.Name] = d
	}

	if hold {
		d.layers.Add(1)
	}

	return d, nil
}

func (l *Loader) load(lang *Language) (*langData, error) {
	grammar, err := loadGrammar(l.runtimeDirs, lang.Grammar, l.embedded)
	if err != nil {
		return nil, err
	}

	d := &langData{lang: lang, grammar: grammar}
	d.highlights, err = l.query(d, "highlights.scm")
	if err != nil {
		return nil, err
	}

	if d.highlights != nil {
		d.highlightNames = d.highlights.CaptureNames()
	}

	// The other queries are optional, a broken one only turns its
	// feature off and is reported by Check.
	for _, opt := range []struct {
		file string
		dst  **tree_sitter.Query
	}{
		{"injections.scm", &d.injections},
		{"textobjects.scm", &d.textobjects},
		{"tags.scm", &d.tags},
		{"indents.scm", &d.indents},
		{"rainbows.scm", &d.rainbows},
	} {
		q, err := l.query(d, opt.file)
		if err != nil {
			d.queryErrs = append(d.queryErrs, err)
		}

		*opt.dst = q
	}

	if d.injections != nil {
		for i := range d.injections.PatternCount() {
			for _, prop := range d.injections.PropertySettings(i) {
				if prop.Key == "injection.combined" {
					d.combined = true
				}
			}
		}
	}

	return d, nil
}

// query compiles a query file of the language, nil when it has none.
func (l *Loader) query(d *langData, file string) (*tree_sitter.Query, error) {
	src := ReadQuery(l.runtimeDirs, d.lang.Name, file)
	if src == "" {
		return nil, nil
	}

	q, qerr := tree_sitter.NewQuery(d.grammar, src)
	if qerr != nil {
		return nil, fmt.Errorf("%s of %s: %s", file, d.lang.Name, qerr.Message)
	}

	return q, nil
}

// languageForInjection resolves an injection language name through the
// language names and injection regexes.
func (l *Loader) languageForInjection(name string) *Language {
	langs := l.Languages()
	if lang, ok := langs.Get(name); ok {
		return lang
	}

	for _, lang := range langs.ordered {
		if lang.InjectionRegex != nil && lang.InjectionRegex.MatchString(name) {
			return lang
		}
	}

	return nil
}

// Check loads the grammar and queries of a language, reporting why the
// editor could not highlight it and which optional queries are broken.
func (l *Loader) Check(lang *Language) error {
	d, err := l.get(lang, false)
	if err != nil {
		return err
	}

	return errors.Join(d.queryErrs...)
}
