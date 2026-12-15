package codex

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
)

const (
	authServiceVaultFileName = ".codex-auth-service-vault.json"
	authServiceVaultKeyName  = ".codex-auth-service.key"
	authServiceVaultKeyEnv   = "CODEX_AUTH_SERVICE_VAULT_KEY"
)

// AuthServiceAccountProfile stores encrypted credentials and maintenance settings
// for automatically re-authenticating a Codex/SIWC credential when login drops.
type AuthServiceAccountProfile struct {
	AuthID            string    `json:"auth_id"`
	Email             string    `json:"email"`
	PasswordEnc       string    `json:"password_enc,omitempty"`
	MFASecretEnc      string    `json:"mfa_secret_enc,omitempty"`
	AccountID         string    `json:"account_id,omitempty"`
	WorkspacePolicy   string    `json:"workspace_policy,omitempty"`
	AgentName         string    `json:"agent_name,omitempty"`
	ProxyURL          string    `json:"proxy_url,omitempty"`
	MaintainCodex     bool      `json:"maintain_codex"`
	MaintainSIWC      bool      `json:"maintain_siwc"`
	Enabled           bool      `json:"enabled"`
	UpdatedAt         time.Time `json:"updated_at,omitempty"`
	LastCheckAt       time.Time `json:"last_check_at,omitempty"`
	LastReloginAt     time.Time `json:"last_relogin_at,omitempty"`
	LastReloginTarget string    `json:"last_relogin_target,omitempty"`
	LastError         string    `json:"last_error,omitempty"`
	LastErrorCode     string    `json:"last_error_code,omitempty"`
	ConsecutiveFails  int       `json:"consecutive_fails,omitempty"`
	NextRetryAfter    time.Time `json:"next_retry_after,omitempty"`
	StoppedReason     string    `json:"stopped_reason,omitempty"`
}

// AuthServiceAccountSecrets holds decrypted transient credentials in memory only.
type AuthServiceAccountSecrets struct {
	Password  string
	MFASecret string
}

type authServiceVaultFile struct {
	Version  int                                   `json:"version"`
	Accounts map[string]*AuthServiceAccountProfile `json:"accounts"`
}

// AuthServiceAccountVault persists encrypted auto-relogin account profiles under auth-dir.
type AuthServiceAccountVault struct {
	mu      sync.Mutex
	authDir string
}

// NewAuthServiceAccountVault constructs a vault rooted at authDir.
func NewAuthServiceAccountVault(authDir string) *AuthServiceAccountVault {
	return &AuthServiceAccountVault{authDir: strings.TrimSpace(authDir)}
}

func (v *AuthServiceAccountVault) vaultPath() (string, error) {
	if v == nil || strings.TrimSpace(v.authDir) == "" {
		return "", errors.New("auth directory is not configured")
	}
	return filepath.Join(v.authDir, authServiceVaultFileName), nil
}

func (v *AuthServiceAccountVault) keyPath() (string, error) {
	if v == nil || strings.TrimSpace(v.authDir) == "" {
		return "", errors.New("auth directory is not configured")
	}
	return filepath.Join(v.authDir, authServiceVaultKeyName), nil
}

func (v *AuthServiceAccountVault) loadOrCreateKeyLocked() ([]byte, error) {
	if envKey := strings.TrimSpace(os.Getenv(authServiceVaultKeyEnv)); envKey != "" {
		sum := sha256.Sum256([]byte(envKey))
		return sum[:], nil
	}
	kp, errPath := v.keyPath()
	if errPath != nil {
		return nil, errPath
	}
	if raw, errRead := os.ReadFile(kp); errRead == nil {
		trimmed := strings.TrimSpace(string(raw))
		if decoded, errDec := base64.RawURLEncoding.DecodeString(trimmed); errDec == nil && len(decoded) == 32 {
			return decoded, nil
		}
		if len(trimmed) > 0 {
			sum := sha256.Sum256([]byte(trimmed))
			return sum[:], nil
		}
	}
	if errMkdir := os.MkdirAll(v.authDir, 0o700); errMkdir != nil {
		return nil, fmt.Errorf("create vault directory: %w", errMkdir)
	}
	key := make([]byte, 32)
	if _, errRand := io.ReadFull(rand.Reader, key); errRand != nil {
		return nil, fmt.Errorf("generate vault key: %w", errRand)
	}
	encoded := base64.RawURLEncoding.EncodeToString(key) + "\n"
	if errWrite := writeFileAtomic0600(kp, []byte(encoded)); errWrite != nil {
		return nil, fmt.Errorf("persist vault key: %w", errWrite)
	}
	return key, nil
}

