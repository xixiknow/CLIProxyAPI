package codex

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	"github.com/google/uuid"
)

func TestValidateAuthServiceBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "loopback ipv4", raw: "http://127.0.0.1:8788/", want: "http://127.0.0.1:8788"},
		{name: "loopback localhost", raw: "http://localhost:8788", want: "http://localhost:8788"},
		{name: "loopback ipv6", raw: "http://[::1]:8788/", want: "http://[::1]:8788"},
		{name: "remote https", raw: "https://auth.example.com/prefix/", want: "https://auth.example.com/prefix"},
		{name: "remote http rejected", raw: "http://10.0.0.5:8788", wantErr: true},
		{name: "userinfo rejected", raw: "https://user:pass@auth.example.com", wantErr: true},
		{name: "query rejected", raw: "http://127.0.0.1:8788?a=1", wantErr: true},
		{name: "empty rejected", raw: "   ", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateAuthServiceBaseURL(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tc.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveAuthServiceProxy(t *testing.T) {
	// Empty proxy must resolve to nil so JSON encodes "proxy": null.
	gotNil, err := ResolveAuthServiceProxy("", nil)
	if err != nil || gotNil != nil {
		t.Fatalf("expected nil proxy without error, got (%#v, %v)", gotNil, err)
	}

	// socks5:// must normalize to socks5h://.
	gotSingle, err := ResolveAuthServiceProxy("socks5://user:pass@127.0.0.1:1080", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotSingle != "socks5h://user:pass@127.0.0.1:1080" {
		t.Fatalf("got %q, want socks5h normalized", gotSingle)
	}

	// Two-hop chain validation.
	gotChain, err := ResolveAuthServiceProxy("", &AuthServiceProxyChain{
		Entry: "http://127.0.0.1:7890",
		Exit:  "socks5://10.0.0.2:1080",
	})
	if err != nil {
		t.Fatalf("unexpected chain error: %v", err)
	}
	chain, ok := gotChain.(*AuthServiceProxyChain)
	if !ok || chain.Entry != "http://127.0.0.1:7890" || chain.Exit != "socks5h://10.0.0.2:1080" {
		t.Fatalf("unexpected chain result: %#v", gotChain)
	}

	// Invalid scheme rejected.
	if _, err := ResolveAuthServiceProxy("ftp://127.0.0.1:21", nil); err == nil {
		t.Fatal("expected ftp scheme to be rejected")
	}
}

func TestValidateAuthServiceCallbackURL(t *testing.T) {
	const state = "abcdefghijklmnopqrstuvwxyz0123456789_-ABCD"

	code, err := ValidateAuthServiceCallbackURL(
		"http://localhost:1455/auth/callback?code=auth_code_123&state="+state+"&iss=https%3A%2F%2Fauth.openai.com",
		state,
	)
	if err != nil || code != "auth_code_123" {
		t.Fatalf("expected valid callback, got code=%q err=%v", code, err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"wrong origin", "http://127.0.0.1:1455/auth/callback?code=abc&state=" + state},
		{"wrong path", "http://localhost:1455/callback?code=abc&state=" + state},
		{"duplicate query key", "http://localhost:1455/auth/callback?code=a&code=b&state=" + state},
		{"state mismatch", "http://localhost:1455/auth/callback?code=abc&state=wrongstate012345678901234567890123"},
		{"fragment rejected", "http://localhost:1455/auth/callback?code=abc&state=" + state + "#frag"},
		{"wrong iss", "http://localhost:1455/auth/callback?code=abc&state=" + state + "&iss=https://evil.example"},
		{"oauth error", "http://localhost:1455/auth/callback?error=access_denied&state=" + state},
		{"missing code", "http://localhost:1455/auth/callback?state=" + state},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, errCase := ValidateAuthServiceCallbackURL(tc.raw, state); errCase == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestAuthServiceAuthenticateDirectNoProxyAndStreaming(t *testing.T) {
	const serviceToken = "0123456789abcdef0123456789abcdef"
	state, err := GenerateAuthServiceState()
	if err != nil {
		t.Fatal(err)
	}
	pkce, err := GeneratePKCECodes()
	if err != nil {
		t.Fatal(err)
	}
	authURL, err := NewCodexAuth(nil).GenerateAuthURL(state, pkce)
	if err != nil {
		t.Fatal(err)
	}
	taskID := strings.ToLower(uuid.NewString())
	fixedNow := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)

	var capturedBody map[string]any
	var rawBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/authenticate" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+serviceToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var bodyBuf strings.Builder
		buf := make([]byte, 4096)
		for {
			n, errRead := r.Body.Read(buf)
			if n > 0 {
				bodyBuf.Write(buf[:n])
			}
			if errRead != nil {
				break
			}
		}
		rawBody = bodyBuf.String()
		if errUnmarshal := json.Unmarshal([]byte(rawBody), &capturedBody); errUnmarshal != nil {
			t.Errorf("unmarshal request: %v", errUnmarshal)
		}

		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		events := []string{
			`{"type":"accepted","task_id":"` + taskID + `","seq":1,"stage":"authorizing"}` + "\n",
			`{"type":"progress","task_id":"` + taskID + `","seq":2,"stage":"verifying_password"}` + "\n",
			`{"type":"heartbeat","task_id":"` + taskID + `","seq":3,"stage":"verifying_password"}` + "\n",
			`{"type":"result","task_id":"` + taskID + `","seq":4,"payload":{"status":"callback_ready","callback_url":"http://localhost:1455/auth/callback?code=code_ok&state=` + state + `","selected_workspace":{"id":"ws_org_1","kind":"organization","name":"Acme"},"selection_reason":"organization_preferred","candidate_count":2}}` + "\n",
		}
		for _, ev := range events {
			_, _ = w.Write([]byte(ev))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	client, err := NewAuthServiceClient(srv.URL, serviceToken)
	if err != nil {
		t.Fatal(err)
	}

	var stages []string
	res, err := client.Authenticate(context.Background(), AuthServiceRequest{
		TaskID:          taskID,
		Email:           "user@example.com",
		Password:        "secret-pass",
		MFASecret:       "",
		AuthURL:         authURL,
		ProxyURL:        "", // No proxy -> must serialize as "proxy": null
		WorkspacePolicy: "auto",
		ExpiresAt:       fixedNow.Add(10 * time.Minute),
	}, state, AuthServiceOptions{
		Now:        func() time.Time { return fixedNow },
		OnProgress: func(stage string) { stages = append(stages, stage) },
	})
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	// Verify JSON wire format explicitly contains null proxy and null mfa_secret.
	if !strings.Contains(rawBody, `"proxy":null`) {
		t.Fatalf("expected explicit \"proxy\":null in wire request, got: %s", rawBody)
	}
	if !strings.Contains(rawBody, `"mfa_secret":null`) {
		t.Fatalf("expected explicit \"mfa_secret\":null in wire request, got: %s", rawBody)
	}
	if capturedBody["expires_at"] != "2026-12-10T14:10:00.000Z" {
		t.Fatalf("unexpected expires_at: %#v", capturedBody["expires_at"])
	}
	if res.Code != "code_ok" || res.SelectedWorkspace == nil || res.SelectedWorkspace.ID != "ws_org_1" || res.SelectionReason != "organization_preferred" || res.CandidateCount != 2 {
		t.Fatalf("unexpected result: %#v", res)
	}
	if len(stages) != 3 || stages[0] != "authorizing" || stages[1] != "verifying_password" {
		t.Fatalf("unexpected stages: %#v", stages)
	}
}

func TestAuthServiceAuthenticateStreamErrors(t *testing.T) {
	const serviceToken = "0123456789abcdef0123456789abcdef"
	state, _ := GenerateAuthServiceState()
	pkce, _ := GeneratePKCECodes()
	authURL, _ := NewCodexAuth(nil).GenerateAuthURL(state, pkce)
	taskID := strings.ToLower(uuid.NewString())
	fixedNow := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)

	t.Run("http 200 business failure", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = w.Write([]byte(`{"type":"accepted","task_id":"` + taskID + `","seq":1,"stage":"authorizing"}` + "\n"))
			_, _ = w.Write([]byte(`{"type":"result","task_id":"` + taskID + `","seq":2,"payload":{"status":"failed","error":{"code":"password_rejected","stage":"verifying_password","retryable":false}}}` + "\n"))
		}))
		defer srv.Close()

		client, _ := NewAuthServiceClient(srv.URL, serviceToken)
		_, err := client.Authenticate(context.Background(), AuthServiceRequest{
			TaskID:    taskID,
			Email:     "u@example.com",
			Password:  "bad",
			AuthURL:   authURL,
			ExpiresAt: fixedNow.Add(10 * time.Minute),
		}, state, AuthServiceOptions{Now: func() time.Time { return fixedNow }})
		authErr, ok := err.(*AuthServiceError)
		if !ok || authErr.Code != "password_rejected" || authErr.Stage != "verifying_password" || authErr.Retryable {
			t.Fatalf("expected password_rejected AuthServiceError, got %#v", err)
		}
	})

	t.Run("http 429 retry-after", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "15")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"capacity_exceeded","retryable":true}}`))
		}))
		defer srv.Close()

		client, _ := NewAuthServiceClient(srv.URL, serviceToken)
		_, err := client.Authenticate(context.Background(), AuthServiceRequest{
			TaskID:    taskID,
			Email:     "u@example.com",
			Password:  "pwd",
			AuthURL:   authURL,
			ExpiresAt: fixedNow.Add(10 * time.Minute),
		}, state, AuthServiceOptions{Now: func() time.Time { return fixedNow }})
		authErr, ok := err.(*AuthServiceError)
		if !ok || authErr.Code != "capacity_exceeded" || authErr.RetryAfter != 15 || !authErr.Retryable {
			t.Fatalf("expected 429 capacity_exceeded, got %#v", err)
		}
	})

	t.Run("seq gap rejected", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = w.Write([]byte(`{"type":"accepted","task_id":"` + taskID + `","seq":1,"stage":"authorizing"}` + "\n"))
			_, _ = w.Write([]byte(`{"type":"result","task_id":"` + taskID + `","seq":3,"payload":{"status":"callback_ready","callback_url":"http://localhost:1455/auth/callback?code=c&state=` + state + `"}}` + "\n"))
		}))
		defer srv.Close()

		client, _ := NewAuthServiceClient(srv.URL, serviceToken)
		_, err := client.Authenticate(context.Background(), AuthServiceRequest{
			TaskID:    taskID,
			Email:     "u@example.com",
			Password:  "pwd",
			AuthURL:   authURL,
			ExpiresAt: fixedNow.Add(10 * time.Minute),
		}, state, AuthServiceOptions{Now: func() time.Time { return fixedNow }})
		authErr, ok := err.(*AuthServiceError)
		if !ok || authErr.Code != "stream_invalid" {
			t.Fatalf("expected stream_invalid, got %#v", err)
		}
	})
}

func TestAuthServiceExchangeSessionSingleUse(t *testing.T) {
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	sess, err := NewAuthServiceExchangeSession(now)
	if err != nil {
		t.Fatal(err)
	}
	callback := "http://localhost:1455/auth/callback?code=once_code&state=" + sess.State

	var calls atomic.Int32
	exchangeFn := func(_ context.Context, code string, _ *PKCECodes) (*CodexAuthBundle, error) {
		calls.Add(1)
		return &CodexAuthBundle{
			TokenData: CodexTokenData{
				AccessToken:  "at_" + code,
				RefreshToken: "rt_" + code,
				IDToken:      "id_" + code,
			},
		}, nil
	}

	bundle, err := sess.Exchange(context.Background(), callback, exchangeFn, now.Add(time.Minute))
	if err != nil || bundle == nil || bundle.TokenData.AccessToken != "at_once_code" {
		t.Fatalf("first exchange failed: bundle=%#v err=%v", bundle, err)
	}
	if _, errSecond := sess.Exchange(context.Background(), callback, exchangeFn, now.Add(2*time.Minute)); errSecond == nil {
		t.Fatal("expected second exchange on same session to fail")
	}
	if calls.Load() != 1 {
		t.Fatalf("expected exchangeFn called exactly once, got %d", calls.Load())
	}
}

func TestVerifyCodexIDTokenRSAAndECDSA(t *testing.T) {
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	var issuerURL string
	oidcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":   issuerURL,
				"jwks_uri": issuerURL + "/jwks.json",
			})
		case "/jwks.json":
			eBytes := big.NewInt(int64(rsaKey.E)).Bytes()
			xBytes := make([]byte, 32)
			yBytes := make([]byte, 32)
			ecKey.X.FillBytes(xBytes)
			ecKey.Y.FillBytes(yBytes)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{
					{
						"kty": "RSA",
						"kid": "rsa-1",
						"use": "sig",
						"alg": "RS256",
						"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
						"e":   base64.RawURLEncoding.EncodeToString(eBytes),
					},
					{
						"kty": "EC",
						"kid": "ec-1",
						"use": "sig",
						"alg": "ES256",
						"crv": "P-256",
						"x":   base64.RawURLEncoding.EncodeToString(xBytes),
						"y":   base64.RawURLEncoding.EncodeToString(yBytes),
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer oidcServer.Close()
	issuerURL = oidcServer.URL

	signToken := func(alg, kid string, claims map[string]any) string {
		hdrBytes, _ := json.Marshal(map[string]any{"alg": alg, "typ": "JWT", "kid": kid})
		payBytes, _ := json.Marshal(claims)
		signingInput := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payBytes)
		digest := sha256.Sum256([]byte(signingInput))
		var sig []byte
		if alg == "RS256" {
			sig, _ = rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, digest[:])
		} else {
			r, s, _ := ecdsa.Sign(rand.Reader, ecKey, digest[:])
			sig = make([]byte, 64)
			r.FillBytes(sig[:32])
			s.FillBytes(sig[32:])
		}
		return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
	}

	validClaims := map[string]any{
		"iss":   issuerURL,
		"aud":   []string{ClientID},
		"sub":   "user-sub-1",
		"email": "Alice@Example.com",
		"iat":   now.Add(-time.Minute).Unix(),
		"exp":   now.Add(time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_123",
			"chatgpt_plan_type":  "team",
		},
	}

	for _, tc := range []struct {
		alg string
		kid string
	}{
		{"RS256", "rsa-1"},
		{"ES256", "ec-1"},
	} {
		t.Run(tc.alg, func(t *testing.T) {
			tok := signToken(tc.alg, tc.kid, validClaims)
			ident, errVerify := verifyCodexIDTokenWithIssuer(context.Background(), oidcServer.Client(), issuerURL, ClientID, "", true, tok, "alice@example.com", "acct_123", now)
			if errVerify != nil {
				t.Fatalf("verify failed: %v", errVerify)
			}
			if ident.AccountID != "acct_123" || ident.PlanType != "team" || ident.Email != "Alice@Example.com" {
				t.Fatalf("unexpected identity: %#v", ident)
			}
		})
	}

	t.Run("identity mismatch on account_id", func(t *testing.T) {
		tok := signToken("RS256", "rsa-1", validClaims)
		_, errVerify := verifyCodexIDTokenWithIssuer(context.Background(), oidcServer.Client(), issuerURL, ClientID, "", true, tok, "alice@example.com", "acct_other", now)
		authErr, ok := errVerify.(*AuthServiceError)
		if !ok || authErr.Code != "identity_mismatch" {
			t.Fatalf("expected identity_mismatch, got %#v", errVerify)
		}
	})

	t.Run("tampered signature rejected", func(t *testing.T) {
		tok := signToken("RS256", "rsa-1", validClaims)
		parts := strings.Split(tok, ".")
		parts[2] = base64.RawURLEncoding.EncodeToString(make([]byte, 256))
		_, errVerify := verifyCodexIDTokenWithIssuer(context.Background(), oidcServer.Client(), issuerURL, ClientID, "", true, strings.Join(parts, "."), "alice@example.com", "acct_123", now)
		authErr, ok := errVerify.(*AuthServiceError)
		if !ok || authErr.Code != "token_verification_failed" {
			t.Fatalf("expected token_verification_failed, got %#v", errVerify)
		}
	})

	t.Run("siwc custom audience and nonce verified without chatgpt_account_id", func(t *testing.T) {
		siwcClaims := map[string]any{
			"iss":   issuerURL,
			"aud":   []string{"oaiapp_1234567890abcd"},
			"sub":   "user-sub-1",
			"nonce": "siwc-nonce-value-12345678",
			"email": "Alice@Example.com",
			"iat":   now.Add(-time.Minute).Unix(),
			"exp":   now.Add(time.Hour).Unix(),
			"https://api.openai.com/auth": map[string]any{
				"per_user_salt": "lvAqjHmtGDJ",
			},
		}
		tok := signToken("RS256", "rsa-1", siwcClaims)
		ident, errVerify := verifyCodexIDTokenWithIssuer(context.Background(), oidcServer.Client(), issuerURL, "oaiapp_1234567890abcd", "siwc-nonce-value-12345678", false, tok, "alice@example.com", "acct_123", now)
		if errVerify != nil || ident.AccountID != "acct_123" {
			t.Fatalf("expected SIWC token valid without chatgpt_account_id, got ident=%#v err=%v", ident, errVerify)
		}
		// Codex OAuth (requireAccountID=true) must still reject missing chatgpt_account_id.
		_, errCodexMissing := verifyCodexIDTokenWithIssuer(context.Background(), oidcServer.Client(), issuerURL, "oaiapp_1234567890abcd", "siwc-nonce-value-12345678", true, tok, "alice@example.com", "acct_123", now)
		if authErr, ok := errCodexMissing.(*AuthServiceError); !ok || authErr.Code != "identity_mismatch" {
			t.Fatalf("expected identity_mismatch when requireAccountID=true, got %#v", errCodexMissing)
		}
		// Nonce mismatch must return identity_mismatch.
		_, errNonce := verifyCodexIDTokenWithIssuer(context.Background(), oidcServer.Client(), issuerURL, "oaiapp_1234567890abcd", "wrong-nonce-value-12345678", false, tok, "alice@example.com", "acct_123", now)
		authErr, ok := errNonce.(*AuthServiceError)
		if !ok || authErr.Code != "identity_mismatch" {
			t.Fatalf("expected identity_mismatch on nonce mismatch, got %#v", errNonce)
		}
	})
}

func TestAuthServiceAuthenticateSIWCAndExchange(t *testing.T) {
	const serviceToken = "0123456789abcdef0123456789abcdef"
	fixedNow := time.Date(2026, 12, 11, 5, 0, 0, 0, time.UTC)
	sess, err := NewAuthServiceSIWCExchangeSession("", SIWCRedirectURI, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	authURL, err := NewCodexAuth(nil).GenerateSIWCAuthURL(sess.State, sess.Nonce, sess.DeviceID, sess.RedirectURI, sess.PKCE)
	if err != nil {
		t.Fatal(err)
	}
	taskID := strings.ToLower(uuid.NewString())

	var rawBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/siwc" {
			http.NotFound(w, r)
			return
		}
		buf := make([]byte, 16384)
		n, _ := r.Body.Read(buf)
		rawBody = string(buf[:n])

		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		events := []string{
			`{"type":"accepted","task_id":"` + taskID + `","seq":1,"stage":"authorizing"}` + "\n",
			`{"type":"progress","task_id":"` + taskID + `","seq":2,"stage":"selecting_workspace"}` + "\n",
			`{"type":"progress","task_id":"` + taskID + `","seq":3,"stage":"granting_consent"}` + "\n",
			`{"type":"result","task_id":"` + taskID + `","seq":4,"payload":{"status":"callback_ready","callback_url":"http://127.0.0.1:1455/auth/callback?code=siwc_code_1&state=` + sess.State + `&iss=https%3A%2F%2Fauth.openai.com&client_id=oaiapp_testclient1234","client_id":"oaiapp_testclient1234","selected_workspace":{"id":"ws_1","kind":"organization"},"selection_reason":"explicit_id","candidate_count":1}}` + "\n",
		}
		for _, ev := range events {
			_, _ = w.Write([]byte(ev))
		}
	}))
	defer srv.Close()

	client, err := NewAuthServiceClient(srv.URL, serviceToken)
	if err != nil {
		t.Fatal(err)
	}
	var stages []string
	res, err := client.AuthenticateSIWC(context.Background(), AuthServiceRequest{
		TaskID:            taskID,
		Email:             "alice@example.com",
		Password:          "pw",
		AuthURL:           authURL,
		ExpectedAccountID: "ws_1",
		AgentName:         "CLIProxyAPI",
		ExpiresAt:         sess.ExpiresAt,
	}, sess.State, sess.RedirectURI, AuthServiceOptions{
		Now:        func() time.Time { return fixedNow },
		OnProgress: func(stage string) { stages = append(stages, stage) },
	})
	if err != nil {
		t.Fatalf("AuthenticateSIWC failed: %v", err)
	}
	if !strings.Contains(rawBody, `"proxy":null`) || !strings.Contains(rawBody, `"agent_name":"CLIProxyAPI"`) {
		t.Fatalf("unexpected SIWC wire body: %s", rawBody)
	}
	if res.ClientID != "oaiapp_testclient1234" || res.Code != "siwc_code_1" {
		t.Fatalf("unexpected SIWC result: %#v", res)
	}
	if len(stages) != 3 || stages[2] != "granting_consent" {
		t.Fatalf("expected granting_consent stage, got %#v", stages)
	}

	// Single-use SIWC exchange check.
	var calls atomic.Int32
	tok, errEx := sess.Exchange(context.Background(), res.CallbackURL, func(_ context.Context, code, clientID, redirectURI, deviceID string, _ *PKCECodes) (*CodexSIWCTokenData, error) {
		calls.Add(1)
		return &CodexSIWCTokenData{
			AccessToken:  "siwc_at_" + code,
			RefreshToken: "siwc_rt_" + code,
			IDToken:      "siwc_id_" + code,
			ClientID:     clientID,
			DeviceID:     deviceID,
		}, nil
	}, fixedNow.Add(time.Minute))
	if errEx != nil || tok.ClientID != "oaiapp_testclient1234" {
		t.Fatalf("SIWC exchange failed: tok=%#v err=%v", tok, errEx)
	}
	if _, errDup := sess.Exchange(context.Background(), res.CallbackURL, func(_ context.Context, _, _, _, _ string, _ *PKCECodes) (*CodexSIWCTokenData, error) {
		calls.Add(1)
		return nil, nil
	}, fixedNow.Add(2*time.Minute)); errDup == nil {
		t.Fatal("expected second SIWC exchange to fail")
	}
	if calls.Load() != 1 {
		t.Fatalf("expected SIWC exchangeFn called once, got %d", calls.Load())
	}
}
