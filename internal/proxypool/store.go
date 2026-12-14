package proxypool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/MoeForge/moego/json"
	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
)

const fileStoreSchemaVersion = 1

type fileStoreEnvelope struct {
	Version int           `json:"version"`
	Proxies []ProxyRecord `json:"proxies"`
}

// FileStore persists proxy pool records atomically to a JSON file on disk.
type FileStore struct {
	mu   sync.Mutex
	path string
}

// NewFileStore creates a FileStore backed by the given JSON file path.
func NewFileStore(path string) *FileStore {
	return &FileStore{
		path: strings.TrimSpace(path),
	}
}

// Path returns the configured backing file path.
func (s *FileStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Load reads persisted proxy records from disk. Missing files return an empty slice.
func (s *FileStore) Load(_ context.Context) ([]ProxyRecord, error) {
	if s == nil || s.path == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, errRead := os.ReadFile(s.path)
	if errRead != nil {
		if errors.Is(errRead, os.ErrNotExist) {
			return []ProxyRecord{}, nil
		}
		return nil, fmt.Errorf("read proxy pool file: %w", errRead)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []ProxyRecord{}, nil
	}

	var env fileStoreEnvelope
	if errUnmarshal := json.Unmarshal(raw, &env); errUnmarshal != nil {
		return nil, fmt.Errorf("parse proxy pool file: %w", errUnmarshal)
	}

	out := make([]ProxyRecord, 0, len(env.Proxies))
	for i := range env.Proxies {
		rec := env.Proxies[i].Clone()
		if strings.TrimSpace(rec.ID) == "" {
			rec.ID = uuid.NewString()
		}
		if strings.TrimSpace(rec.Status) == "" {
			rec.Status = StatusActive
		}
		if strings.TrimSpace(rec.FallbackMode) == "" {
			rec.FallbackMode = FallbackModeNone
		}
		if rec.ExpiryWarnDays < 0 {
			rec.ExpiryWarnDays = DefaultExpiryWarnDays
		}
		out = append(out, rec)
	}
	return out, nil
}

// Save atomically writes proxy records to disk with 0600 permissions.
func (s *FileStore) Save(_ context.Context, records []ProxyRecord) error {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	dir := filepath.Dir(s.path)
	if errMkdir := os.MkdirAll(dir, 0o700); errMkdir != nil {
		return fmt.Errorf("create proxy pool directory: %w", errMkdir)
	}

	copied := make([]ProxyRecord, len(records))
	for i := range records {
		copied[i] = records[i].Clone()
	}
	payload, errMarshal := json.MarshalIndent(fileStoreEnvelope{
		Version: fileStoreSchemaVersion,
		Proxies: copied,
	}, "", "  ")
	if errMarshal != nil {
		return fmt.Errorf("encode proxy pool file: %w", errMarshal)
	}
	payload = append(payload, '\n')

	tmpFile, errTemp := os.CreateTemp(dir, ".proxies-*.tmp")
	if errTemp != nil {
		return fmt.Errorf("create temp proxy pool file: %w", errTemp)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			if errRemove := os.Remove(tmpPath); errRemove != nil && !errors.Is(errRemove, os.ErrNotExist) {
				log.WithError(errRemove).Debug("proxypool: failed to remove temp file")
			}
		}
	}()

	if errChmod := tmpFile.Chmod(0o600); errChmod != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp proxy pool file: %w", errChmod)
	}
	if _, errWrite := tmpFile.Write(payload); errWrite != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp proxy pool file: %w", errWrite)
	}
	if errSync := tmpFile.Sync(); errSync != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp proxy pool file: %w", errSync)
	}
	if errClose := tmpFile.Close(); errClose != nil {
		return fmt.Errorf("close temp proxy pool file: %w", errClose)
	}

	if errRename := os.Rename(tmpPath, s.path); errRename != nil {
		// Fallback for single-file bind mounts or Windows cross-handle replace issues.
		if errDirect := os.WriteFile(s.path, payload, 0o600); errDirect != nil {
			return fmt.Errorf("persist proxy pool file: %w (rename: %v)", errDirect, errRename)
		}
		return nil
	}
	cleanupTmp = false
	return nil
}
