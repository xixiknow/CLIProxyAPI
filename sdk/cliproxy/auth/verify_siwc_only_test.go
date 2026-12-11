package auth

import (
	"context"
	"net/http"
	"strings"
	"testing"

	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

type verifySpyExecutor struct {
	id                 string
	called             int
	seenForceSIWC      bool
	seenUseSIWCForReq  bool
	seenCodexClientReq bool
}

func (e *verifySpyExecutor) Identifier() string { return e.id }

func (e *verifySpyExecutor) Execute(ctx context.Context, auth *Auth, _ cliproxyexecutor.Request, _ cliproxyexecutor.Options) (cliproxyexecutor.Response, error) {
	e.called++
	e.seenForceSIWC = IsCodexForceSIWC(ctx)
	e.seenUseSIWCForReq = IsCodexUseSIWCForRequest(ctx, auth)
	e.seenCodexClientReq = IsCodexClientRequest(ctx)
	return cliproxyexecutor.Response{Payload: []byte(`{"id":"ok"}`)}, nil
}

func (e *verifySpyExecutor) ExecuteStream(ctx context.Context, auth *Auth, req cliproxyexecutor.Request, opts cliproxyexecutor.Options) (*cliproxyexecutor.StreamResult, error) {
	_, err := e.Execute(ctx, auth, req, opts)
	if err != nil {
		return nil, err
	}
	ch := make(chan cliproxyexecutor.StreamChunk, 1)
	ch <- cliproxyexecutor.StreamChunk{Payload: []byte("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ok\",\"status\":\"completed\"}}\n\n")}
	close(ch)
	return &cliproxyexecutor.StreamResult{Chunks: ch}, nil
}

func (e *verifySpyExecutor) Refresh(_ context.Context, auth *Auth) (*Auth, error) {
	return auth, nil
}

func (e *verifySpyExecutor) CountTokens(context.Context, *Auth, cliproxyexecutor.Request, cliproxyexecutor.Options) (cliproxyexecutor.Response, error) {
	return cliproxyexecutor.Response{}, nil
}

func (e *verifySpyExecutor) HttpRequest(context.Context, *Auth, *http.Request) (*http.Response, error) {
	return nil, nil
}

func TestVerifyInference_SIWCEnabled_RejectsMissingSIWCCredentialsWithoutTouchingCodex(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	exec := &verifySpyExecutor{id: "codex"}
	mgr.RegisterExecutor(exec)

	auth := &Auth{
		ID:       "codex-siwc-missing.json",
		Provider: "codex",
		Metadata: map[string]any{
			"type":         "codex",
			"access_token": "outer-codex-oauth-token",
			"use_siwc":     true,
		},
	}
	if _, err := mgr.Register(context.Background(), auth); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	_, err := mgr.VerifyInference(context.Background(), auth.ID, "gpt-5")
	if err == nil {
		t.Fatal("expected error when use_siwc=true and SIWC credentials are missing")
	}
	if !strings.Contains(err.Error(), "siwc") {
		t.Fatalf("expected SIWC-specific error, got: %v", err)
	}
	if exec.called != 0 {
		t.Fatalf("executor must NOT be invoked when SIWC credentials are missing; called=%d", exec.called)
	}
}

func TestVerifyInference_SIWCEnabled_ForcesSIWCEvenWhenClientLooksLikeCodex(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	exec := &verifySpyExecutor{id: "codex"}
	mgr.RegisterExecutor(exec)

	auth := &Auth{
		ID:       "codex-siwc-valid.json",
		Provider: "codex",
		Metadata: map[string]any{
			"type":         "codex",
			"access_token": "outer-codex-oauth-token",
			"use_siwc":     true,
			"siwc": map[string]any{
				"access_token":  "siwc-access-token",
				"refresh_token": "siwc-refresh-token",
				"client_id":     "siwc-client-id",
			},
		},
	}
	if _, err := mgr.Register(context.Background(), auth); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	// Simulate caller context that normally would bypass SIWC (Codex client UA + bypass flag).
	ctx := WithCodexClientRequest(context.Background(), true)
	ctx = WithCodexSIWCBypass(ctx, true)

	updated, err := mgr.VerifyInference(ctx, auth.ID, "gpt-5")
	if err != nil {
		t.Fatalf("VerifyInference failed: %v", err)
	}
	if updated == nil || !updated.InferenceVerified {
		t.Fatal("expected credential to be marked inference verified")
	}
	if exec.called != 1 {
		t.Fatalf("expected executor to be called once, got %d", exec.called)
	}
	if !exec.seenForceSIWC {
		t.Fatal("expected IsCodexForceSIWC(ctx) to be true during SIWC-enabled VerifyInference")
	}
	if !exec.seenUseSIWCForReq {
		t.Fatal("expected IsCodexUseSIWCForRequest(ctx, auth) to be true even with Codex client / bypass context")
	}
}

func TestVerifyInference_SIWCDisabled_DoesNotForceSIWC(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	exec := &verifySpyExecutor{id: "codex"}
	mgr.RegisterExecutor(exec)

	auth := &Auth{
		ID:       "codex-plain.json",
		Provider: "codex",
		Metadata: map[string]any{
			"type":         "codex",
			"access_token": "outer-codex-oauth-token",
			"use_siwc":     false,
		},
	}
	if _, err := mgr.Register(context.Background(), auth); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if _, err := mgr.VerifyInference(context.Background(), auth.ID, "gpt-5"); err != nil {
		t.Fatalf("VerifyInference failed: %v", err)
	}
	if exec.called != 1 {
		t.Fatalf("expected executor to be called once, got %d", exec.called)
	}
	if exec.seenForceSIWC {
		t.Fatal("expected IsCodexForceSIWC(ctx) to be false when use_siwc is disabled")
	}
	if exec.seenUseSIWCForReq {
		t.Fatal("expected IsCodexUseSIWCForRequest(ctx, auth) to be false when use_siwc is disabled")
	}
}
