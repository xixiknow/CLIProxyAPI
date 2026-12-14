package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

type diagnosticRecorder struct {
	schedulerTestExecutor
	seen     []string
	sessions []string
}

func (r *diagnosticRecorder) ExecuteStream(_ context.Context, a *Auth, _ executor.Request, o executor.Options) (*executor.StreamResult, error) {
	r.seen = append(r.seen, a.ID)
	session, _ := o.Metadata[executor.CanonicalSessionIDMetadataKey].(string)
	r.sessions = append(r.sessions, session)
	if len(r.seen) > 1 {
		return nil, errors.New("simulated failure")
	}
	ch := make(chan executor.StreamChunk, 1)
	ch <- executor.StreamChunk{Payload: []byte(`data: {"type":"response.completed"}`)}
	close(ch)
	return &executor.StreamResult{Chunks: ch}, nil
}
func TestDiagnosticSingleCredential(t *testing.T) {
	const provider, model = "diagnostic-test", "diagnostic-model"
	m := NewManager(nil, &FillFirstSelector{}, nil)
	rec := &diagnosticRecorder{schedulerTestExecutor: schedulerTestExecutor{provider: provider}}
	m.RegisterExecutor(rec)
	m.SetRetryConfig(3, 0, 3)
	for _, id := range []string{"high", "pinned"} {
		a := &Auth{ID: t.Name() + id, Provider: provider, Status: StatusActive, Attributes: map[string]string{AttributeAuthKind: AuthKindAPIKey}}
		if id == "high" {
			a.Attributes["priority"] = "10"
		}
		registry.GetGlobalRegistry().RegisterClient(a.ID, provider, []*registry.ModelInfo{{ID: model}})
		t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(a.ID) })
		if _, err := m.Register(WithSkipPersist(t.Context()), a); err != nil {
			t.Fatal(err)
		}
	}
	id := t.Name() + "pinned"
	result, err := m.ExecuteDiagnosticStream(t.Context(), id, model, []byte(`{"model":"diagnostic-model"}`))
	if err != nil {
		t.Fatal(err)
	}
	for range result.Chunks {
	}
	if _, err := m.ExecuteDiagnosticStream(t.Context(), id, model, []byte(`{"model":"diagnostic-model"}`)); err == nil {
		t.Fatal("failure was hidden")
	}
	if len(rec.seen) != 2 || rec.seen[0] != id || rec.seen[1] != id || rec.sessions[0] == "" || rec.sessions[0] == rec.sessions[1] {
		t.Fatalf("unexpected selection: %v", rec.seen)
	}
}
