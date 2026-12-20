package lsp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/YouSysAdmin/duck-editor/internal/host"
)

// Dispatcher runs a function on the editor thread. Every callback the
// client invokes goes through it so editor state is never touched from
// the reader goroutine.
type Dispatcher func(fn func())

// Client talks to one language server process.
type Client struct {
	Name string
	Root string

	// Command is the program the server was started from, empty for an
	// in process server.
	Command string

	// NoSnippets turns off snippet support in the initialize request.
	NoSnippets bool

	conn *Conn
	proc host.Process

	// pid is the process the server watches, the editor when zero.
	pid      int
	dispatch Dispatcher

	mu          sync.Mutex
	initialized bool
	failed      error

	// initErr is why the handshake failed, reported as the exit reason.
	initErr error
	pending []pendingCall
	config  any

	// Capabilities and Encoding are set on the editor thread when the
	// handshake completes and only read there. Dynamic registrations
	// change Capabilities and sync later, on the same thread.
	Capabilities ServerCapabilities
	Encoding     Encoding
	sync         SyncOptions

	// registrations are the capabilities registered at run time, docs
	// the documents the editor opened on this server. Editor thread.
	registrations []registration
	docs          map[string]docState

	// stopped is set by Stop, so the exit it causes is no error.
	stopped bool

	// Version is what the server reported about itself, empty when it
	// said nothing.
	Version string

	// OnDiagnostics receives publishDiagnostics, on the editor thread.
	OnDiagnostics func(params PublishDiagnosticsParams)

	// OnMessage receives window/showMessage, on the editor thread.
	OnMessage func(kind int, text string)

	// OnMessageRequest shows a window/showMessageRequest, on the editor
	// thread, and calls answer with the chosen action, nil when the user
	// dismissed it. Without it the request is answered with nothing.
	OnMessageRequest func(p ShowMessageRequestParams, answer func(*MessageActionItem))

	// OnLogMessage receives window/logMessage, on the editor thread.
	OnLogMessage func(kind int, text string)

	// OnReopen runs on the editor thread when a registration turned the
	// open notification on, so documents opened before are announced.
	OnReopen func()

	// OnApplyEdit handles workspace/applyEdit, on the editor thread, and
	// reports why the edit was not applied, with the index of the failed
	// document change or -1.
	OnApplyEdit func(edit WorkspaceEdit) (int, error)

	// OnShowDocument handles window/showDocument, on the editor thread,
	// and reports whether the document was shown.
	OnShowDocument func(p ShowDocumentParams) bool

	// OnExit runs when the server connection ends.
	OnExit func(err error)

	// OnInlayHintRefresh handles workspace/inlayHint/refresh, on the
	// editor thread.
	OnInlayHintRefresh func()

	// OnSemanticTokensRefresh handles workspace/semanticTokens/refresh, on
	// the editor thread.
	OnSemanticTokensRefresh func()

	// OnProgress receives $/progress reports, on the editor thread.
	OnProgress func(token string, p WorkDoneProgress)
}

// pendingCall is work waiting for the handshake. fail, when set, reports
// that the handshake or the connection failed instead.
type pendingCall struct {
	run  func()
	fail func(error)
}

// shutdownGrace is how long a server may take to exit after shutdown
// before it is killed.
const shutdownGrace = 2 * time.Second

// Options configure a server process.
type Options struct {
	Name        string
	Command     string
	Args        []string
	Environment map[string]string
	Root        string
	Config      any

	// Host runs the server, the local machine when nil.
	Host host.Host

	// NoSnippets tells the server not to send snippet completions.
	NoSnippets bool
}

// Start launches the server process and begins initialization.
func Start(opts Options, dispatch Dispatcher) (*Client, error) {
	h := opts.Host
	if h == nil {
		h = host.Local{}
	}

	path, err := h.LookPath(opts.Command)
	if err != nil {
		return nil, fmt.Errorf("language server %q not found", opts.Command)
	}

	env := make([]string, 0, len(opts.Environment))
	for k, v := range opts.Environment {
		env = append(env, k+"="+v)
	}

	proc, err := h.Start(host.Command{Name: path, Args: opts.Args, Dir: opts.Root, Env: env})
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", opts.Command, err)
	}

	c := NewClient(opts.Name, opts.Root, proc.Stdout(), proc.Stdin(), proc.Stdin(), dispatch)
	c.proc = proc
	c.Command = opts.Command
	c.pid = h.PID()
	c.NoSnippets = opts.NoSnippets
	c.Initialize(opts.Config)

	return c, nil
}

