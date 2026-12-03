package compiler

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/Grizak/Wick/src/internal/lsp"
	"github.com/spf13/cobra"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
	"github.com/tliron/glsp/server"
)

func RunLSP(cmd *cobra.Command, args []string) error {
	openClose := true
	syncKind := protocol.TextDocumentSyncKindFull
	includeText := true

	// This is the object that actually holds your publish() logic
	lspHandler := &LspHandler{}

	h := &protocol.Handler{
		Initialize: func(ctx *glsp.Context, params *protocol.InitializeParams) (any, error) {
			return &protocol.InitializeResult{
				Capabilities: protocol.ServerCapabilities{
					TextDocumentSync: &protocol.TextDocumentSyncOptions{
						OpenClose: &openClose,
						Change:    &syncKind,
						Save: &protocol.SaveOptions{
							IncludeText: &includeText,
						},
					},
				},
			}, nil
		},
		Initialized: func(ctx *glsp.Context, params *protocol.InitializedParams) error {
			return nil
		},
		Shutdown: func(ctx *glsp.Context) error {
			return nil
		},
		Exit: func(ctx *glsp.Context) error {
			os.Exit(0)
			return nil
		},
		TextDocumentDidOpen: func(ctx *glsp.Context, params *protocol.DidOpenTextDocumentParams) error {
			return lspHandler.TextDocumentDidOpen(ctx, params)
		},
		TextDocumentDidChange: func(ctx *glsp.Context, params *protocol.DidChangeTextDocumentParams) error {
			return lspHandler.TextDocumentDidChange(ctx, params)
		},
		TextDocumentDidSave: func(ctx *glsp.Context, params *protocol.DidSaveTextDocumentParams) error {
			// params.Text is only filled because IncludeText: true above
			// If it's empty, fall back to re-reading the file from disk
			text := *params.Text
			if text == "" {
				if data, err := os.ReadFile(uriToPath(params.TextDocument.URI)); err == nil {
					text = string(data)
				}
			}
			return lspHandler.publishFromText(ctx, params.TextDocument.URI, text)
		},
	}

	srv := server.NewServer(h, "wick", false)
	return srv.RunStdio()
}

type LspHandler struct{}

func (h *LspHandler) TextDocumentDidOpen(ctx *glsp.Context, params *protocol.DidOpenTextDocumentParams) error {
	h.publish(ctx, params.TextDocument.URI, params.TextDocument.Text)
	return nil
}

func (h *LspHandler) TextDocumentDidChange(ctx *glsp.Context, params *protocol.DidChangeTextDocumentParams) error {
	if len(params.ContentChanges) == 0 {
		return nil
	}

	last := params.ContentChanges[len(params.ContentChanges)-1]

	var text string
	switch v := last.(type) {
	case map[string]any:
		// This is what glsp v0.2.2 actually sends for []any
		if t, ok := v["text"].(string); ok {
			text = t
		}
	case string:
		text = v
	default:
		// Fallback: marshal whatever it is, pull out "text"
		if data, err := json.Marshal(v); err == nil {
			var ev struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(data, &ev); err == nil {
				text = ev.Text
			}
		}
	}

	h.publish(ctx, params.TextDocument.URI, text)
	return nil
}

func (h *LspHandler) publish(ctx *glsp.Context, uri string, text string) {
	diags := lsp.ParseAndCheck(uri, text)

	lspDiags := make([]protocol.Diagnostic, 0, len(diags))
	for _, d := range diags {
		lspDiags = append(lspDiags, lsp.ToLSP(d))
	}

	ctx.Notify(protocol.ServerTextDocumentPublishDiagnostics, protocol.PublishDiagnosticsParams{
		URI:         uri,
		Diagnostics: lspDiags,
	})
}

func (h *LspHandler) publishFromText(ctx *glsp.Context, uri string, text string) error {
	h.publish(ctx, uri, text)
	return nil
}

func uriToPath(uri string) string {
	// file:///home/grizak/... -> /home/grizak/...
	return strings.TrimPrefix(uri, "file://")
}
