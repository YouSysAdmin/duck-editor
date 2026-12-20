package lsp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
)

func (c *Client) handleNotify(method string, params jsontext.Value) {
	switch method {
	case "textDocument/publishDiagnostics":
		notify(c, params, func(p PublishDiagnosticsParams) {
			if c.OnDiagnostics != nil {
				c.OnDiagnostics(p)
			}
		})
	case "window/showMessage":
		notify(c, params, func(p ShowMessageParams) {
			if c.OnMessage != nil {
				c.OnMessage(p.Type, p.Message)
			}
		})
	case "window/logMessage":
		notify(c, params, func(p ShowMessageParams) {
			if c.OnLogMessage != nil {
				c.OnLogMessage(p.Type, p.Message)
			}
		})
	case "$/progress":
		notify(c, params, func(p ProgressParams) {
			if c.OnProgress != nil {
				c.OnProgress(strings.Trim(string(p.Token), "\""), p.Value)
			}
		})
	}
}

// notify decodes the params of a notification and hands them to handle
// on the editor thread, params that do not decode are dropped.
func notify[T any](c *Client, params jsontext.Value, handle func(T)) {
	var p T
	if err := json.Unmarshal(params, &p); err != nil {
		return
	}

	c.dispatch(func() { handle(p) })
}

func (c *Client) handleRequest(method string, params jsontext.Value) (any, *ResponseError) {
	switch method {
	case "workspace/configuration":
		var p ConfigurationParams
		_ = json.Unmarshal(params, &p)
		out := make([]any, len(p.Items))
		for i, item := range p.Items {
			out[i] = configSection(c.config, item.Section)
		}

		return out, nil
	case "client/registerCapability":
		var p struct {
			Registrations []Registration `json:"registrations"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &ResponseError{Code: -32602, Message: err.Error()}
		}

		// All or nothing, so the server knows what it got.
		for _, r := range p.Registrations {
			if !registrable(r.Method) {
				return nil, &ResponseError{Code: -32602, Message: "dynamic registration of " + r.Method + " is not supported"}
			}
		}

		done := make(chan struct{})
		c.dispatch(func() {
			reopen := false
			for _, r := range p.Registrations {
				c.register(r)
				reopen = reopen || r.Method == "textDocument/didOpen"
			}

			if reopen && c.OnReopen != nil {
				c.OnReopen()
			}

			close(done)
		})
		<-done

		return nil, nil
	case "client/unregisterCapability":
		// The protocol spells the field unregisterations.
		var p struct {
			Unregisterations []Unregistration `json:"unregisterations"`
			Unregistrations  []Unregistration `json:"unregistrations"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &ResponseError{Code: -32602, Message: err.Error()}
		}

		done := make(chan struct{})
		c.dispatch(func() {
			for _, u := range append(p.Unregisterations, p.Unregistrations...) {
				c.unregister(u)
			}

			close(done)
		})
		<-done

		return nil, nil
	case "workspace/workspaceFolders":
		return []WorkspaceFolder{{URI: PathToURI(c.Root), Name: c.Root}}, nil
	case "window/workDoneProgress/create":
		return nil, nil
	case "workspace/applyEdit":
		var p ApplyWorkspaceEditParams
		if err := json.Unmarshal(params, &p); err != nil {
			return map[string]any{"applied": false}, nil
		}

		type outcome struct {
			failed int
			err    error
		}
		done := make(chan outcome, 1)
		c.dispatch(func() {
			if c.OnApplyEdit == nil {
				done <- outcome{-1, errors.New("no editor")}

				return
			}

			failed, err := c.OnApplyEdit(p.Edit)
			done <- outcome{failed, err}
		})
		if out := <-done; out.err != nil {
			res := map[string]any{"applied": false, "failureReason": out.err.Error()}
			if out.failed >= 0 {
				res["failedChange"] = out.failed
			}

			return res, nil
		}

		return map[string]any{"applied": true}, nil
	case "window/showMessageRequest":
		var p ShowMessageRequestParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &ResponseError{Code: -32602, Message: err.Error()}
		}

		// The answer comes from the user, the connection keeps reading
		// until then.
		return AsyncResult(func(reply func(any, *ResponseError)) {
			c.dispatch(func() {
				if c.OnMessageRequest == nil {
					reply(nil, nil)

					return
				}

				c.OnMessageRequest(p, func(action *MessageActionItem) {
					if action == nil {
						reply(nil, nil)
					} else {
						reply(action, nil)
					}
				})
			})
		}), nil
	case "window/showDocument":
		var p ShowDocumentParams
		if err := json.Unmarshal(params, &p); err != nil {
			return map[string]any{"success": false}, nil
		}

		done := make(chan bool, 1)
		c.dispatch(func() { done <- c.OnShowDocument != nil && c.OnShowDocument(p) })

		return map[string]any{"success": <-done}, nil
	case "workspace/semanticTokens/refresh":
		c.dispatch(func() {
			if c.OnSemanticTokensRefresh != nil {
				c.OnSemanticTokensRefresh()
			}
		})

		return nil, nil
	case "workspace/inlayHint/refresh":
		c.dispatch(func() {
			if c.OnInlayHintRefresh != nil {
				c.OnInlayHintRefresh()
			}
		})

		return nil, nil
	}

	return nil, &ResponseError{Code: -32601, Message: "method not found: " + method}
}

// configSection walks a dotted section path through the config map.
func configSection(config any, section string) any {
	if section == "" {
		return config
	}

	cur := config
	for part := range strings.SplitSeq(section, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}

		cur, ok = m[part]
		if !ok {
			return nil
		}
	}

	return cur
}
