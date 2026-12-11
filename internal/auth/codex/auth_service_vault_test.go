package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuthServiceAccountVaultEncryptsAndRoundTrips(t *testing.T) {
	authDir := t.TempDir()
	vault := NewAuthServiceAccountVault(authDir)

	pwd := "SuperSecretPass!2026"
	mfa := "JBSWY3DPEHPK3PXP"
	acctID := "ws_org_1"
	policy := "prefer_organization"
	agent := "CLIProxyAPI-Maintainer"
	maintainSIWC := true

	profile, errUpsert := vault.Upsert(AuthServiceAccountUpsert{
		AuthID:          "codex-test-alice.json",
		Email:           "alice@example.com",
		Password:        &pwd,
		MFASecret:       &mfa,
		AccountID:       &acctID,
		WorkspacePolicy: &policy,
		AgentName:       &agent,
		MaintainSIWC:    &maintainSIWC,
	})
	if errUpsert != nil {
		t.Fatalf("Upsert failed: %v", errUpsert)
	}
	if !profile.Enabled || !profile.MaintainCodex || !profile.MaintainSIWC {
		t.Fatalf("unexpected default flags: %#v", profile)
	}
	if !strings.HasPrefix(profile.PasswordEnc, "v1:") || !strings.HasPrefix(profile.MFASecretEnc, "v1:") {
		t.Fatalf("expected v1 encrypted secrets, got pwd=%q mfa=%q", profile.PasswordEnc, profile.MFASecretEnc)
	}

	// Ensure on-disk JSON never contains plaintext secrets.
	rawVault, errRead := os.ReadFile(filepath.Join(authDir, authServiceVaultFileName))
	if errRead != nil {
		t.Fatalf("read vault file: %v", errRead)
	}
	rawStr := string(rawVault)
	if strings.Contains(rawStr, pwd) || strings.Contains(rawStr, mfa) {
		t.Fatalf("vault file on disk leaked plaintext secrets: %s", rawStr)
	}

	// Verify key file was generated and decryption round-trips.
	if _, errStat := os.Stat(filepath.Join(authDir, authServiceVaultKeyName)); errStat != nil {
		t.Fatalf("expected generated key file: %v", errStat)
	}
	gotProfile, gotSecrets, errGet := vault.Get("codex-test-alice.json", true)
	if errGet != nil {
		t.Fatalf("Get failed: %v", errGet)
	}
	if gotProfile == nil || gotSecrets == nil {
		t.Fatalf("expected profile and secrets")
	}
	if gotSecrets.Password != pwd || gotSecrets.MFASecret != mfa {
		t.Fatalf("decrypted secrets mismatch: got (%q, %q)", gotSecrets.Password, gotSecrets.MFASecret)
	}

	// Upsert without password/mfa preserves existing encrypted secrets.
	disabled := false
	updated, errUp2 := vault.Upsert(AuthServiceAccountUpsert{
		AuthID:  "codex-test-alice.json",
		Enabled: &disabled,
	})
	if errUp2 != nil {
		t.Fatalf("second Upsert failed: %v", errUp2)
	}
	if updated.Enabled {
		t.Fatalf("expected enabled=false")
	}
	_, gotSecrets2, errGet2 := vault.Get("codex-test-alice.json", true)
	if errGet2 != nil || gotSecrets2.Password != pwd || gotSecrets2.MFASecret != mfa {
		t.Fatalf("secrets were not preserved across partial update: err=%v secrets=%#v", errGet2, gotSecrets2)
	}

	// UpdateStatus persists status fields without disturbing secrets.
	checkTime := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	if errSt := vault.UpdateStatus("codex-test-alice.json", func(p *AuthServiceAccountProfile) {
		p.LastCheckAt = checkTime
		p.ConsecutiveFails = 2
		p.StoppedReason = "password_rejected"
	}); errSt != nil {
		t.Fatalf("UpdateStatus failed: %v", errSt)
	}
	listed, errList := vault.List()
	if errList != nil || len(listed) != 1 {
		t.Fatalf("List failed: err=%v len=%d", errList, len(listed))
	}
	if listed[0].StoppedReason != "password_rejected" || listed[0].ConsecutiveFails != 2 {
		t.Fatalf("unexpected status after UpdateStatus: %#v", listed[0])
	}

	// Updating password clears failure / stopped reason automatically.
	pwd2 := "RotatedPass!2026"
	cleared, errRot := vault.Upsert(AuthServiceAccountUpsert{
		AuthID:   "codex-test-alice.json",
		Password: &pwd2,
	})
	if errRot != nil {
		t.Fatalf("password rotation failed: %v", errRot)
	}
	if cleared.StoppedReason != "" || cleared.ConsecutiveFails != 0 {
		t.Fatalf("expected password update to reset failure state: %#v", cleared)
	}

	// Delete removes the profile.
	deleted, errDel := vault.Delete("codex-test-alice.json")
	if errDel != nil || !deleted {
		t.Fatalf("Delete failed: deleted=%v err=%v", deleted, errDel)
	}
	listedAfter, errList2 := vault.List()
	if errList2 != nil || len(listedAfter) != 0 {
		t.Fatalf("expected empty vault after delete, got len=%d err=%v", len(listedAfter), errList2)
	}
}

func TestAuthServiceAccountVaultUsesEnvKeyOverride(t *testing.T) {
	t.Setenv(authServiceVaultKeyEnv, "custom-operator-vault-passphrase")
	authDir := t.TempDir()
	vault := NewAuthServiceAccountVault(authDir)

	pwd := "EnvKeyProtectedPass"
	if _, err := vault.Upsert(AuthServiceAccountUpsert{
		AuthID:   "codex-env.json",
		Email:    "env@example.com",
		Password: &pwd,
	}); err != nil {
		t.Fatalf("Upsert with env key failed: %v", err)
	}

	// Key file should not be created when env key is set.
	if _, errStat := os.Stat(filepath.Join(authDir, authServiceVaultKeyName)); !os.IsNotExist(errStat) {
		t.Fatalf("expected no generated key file when %s is set, stat err=%v", authServiceVaultKeyEnv, errStat)
	}

	_, secrets, errGet := vault.Get("codex-env.json", true)
	if errGet != nil || secrets == nil || secrets.Password != pwd {
		t.Fatalf("decrypt with env key failed: err=%v secrets=%#v", errGet, secrets)
	}
}
