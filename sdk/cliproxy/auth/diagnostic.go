package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// ExecuteDiagnosticStream pins a single credential and bypasses the outer retry loop.
// The regular executor still owns translation, transport and final payload rules.
func (m *Manager) ExecuteDiagnosticStream(ctx context.Context, id, model string, payload []byte) (*executor.StreamResult, error) {
	a, ok := m.GetByID(id)
	if !ok || a.Disabled || m.HomeEnabled() || id == "" {
		return nil, errors.New("diagnostic credential unavailable")
	}
	if a.Provider == "codex" && IsCodexUseSIWC(a) {
		ctx = WithCodexForceSIWC(ctx)
	}
	sid := uuid.NewString()
	opts := executor.Options{Stream: true, SourceFormat: sdktranslator.FormatOpenAIResponse, ResponseFormat: sdktranslator.FormatOpenAIResponse, OriginalRequest: payload, Headers: http.Header{"X-Session-Id": {sid}}, Metadata: map[string]any{executor.CanonicalSessionIDMetadataKey: sid, executor.PinnedAuthMetadataKey: id}}
	limit := 0
	return m.executeStreamMixedOnce(ctx, []string{a.Provider}, executor.Request{Model: model, Payload: payload}, opts, 1, &limit, 0, 0)
}