func encryptVaultSecret(key []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, errCipher := aes.NewCipher(key)
	if errCipher != nil {
		return "", errCipher
	}
	gcm, errGCM := cipher.NewGCM(block)
	if errGCM != nil {
		return "", errGCM
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, errRand := io.ReadFull(rand.Reader, nonce); errRand != nil {
		return "", errRand
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func decryptVaultSecret(key []byte, ciphertext string) (string, error) {
	ciphertext = strings.TrimSpace(ciphertext)
	if ciphertext == "" {
		return "", nil
	}
	payload := strings.TrimPrefix(ciphertext, "v1:")
	raw, errDec := base64.RawURLEncoding.DecodeString(payload)
	if errDec != nil {
		return "", fmt.Errorf("decode vault secret: %w", errDec)
	}
	block, errCipher := aes.NewCipher(key)
	if errCipher != nil {
		return "", errCipher
	}
	gcm, errGCM := cipher.NewGCM(block)
	if errGCM != nil {
		return "", errGCM
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("vault secret truncated")
	}
	plain, errOpen := gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if errOpen != nil {
		return "", fmt.Errorf("decrypt vault secret: %w", errOpen)
	}
	return string(plain), nil
}

func writeFileAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	if errMkdir := os.MkdirAll(dir, 0o700); errMkdir != nil {
		return errMkdir
	}
	tmp, errTmp := os.CreateTemp(dir, ".codex-vault-*")
	if errTmp != nil {
		return errTmp
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	_ = tmp.Chmod(0o600)
	if _, errWrite := tmp.Write(data); errWrite != nil {
		_ = tmp.Close()
		return errWrite
	}
	if errClose := tmp.Close(); errClose != nil {
		return errClose
	}
	if errRename := os.Rename(tmpName, path); errRename != nil {
		return errRename
	}
	cleanup = false
	return nil
}

func (v *AuthServiceAccountVault) loadLocked() (*authServiceVaultFile, error) {
	vp, errPath := v.vaultPath()
	if errPath != nil {
		return nil, errPath
	}
	raw, errRead := os.ReadFile(vp)
	if errRead != nil {
		if os.IsNotExist(errRead) {
			return &authServiceVaultFile{Version: 1, Accounts: make(map[string]*AuthServiceAccountProfile)}, nil
		}
		return nil, fmt.Errorf("read auth-service vault: %w", errRead)
	}
	var doc authServiceVaultFile
	if len(strings.TrimSpace(string(raw))) > 0 {
		if errUnmarshal := json.Unmarshal(raw, &doc); errUnmarshal != nil {
			return nil, fmt.Errorf("parse auth-service vault: %w", errUnmarshal)
		}
	}
	if doc.Accounts == nil {
		doc.Accounts = make(map[string]*AuthServiceAccountProfile)
	}
	if doc.Version == 0 {
		doc.Version = 1
	}
	return &doc, nil
}

func (v *AuthServiceAccountVault) saveLocked(doc *authServiceVaultFile) error {
	vp, errPath := v.vaultPath()
	if errPath != nil {
		return errPath
	}
	if doc.Version == 0 {
		doc.Version = 1
	}
	if doc.Accounts == nil {
		doc.Accounts = make(map[string]*AuthServiceAccountProfile)
	}
	data, errMarshal := json.MarshalIndent(doc, "", "  ")
	if errMarshal != nil {
		return fmt.Errorf("marshal auth-service vault: %w", errMarshal)
	}
	return writeFileAtomic0600(vp, append(data, '\n'))
}

func cloneProfile(p *AuthServiceAccountProfile) *AuthServiceAccountProfile {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

// List returns cloned profiles sorted by AuthID.
func (v *AuthServiceAccountVault) List() ([]*AuthServiceAccountProfile, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	doc, errLoad := v.loadLocked()
	if errLoad != nil {
		return nil, errLoad
	}
	out := make([]*AuthServiceAccountProfile, 0, len(doc.Accounts))
	for _, p := range doc.Accounts {
		if p != nil {
			out = append(out, cloneProfile(p))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].AuthID < out[j].AuthID
	})
	return out, nil
}

func (v *AuthServiceAccountVault) decryptProfileLocked(p *AuthServiceAccountProfile, includeSecrets bool) (*AuthServiceAccountProfile, *AuthServiceAccountSecrets, error) {
	if p == nil {
		return nil, nil, nil
	}
	if !includeSecrets {
		return cloneProfile(p), nil, nil
	}
	key, errKey := v.loadOrCreateKeyLocked()
	if errKey != nil {
		return nil, nil, errKey
	}
	pwd, errPwd := decryptVaultSecret(key, p.PasswordEnc)
	if errPwd != nil {
		return nil, nil, errPwd
	}
	mfa, errMFA := decryptVaultSecret(key, p.MFASecretEnc)
	if errMFA != nil {
		return nil, nil, errMFA
	}
	return cloneProfile(p), &AuthServiceAccountSecrets{Password: pwd, MFASecret: mfa}, nil
}

// Get returns a cloned profile and optionally its decrypted secrets.
func (v *AuthServiceAccountVault) Get(authID string, includeSecrets bool) (*AuthServiceAccountProfile, *AuthServiceAccountSecrets, error) {
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return nil, nil, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	doc, errLoad := v.loadLocked()
	if errLoad != nil {
		return nil, nil, errLoad
	}
	return v.decryptProfileLocked(doc.Accounts[authID], includeSecrets)
}

func pickMostRecentProfile(candidates []*AuthServiceAccountProfile) *AuthServiceAccountProfile {
	if len(candidates) == 0 {
		return nil
	}
	best := candidates[0]
	for _, c := range candidates[1:] {
		if c == nil {
			continue
		}
		if best == nil {
			best = c
			continue
		}
		if (c.PasswordEnc != "") != (best.PasswordEnc != "") {
			if c.PasswordEnc != "" {
				best = c
			}
			continue
		}
		if c.UpdatedAt.After(best.UpdatedAt) {
			best = c
		} else if c.UpdatedAt.Equal(best.UpdatedAt) && c.AuthID < best.AuthID {
			best = c
		}
	}
	return best
}

// FindMatch resolves a managed profile by exact authID first, then case-insensitive
// authID/basename, then (email + accountID), and finally by email.
func (v *AuthServiceAccountVault) FindMatch(authID, email, accountID string, includeSecrets bool) (*AuthServiceAccountProfile, *AuthServiceAccountSecrets, error) {
	authID = strings.TrimSpace(authID)
	email = strings.TrimSpace(email)
	accountID = strings.TrimSpace(accountID)
	if authID == "" && email == "" {
		return nil, nil, nil
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	doc, errLoad := v.loadLocked()
	if errLoad != nil {
		return nil, nil, errLoad
	}
	if len(doc.Accounts) == 0 {
		return nil, nil, nil
	}

	// 1. Exact auth_id match.
	if authID != "" {
		if p := doc.Accounts[authID]; p != nil {
			return v.decryptProfileLocked(p, includeSecrets)
		}
	}

	// 2. Case-insensitive auth_id or basename match (handles subdir paths and Windows filename casing).
	if authID != "" {
		authBase := filepath.Base(authID)
		var idMatches []*AuthServiceAccountProfile
		for k, p := range doc.Accounts {
			if p == nil {
				continue
			}
			if strings.EqualFold(k, authID) || strings.EqualFold(filepath.Base(k), authBase) {
				idMatches = append(idMatches, p)
			}
		}
		if len(idMatches) == 1 {
			return v.decryptProfileLocked(idMatches[0], includeSecrets)
		}
	}

	// 3. Case-insensitive email + exact account_id match.
	if email != "" && accountID != "" {
		var exactAcctMatches []*AuthServiceAccountProfile
		for _, p := range doc.Accounts {
			if p == nil {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(p.Email), email) && strings.TrimSpace(p.AccountID) == accountID {
				exactAcctMatches = append(exactAcctMatches, p)
			}
		}
		if best := pickMostRecentProfile(exactAcctMatches); best != nil {
			return v.decryptProfileLocked(best, includeSecrets)
		}
	}

	// 4. Case-insensitive email match (OpenAI password & MFA belong to the email login).
	if email != "" {
		var emailMatches []*AuthServiceAccountProfile
		for _, p := range doc.Accounts {
			if p == nil {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(p.Email), email) {
				emailMatches = append(emailMatches, p)
			}
		}
		if best := pickMostRecentProfile(emailMatches); best != nil {
			return v.decryptProfileLocked(best, includeSecrets)
		}
	}

	return nil, nil, nil
}

// AuthServiceAccountUpsert describes an upsert operation into the vault.
type AuthServiceAccountUpsert struct {
	AuthID          string
	Email           string
	Password        *string // nil preserves existing
	MFASecret       *string // nil preserves existing; pointer to "" clears
	AccountID       *string
	WorkspacePolicy *string
	AgentName       *string
	ProxyURL        *string
	MaintainCodex   *bool
	MaintainSIWC    *bool
	Enabled         *bool
	ResetFailure    bool
}

// Upsert creates or updates a managed profile, encrypting any provided secrets at rest.
func (v *AuthServiceAccountVault) Upsert(in AuthServiceAccountUpsert) (*AuthServiceAccountProfile, error) {
	authID := strings.TrimSpace(in.AuthID)
	if authID == "" {
		return nil, errors.New("auth_id is required")
	}
	v.mu.Lock()
	defer v.mu.Unlock()

	doc, errLoad := v.loadLocked()
	if errLoad != nil {
		return nil, errLoad
	}
	key, errKey := v.loadOrCreateKeyLocked()
	if errKey != nil {
		return nil, errKey
	}

	existing := doc.Accounts[authID]
	var next AuthServiceAccountProfile
	if existing != nil {
		next = *existing
	} else {
		next = AuthServiceAccountProfile{
			AuthID:        authID,
			MaintainCodex: true,
			Enabled:       true,
		}
	}

	if email := strings.TrimSpace(in.Email); email != "" {
		next.Email = email
	}
	if in.Password != nil && *in.Password != "" {
		enc, errEnc := encryptVaultSecret(key, *in.Password)
		if errEnc != nil {
			return nil, fmt.Errorf("encrypt password: %w", errEnc)
		}
		next.PasswordEnc = enc
		in.ResetFailure = true
	}
	if in.MFASecret != nil {
		if strings.TrimSpace(*in.MFASecret) == "" {
			next.MFASecretEnc = ""
		} else {
			norm, errMFA := NormalizeAuthServiceMFASecret(*in.MFASecret)
			if errMFA != nil {
				return nil, errMFA
			}
			enc, errEnc := encryptVaultSecret(key, *norm)
			if errEnc != nil {
				return nil, fmt.Errorf("encrypt mfa_secret: %w", errEnc)
			}
			next.MFASecretEnc = enc
		}
		in.ResetFailure = true
	}
	if in.AccountID != nil {
		next.AccountID = strings.TrimSpace(*in.AccountID)
	}
	if in.WorkspacePolicy != nil {
		policy, errPol := NormalizeAuthServiceWorkspacePolicy(*in.WorkspacePolicy)
		if errPol != nil {
			return nil, errPol
		}
		next.WorkspacePolicy = policy
	}
	if in.AgentName != nil {
		agentName, errAgent := ValidateAuthServiceAgentName(*in.AgentName)
		if errAgent != nil {
			return nil, errAgent
		}
		next.AgentName = agentName
	}
	if in.ProxyURL != nil {
		next.ProxyURL = strings.TrimSpace(*in.ProxyURL)
	}
	if in.MaintainCodex != nil {
		next.MaintainCodex = *in.MaintainCodex
	}
	if in.MaintainSIWC != nil {
		next.MaintainSIWC = *in.MaintainSIWC
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
		if *in.Enabled {
			in.ResetFailure = true
		}
	}
	if in.ResetFailure {
		next.StoppedReason = ""
		next.LastError = ""
		next.LastErrorCode = ""
		next.ConsecutiveFails = 0
		next.NextRetryAfter = time.Time{}
	}
	if next.PasswordEnc == "" {
		return nil, errors.New("password is required to register an auto-relogin profile")
	}
	if strings.TrimSpace(next.Email) == "" {
		return nil, errors.New("email is required to register an auto-relogin profile")
	}
	next.UpdatedAt = time.Now().UTC()

	doc.Accounts[authID] = &next
	if errSave := v.saveLocked(doc); errSave != nil {
		return nil, errSave
	}
	return cloneProfile(&next), nil
}

// UpdateStatus mutates non-secret maintenance telemetry on an existing profile.
func (v *AuthServiceAccountVault) UpdateStatus(authID string, mutate func(p *AuthServiceAccountProfile)) error {
	authID = strings.TrimSpace(authID)
	if authID == "" || mutate == nil {
		return nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	doc, errLoad := v.loadLocked()
	if errLoad != nil {
		return errLoad
	}
	p := doc.Accounts[authID]
	if p == nil {
		return nil
	}
	mutate(p)
	return v.saveLocked(doc)
}

// Delete removes a managed profile from the vault.
func (v *AuthServiceAccountVault) Delete(authID string) (bool, error) {
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return false, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	doc, errLoad := v.loadLocked()
	if errLoad != nil {
		return false, errLoad
	}
	if _, exists := doc.Accounts[authID]; !exists {
		return false, nil
	}
	delete(doc.Accounts, authID)
	if errSave := v.saveLocked(doc); errSave != nil {
		return false, errSave
	}
	return true, nil
}