// NewClient wraps an existing connection, used by tests with an in
// process server. Set the handler fields, then call Initialize, which
// starts reading and the handshake.
func NewClient(name, root string, r io.Reader, w io.Writer, closer io.Closer, dispatch Dispatcher) *Client {
	c := &Client{Name: name, Root: root, dispatch: dispatch}
	c.conn = NewConn(r, w, closer)
	c.conn.OnNotify = c.handleNotify
	c.conn.OnRequest = c.handleRequest
	c.conn.OnClose = func(err error) {
		c.fail(errors.New("language server exited"))
		// Wait only after reading stopped, it closes the stdout pipe. The
		// exit status says more than the end of the stream.
		var exited error
		if c.proc != nil {
			if exited = c.proc.Wait(); exited != nil {
				err = exited
			} else if errors.Is(err, io.EOF) {
				err = errors.New("exited")
			}
		}

		// A failed handshake reports itself, unless the process died with
		// a reason of its own, as an rbenv shim missing its Ruby. An exit
		// Stop asked for is no error.
		c.mu.Lock()
		switch {
		case c.initErr != nil && exited == nil:
			err = c.initErr
		case c.stopped && exited == nil:
			err = nil
		}

		c.mu.Unlock()
		c.dispatch(func() {
			if c.OnExit != nil {
				c.OnExit(err)
			}
		})
	}

	return c
}

// Initialize stores the server settings, starts reading and performs the
// handshake. Start calls it automatically.
func (c *Client) Initialize(config any) {
	c.config = config
	go c.conn.Serve()
	c.initialize()
}

// fail marks the client failed and reports it to the waiting calls.
func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.failed == nil {
		c.failed = err
	}

	pending := c.pending
	c.pending = nil
	c.mu.Unlock()
	for _, p := range pending {
		if p.fail != nil {
			p.fail(err)
		}
	}
}

func (c *Client) initialize() {
	// The server exits when this process is gone, on a remote host it
	// is the agent there.
	pid := c.pid
	if pid == 0 {
		pid = os.Getpid()
	}

	// Announced for exactly what registrable accepts.
	dynamic := map[string]any{"dynamicRegistration": true}
	params := map[string]any{
		"processId": pid,
		"rootUri":   PathToURI(c.Root),
		"rootPath":  c.Root,
		"workspaceFolders": []WorkspaceFolder{{
			URI:  PathToURI(c.Root),
			Name: c.Root,
		}},
		"clientInfo":            map[string]any{"name": "duck-editor", "version": "0.1"},
		"initializationOptions": c.config,
		"capabilities": map[string]any{
			"general": map[string]any{
				"positionEncodings": []string{"utf-8", "utf-32", "utf-16"},
			},
			"workspace": map[string]any{
				"applyEdit":        true,
				"configuration":    true,
				"workspaceFolders": true,
				"workspaceEdit": map[string]any{
					"documentChanges":       true,
					"resourceOperations":    []string{},
					"failureHandling":       "abort",
					"normalizesLineEndings": false,
				},
				"symbol":                 dynamic,
				"executeCommand":         dynamic,
				"didChangeConfiguration": dynamic,
				"inlayHint":              map[string]any{"refreshSupport": true},
				"semanticTokens":         map[string]any{"refreshSupport": true},
			},
			"textDocument": map[string]any{
				"synchronization":    map[string]any{"dynamicRegistration": true, "didSave": true},
				"linkedEditingRange": dynamic,
				"completion": map[string]any{
					"dynamicRegistration": true,
					"completionItem": map[string]any{
						"snippetSupport":          !c.NoSnippets,
						"insertReplaceSupport":    true,
						"deprecatedSupport":       true,
						"documentationFormat":     []string{"markdown", "plaintext"},
						"resolveSupport":          map[string]any{"properties": []string{"documentation", "detail", "additionalTextEdits"}},
						"tagSupport":              map[string]any{"valueSet": []int{1}},
						"insertTextModeSupport":   map[string]any{"valueSet": []int{1}},
						"labelDetailsSupport":     false,
						"commitCharactersSupport": false,
					},
					"completionItemKind": map[string]any{},
					"contextSupport":     true,
				},
				"hover": map[string]any{"dynamicRegistration": true, "contentFormat": []string{"markdown", "plaintext"}},
				"signatureHelp": map[string]any{
					"dynamicRegistration": true,
					"signatureInformation": map[string]any{
						"documentationFormat":    []string{"markdown", "plaintext"},
						"parameterInformation":   map[string]any{"labelOffsetSupport": true},
						"activeParameterSupport": true,
					},
					"contextSupport": true,
				},
				"inlayHint": dynamic,
				"semanticTokens": map[string]any{
					"dynamicRegistration":     true,
					"requests":                map[string]any{"full": true},
					"tokenTypes":              SemanticTokenTypes,
					"tokenModifiers":          SemanticTokenModifiers,
					"formats":                 []string{"relative"},
					"overlappingTokenSupport": false,
					"multilineTokenSupport":   false,
				},
				"definition":        map[string]any{"dynamicRegistration": true, "linkSupport": true},
				"declaration":       map[string]any{"dynamicRegistration": true, "linkSupport": true},
				"typeDefinition":    map[string]any{"dynamicRegistration": true, "linkSupport": true},
				"implementation":    map[string]any{"dynamicRegistration": true, "linkSupport": true},
				"callHierarchy":     dynamic,
				"references":        dynamic,
				"documentHighlight": dynamic,
				"documentLink":      dynamic,
				"rename":            map[string]any{"dynamicRegistration": true, "prepareSupport": true},
				"codeAction": map[string]any{
					"dynamicRegistration": true,
					"codeActionLiteralSupport": map[string]any{
						"codeActionKind": map[string]any{"valueSet": []string{
							"", "quickfix", "refactor", "refactor.extract", "refactor.inline",
							"refactor.rewrite", "source", "source.organizeImports",
						}},
					},
					"dataSupport":        true,
					"resolveSupport":     map[string]any{"properties": []string{"edit", "command"}},
					"isPreferredSupport": true,
					"disabledSupport":    true,
				},
				"formatting":     dynamic,
				"documentSymbol": map[string]any{"dynamicRegistration": true, "hierarchicalDocumentSymbolSupport": true},
				"publishDiagnostics": map[string]any{
					"versionSupport": true,
					"tagSupport":     map[string]any{"valueSet": []int{1, 2}},
				},
			},
			"window": map[string]any{"workDoneProgress": true, "showDocument": map[string]any{"support": true}},
		},
	}
	c.conn.Request("initialize", params, func(result jsontext.Value, err error) {
		var res InitializeResult
		if err == nil {
			if derr := json.Unmarshal(result, &res); derr != nil {
				err = fmt.Errorf("initialize result: %w", derr)
			}
		}

		if err != nil {
			// The server is of no use. Closing the connection ends the
			// read loop, whose OnClose reports the exit once.
			c.mu.Lock()
			c.initErr = err
			c.mu.Unlock()
			c.fail(err)
			_ = c.conn.Close()
			if c.proc != nil {
				_ = c.proc.Kill()
			}

			return
		}

		// The capabilities land on the editor thread, which is the only
		// reader, and the queued calls run there right after.
		c.dispatch(func() {
			c.mu.Lock()
			c.Capabilities = res.Capabilities
			c.Encoding = ParseEncoding(res.Capabilities.PositionEncoding)
			c.sync = parseSync(res.Capabilities.TextDocumentSync)
			if res.ServerInfo != nil {
				c.Version = strings.TrimSpace(res.ServerInfo.Name + " " + shortVersion(res.ServerInfo.Version))
			}

			c.initialized = c.failed == nil
			pending := c.pending
			c.pending = nil
			c.mu.Unlock()
			if !c.initialized {
				return
			}

			_ = c.conn.Notify("initialized", map[string]any{})
			if c.config != nil {
				_ = c.conn.Notify("workspace/didChangeConfiguration", map[string]any{"settings": c.config})
			}

			for _, p := range pending {
				p.run()
			}
		})
	})
}

// Ready reports whether the handshake finished.
func (c *Client) Ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.initialized && c.failed == nil
}

// Failed returns the startup or connection error, if any.
func (c *Client) Failed() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.failed
}

// whenReady runs fn now or after the handshake completes. When the
// client failed, or fails before that, fail runs with the error instead.
func (c *Client) whenReady(fn func(), fail func(error)) {
	c.mu.Lock()
	failed := c.failed
	if c.initialized || failed != nil {
		c.mu.Unlock()
		switch {
		case failed == nil:
			fn()
		case fail != nil:
			fail(failed)
		}

		return
	}

	c.pending = append(c.pending, pendingCall{run: fn, fail: fail})
	c.mu.Unlock()
}

// failTo reports an error to a callback on the editor thread.
func failTo[T any](c *Client, cb func(T, error)) func(error) {
	return func(err error) {
		var zero T
		c.dispatch(func() { cb(zero, err) })
	}
}

// Stop asks the server to shut down and kills it when it does not exit
// within the grace period.
func (c *Client) Stop() {
	c.mu.Lock()
	c.stopped = true
	c.mu.Unlock()
	c.conn.Request("shutdown", nil, func(jsontext.Value, error) {
		_ = c.conn.Notify("exit", nil)
		_ = c.conn.Close()
	})
	if c.proc != nil {
		proc := c.proc
		time.AfterFunc(shutdownGrace, func() { _ = proc.Kill() })
	}
}

// shortVersion keeps a version a person reads: gopls sends its whole
// build info as JSON, whose main module version is the useful part.
func shortVersion(v string) string {
	var build struct {
		Main struct {
			Version string
		}
	}

	if strings.HasPrefix(v, "{") && json.Unmarshal([]byte(v), &build) == nil {
		return build.Main.Version
	}

	v, _, _ = strings.Cut(v, "\n")
	if len(v) > 40 {
		v = v[:40]
	}

	return strings.TrimSpace(v)
}
