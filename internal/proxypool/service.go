package proxypool

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/proxyutil"
	"golang.org/x/sync/semaphore"
)

const (
	batchTestConcurrency = 5
	batchTestMaxDeadline = 30 * time.Second
)

// ServiceOption customizes a Service instance.
type ServiceOption func(*Service)

// WithProber overrides the connectivity prober (used in unit tests).
func WithProber(prober Prober) ServiceOption {
	return func(s *Service) {
		if prober != nil {
			s.prober = prober
		}
	}
}

// WithNowFunc overrides the wall clock (used in deterministic unit tests).
func WithNowFunc(fn func() time.Time) ServiceOption {
	return func(s *Service) {
		if fn != nil {
			s.nowFunc = fn
		}
	}
}

// Service manages the in-memory proxy catalog synchronized with its backing Store.
type Service struct {
	mu      sync.RWMutex
	store   Store
	prober  Prober
	nowFunc func() time.Time
	loaded  bool
	records []ProxyRecord
}

// NewService creates a new proxy pool service backed by store.
func NewService(store Store, opts ...ServiceOption) *Service {
	svc := &Service{
		store:   store,
		prober:  NewDefaultProber(),
		nowFunc: time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// Now returns the current UTC time from the service clock.
func (s *Service) Now() time.Time {
	if s == nil || s.nowFunc == nil {
		return time.Now().UTC()
	}
	return s.nowFunc().UTC()
}

func (s *Service) ensureLoaded(ctx context.Context) error {
	s.mu.RLock()
	if s.loaded {
		s.mu.RUnlock()
		return nil
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureLoadedLocked(ctx)
}

func (s *Service) ensureLoadedLocked(ctx context.Context) error {
	if s.loaded {
		return nil
	}
	if s.store == nil {
		s.records = []ProxyRecord{}
		s.loaded = true
		return nil
	}
	loaded, errLoad := s.store.Load(ctx)
	if errLoad != nil {
		return errLoad
	}
	s.records = loaded
	s.loaded = true
	return nil
}

func (s *Service) saveLocked(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	return s.store.Save(ctx, s.records)
}

// List returns paginated, filtered, and sorted proxy records.
func (s *Service) List(ctx context.Context, filter ListFilter) ([]ProxyRecord, int, error) {
	if errLoad := s.ensureLoaded(ctx); errLoad != nil {
		return nil, 0, errLoad
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}

	s.mu.RLock()
	filtered := filterRecords(s.records, filter.Protocol, filter.Status, filter.Search)
	s.mu.RUnlock()

	sortRecords(filtered, filter.SortBy, filter.SortOrder)
	total := len(filtered)
	start := (page - 1) * pageSize
	if start >= total {
		return []ProxyRecord{}, total, nil
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return filtered[start:end], total, nil
}

// ListAll returns all proxy records matching the filter without pagination.
func (s *Service) ListAll(ctx context.Context, filter ListFilter) ([]ProxyRecord, error) {
	if errLoad := s.ensureLoaded(ctx); errLoad != nil {
		return nil, errLoad
	}
	s.mu.RLock()
	filtered := filterRecords(s.records, filter.Protocol, filter.Status, filter.Search)
	s.mu.RUnlock()
	sortRecords(filtered, filter.SortBy, filter.SortOrder)
	return filtered, nil
}

// ListOptions returns lightweight records sorted stably by Name ASC, ID ASC for dropdown selectors.
func (s *Service) ListOptions(ctx context.Context, filter OptionsFilter) ([]ProxyRecord, error) {
	if errLoad := s.ensureLoaded(ctx); errLoad != nil {
		return nil, errLoad
	}
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status == "" {
		status = StatusActive
	}
	if status == "all" {
		status = ""
	}

	s.mu.RLock()
	filtered := filterRecords(s.records, "", status, filter.Search)
	s.mu.RUnlock()

	sort.Slice(filtered, func(i, j int) bool {
		ni := strings.ToLower(filtered[i].Name)
		nj := strings.ToLower(filtered[j].Name)
		if ni != nj {
			return ni < nj
		}
		return filtered[i].ID < filtered[j].ID
	})
	return filtered, nil
}

// Get returns a copy of the proxy record identified by id.
func (s *Service) Get(ctx context.Context, id string) (ProxyRecord, error) {
	if errLoad := s.ensureLoaded(ctx); errLoad != nil {
		return ProxyRecord{}, errLoad
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ProxyRecord{}, ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.records {
		if s.records[i].ID == id {
			return s.records[i].Clone(), nil
		}
	}
	return ProxyRecord{}, ErrNotFound
}

// ResolveActiveProxyURL resolves an active proxy ID to its record and concrete URL.
func (s *Service) ResolveActiveProxyURL(ctx context.Context, id string) (ProxyRecord, string, error) {
	rec, errGet := s.Get(ctx, id)
	if errGet != nil {
		return ProxyRecord{}, "", errGet
	}
	if rec.Status != StatusActive {
		return ProxyRecord{}, "", ErrProxyInactive
	}
	return rec, rec.URL(), nil
}

// Create validates, deduplicates, and persists a new proxy record.
func (s *Service) Create(ctx context.Context, input CreateInput) (ProxyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if errLoad := s.ensureLoadedLocked(ctx); errLoad != nil {
		return ProxyRecord{}, errLoad
	}

	rec, errBuild := s.buildNewRecordLocked(input)
	if errBuild != nil {
		return ProxyRecord{}, errBuild
	}
	if s.findByCanonicalKeyLocked(rec.CanonicalKey()) >= 0 {
		return ProxyRecord{}, ErrDuplicateProxy
	}
	if errBackup := s.validateBackupRefLocked(rec.ID, rec.FallbackMode, rec.BackupProxyID); errBackup != nil {
		return ProxyRecord{}, errBackup
	}

	s.records = append(s.records, rec)
	if errSave := s.saveLocked(ctx); errSave != nil {
		s.records = s.records[:len(s.records)-1]
		return ProxyRecord{}, errSave
	}
	return rec.Clone(), nil
}

// Update modifies an existing proxy record with tri-state semantics for optional fields.
func (s *Service) Update(ctx context.Context, id string, input UpdateInput) (ProxyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if errLoad := s.ensureLoadedLocked(ctx); errLoad != nil {
		return ProxyRecord{}, errLoad
	}

	idx := s.findIndexByIDLocked(strings.TrimSpace(id))
	if idx < 0 {
		return ProxyRecord{}, ErrNotFound
	}

	prev := s.records[idx].Clone()
	next := prev.Clone()

	if input.Name != nil {
		next.Name = strings.TrimSpace(*input.Name)
	}
	if input.Protocol != nil {
		next.Protocol = strings.ToLower(strings.TrimSpace(*input.Protocol))
	}
	if input.Host != nil {
		next.Host = strings.TrimSpace(*input.Host)
	}
	if input.Port != nil {
		next.Port = *input.Port
	}
	if input.Username != nil {
		next.Username = strings.TrimSpace(*input.Username)
	}
	if input.Password != nil {
		next.Password = strings.TrimSpace(*input.Password)
	}
	if input.Status != nil {
		next.Status = strings.ToLower(strings.TrimSpace(*input.Status))
	}
	if input.ExpiresAt.Set {
		if input.ExpiresAt.Value == nil || *input.ExpiresAt.Value <= 0 {
			next.ExpiresAt = nil
		} else {
			v := *input.ExpiresAt.Value
			next.ExpiresAt = &v
		}
	}
	if input.ExpiryWarnDays != nil {
		next.ExpiryWarnDays = *input.ExpiryWarnDays
	}
	if input.FallbackMode != nil {
		next.FallbackMode = strings.ToLower(strings.TrimSpace(*input.FallbackMode))
	}
	if input.BackupProxyID.Set {
		if input.BackupProxyID.Value == nil || strings.TrimSpace(*input.BackupProxyID.Value) == "" {
			next.BackupProxyID = nil
		} else {
			v := strings.TrimSpace(*input.BackupProxyID.Value)
			next.BackupProxyID = &v
		}
	}
	if next.FallbackMode != FallbackModeProxy {
		next.BackupProxyID = nil
	}

	if errValidate := validateRecordFields(&next); errValidate != nil {
		return ProxyRecord{}, errValidate
	}

	nextKey := next.CanonicalKey()
	if dupIdx := s.findByCanonicalKeyLocked(nextKey); dupIdx >= 0 && dupIdx != idx {
		return ProxyRecord{}, ErrDuplicateProxy
	}
	if errBackup := s.validateBackupRefLocked(next.ID, next.FallbackMode, next.BackupProxyID); errBackup != nil {
		return ProxyRecord{}, errBackup
	}

	// Clear stale probe telemetry whenever endpoint or credentials change.
	if nextKey != prev.CanonicalKey() {
		next.LastTest = nil
	}
	next.UpdatedAt = s.Now().Unix()

	s.records[idx] = next
	if errSave := s.saveLocked(ctx); errSave != nil {
		s.records[idx] = prev
		return ProxyRecord{}, errSave
	}
	return next.Clone(), nil
}

// Delete removes the proxy record identified by id and clears dangling backup references.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if errLoad := s.ensureLoadedLocked(ctx); errLoad != nil {
		return errLoad
	}

	id = strings.TrimSpace(id)
	idx := s.findIndexByIDLocked(id)
	if idx < 0 {
		return ErrNotFound
	}

	prevRecords := cloneRecords(s.records)
	s.records = append(s.records[:idx], s.records[idx+1:]...)
	s.clearBackupReferencesLocked(map[string]struct{}{id: {}})
	if errSave := s.saveLocked(ctx); errSave != nil {
		s.records = prevRecords
		return errSave
	}
	return nil
}

// BatchDelete removes all matching IDs in a single atomic save.
func (s *Service) BatchDelete(ctx context.Context, ids []string) (int, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if errLoad := s.ensureLoadedLocked(ctx); errLoad != nil {
		return 0, nil, errLoad
	}

	targetSet := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			targetSet[trimmed] = struct{}{}
		}
	}
	if len(targetSet) == 0 {
		return 0, nil, fmt.Errorf("%w: ids is required", ErrInvalidInput)
	}

	prevRecords := cloneRecords(s.records)
	kept := make([]ProxyRecord, 0, len(s.records))
	deletedSet := make(map[string]struct{}, len(targetSet))
	for i := range s.records {
		if _, match := targetSet[s.records[i].ID]; match {
			deletedSet[s.records[i].ID] = struct{}{}
			continue
		}
		kept = append(kept, s.records[i])
	}

	notFound := make([]string, 0)
	for id := range targetSet {
		if _, deleted := deletedSet[id]; !deleted {
			notFound = append(notFound, id)
		}
	}
	sort.Strings(notFound)

	if len(deletedSet) == 0 {
		return 0, notFound, nil
	}

	s.records = kept
	s.clearBackupReferencesLocked(deletedSet)
	if errSave := s.saveLocked(ctx); errSave != nil {
		s.records = prevRecords
		return 0, nil, errSave
	}
	return len(deletedSet), notFound, nil
}

// BatchCreate inserts multiple proxies, skipping duplicates and recording per-item validation errors.
func (s *Service) BatchCreate(ctx context.Context, inputs []CreateInput) (BatchCreateResult, error) {
	if len(inputs) == 0 {
		return BatchCreateResult{}, fmt.Errorf("%w: proxies list is empty", ErrInvalidInput)
	}
	if len(inputs) > MaxBatchImportItems {
		return BatchCreateResult{}, fmt.Errorf("%w: batch limit is %d items", ErrInvalidInput, MaxBatchImportItems)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if errLoad := s.ensureLoadedLocked(ctx); errLoad != nil {
		return BatchCreateResult{}, errLoad
	}

	prevRecords := cloneRecords(s.records)
	keySet := make(map[string]struct{}, len(s.records)+len(inputs))
	for i := range s.records {
		keySet[s.records[i].CanonicalKey()] = struct{}{}
	}

	result := BatchCreateResult{}
	for idx, input := range inputs {
		rec, errBuild := s.buildNewRecordLocked(input)
		if errBuild != nil {
			result.Failed++
			result.Errors = append(result.Errors, BatchCreateError{
				Index:   idx,
				Input:   fmt.Sprintf("%s:%d", strings.TrimSpace(input.Host), input.Port),
				Message: errBuild.Error(),
			})
			continue
		}
		key := rec.CanonicalKey()
		if _, exists := keySet[key]; exists {
			result.Skipped++
			continue
		}
		keySet[key] = struct{}{}
		s.records = append(s.records, rec)
		result.Items = append(result.Items, rec.Clone())
		result.Created++
	}

	if result.Created > 0 {
		if errSave := s.saveLocked(ctx); errSave != nil {
			s.records = prevRecords
			return BatchCreateResult{}, errSave
		}
	}
	return result, nil
}

// Test probes one proxy and stores the resulting telemetry if the proxy's endpoint did not change mid-flight.
func (s *Service) Test(ctx context.Context, id string) (ProbeResult, error) {
	rec, errGet := s.Get(ctx, id)
	if errGet != nil {
		return ProbeResult{}, errGet
	}
	expectedKey := rec.CanonicalKey()
	probeRes := s.prober.Probe(ctx, rec.URL())

	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.findIndexByIDLocked(rec.ID)
	if idx >= 0 && s.records[idx].CanonicalKey() == expectedKey {
		cp := probeRes
		s.records[idx].LastTest = &cp
		if errSave := s.saveLocked(ctx); errSave != nil {
			return probeRes, errSave
		}
	}
	return probeRes, nil
}

// BatchTest probes up to MaxBatchTestItems proxies concurrently (max 5 in flight) with a bounded deadline.
func (s *Service) BatchTest(ctx context.Context, ids []string) ([]BatchTestItemResult, error) {
	if errLoad := s.ensureLoaded(ctx); errLoad != nil {
		return nil, errLoad
	}

	uniqueIDs := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(uniqueIDs) == 0 {
		return nil, fmt.Errorf("%w: ids is required", ErrInvalidInput)
	}
	if len(uniqueIDs) > MaxBatchTestItems {
		return nil, fmt.Errorf("%w: maximum %d proxies per batch test", ErrInvalidInput, MaxBatchTestItems)
	}

	type probeJob struct {
		id          string
		url         string
		expectedKey string
	}

	s.mu.RLock()
	jobs := make([]probeJob, 0, len(uniqueIDs))
	for _, id := range uniqueIDs {
		idx := s.findIndexByIDLocked(id)
		if idx < 0 {
			continue
		}
		rec := s.records[idx]
		jobs = append(jobs, probeJob{
			id:          rec.ID,
			url:         rec.URL(),
			expectedKey: rec.CanonicalKey(),
		})
	}
	s.mu.RUnlock()

	if len(jobs) == 0 {
		return []BatchTestItemResult{}, nil
	}

	batchCtx, cancel := context.WithTimeout(ctx, batchTestMaxDeadline)
	defer cancel()

	sem := semaphore.NewWeighted(batchTestConcurrency)
	results := make([]BatchTestItemResult, len(jobs))
	var wg sync.WaitGroup
	for i, job := range jobs {
		if errAcq := sem.Acquire(batchCtx, 1); errAcq != nil {
			results[i] = BatchTestItemResult{
				ID: job.id,
				Result: ProbeResult{
					Success:  false,
					Error:    "batch test deadline exceeded",
					TestedAt: s.Now().Unix(),
				},
			}
			continue
		}
		wg.Add(1)
		go func(idx int, j probeJob) {
			defer wg.Done()
			defer sem.Release(1)
			res := s.prober.Probe(batchCtx, j.url)
			results[idx] = BatchTestItemResult{
				ID:     j.id,
				Result: res,
			}
		}(i, job)
	}
	wg.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i, job := range jobs {
		idx := s.findIndexByIDLocked(job.id)
		if idx >= 0 && s.records[idx].CanonicalKey() == job.expectedKey {
			cp := results[i].Result
			s.records[idx].LastTest = &cp
			changed = true
		}
	}
	if changed {
		if errSave := s.saveLocked(ctx); errSave != nil {
			return results, errSave
		}
	}
	return results, nil
}

// ImportSub2API imports proxies from a Sub2API migration JSON payload with two-pass backup resolution.
func (s *Service) ImportSub2API(ctx context.Context, payload Sub2APIExportPayload) (ImportResult, error) {
	if len(payload.Proxies) == 0 {
		return ImportResult{}, fmt.Errorf("%w: proxies list is empty", ErrInvalidInput)
	}
	if len(payload.Proxies) > MaxBatchImportItems {
		return ImportResult{}, fmt.Errorf("%w: maximum %d proxies per import", ErrInvalidInput, MaxBatchImportItems)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if errLoad := s.ensureLoadedLocked(ctx); errLoad != nil {
		return ImportResult{}, errLoad
	}

	prevRecords := cloneRecords(s.records)
	keyToIdx := make(map[string]int, len(s.records)+len(payload.Proxies))
	nameToID := make(map[string]string, len(s.records)+len(payload.Proxies))
	for i := range s.records {
		keyToIdx[s.records[i].CanonicalKey()] = i
		if s.records[i].Name != "" {
			nameToID[s.records[i].Name] = s.records[i].ID
		}
	}

	type pendingBackup struct {
		recordIdx       int
		backupProxyName string
	}
	pendingBackups := make([]pendingBackup, 0)
	result := ImportResult{}
	modified := false
	nowUnix := s.Now().Unix()

	for i, item := range payload.Proxies {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = strings.TrimSpace(item.Host)
		}
		status := strings.ToLower(strings.TrimSpace(item.Status))
		if status == "" {
			status = StatusActive
		}
		fallbackMode := strings.ToLower(strings.TrimSpace(item.FallbackMode))
		if fallbackMode == "" {
			fallbackMode = FallbackModeNone
		}
		warnDays := DefaultExpiryWarnDays
		if item.ExpiryWarnDays != nil {
			warnDays = *item.ExpiryWarnDays
		}

		candidate := ProxyRecord{
			Name:           name,
			Protocol:       strings.ToLower(strings.TrimSpace(item.Protocol)),
			Host:           strings.TrimSpace(item.Host),
			Port:           item.Port,
			Username:       strings.TrimSpace(item.Username),
			Password:       strings.TrimSpace(item.Password),
			Status:         status,
			ExpiresAt:      cloneInt64Ptr(item.ExpiresAt),
			ExpiryWarnDays: warnDays,
			FallbackMode:   fallbackMode,
		}
		if errValidate := validateRecordFields(&candidate); errValidate != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportError{
				Index:    i,
				Name:     item.Name,
				ProxyKey: MaskProxyURL(BuildProxyURL(item.Protocol, item.Host, item.Port, item.Username, item.Password)),
				Message:  errValidate.Error(),
			})
			continue
		}

		canonKey := candidate.CanonicalKey()
		if existingIdx, exists := keyToIdx[canonKey]; exists {
			result.Reused++
			// Sync operational metadata on reused entries without dropping existing ID or test cache.
			existing := &s.records[existingIdx]
			changed := false
			if existing.Status != candidate.Status {
				existing.Status = candidate.Status
				changed = true
			}
			if !int64PtrEqual(existing.ExpiresAt, candidate.ExpiresAt) {
				existing.ExpiresAt = candidate.ExpiresAt
				changed = true
			}
			if existing.ExpiryWarnDays != candidate.ExpiryWarnDays {
				existing.ExpiryWarnDays = candidate.ExpiryWarnDays
				changed = true
			}
			if existing.FallbackMode != candidate.FallbackMode {
				existing.FallbackMode = candidate.FallbackMode
				if existing.FallbackMode != FallbackModeProxy {
					existing.BackupProxyID = nil
				}
				changed = true
			}
			if changed {
				existing.UpdatedAt = nowUnix
				modified = true
			}
			if candidate.FallbackMode == FallbackModeProxy && strings.TrimSpace(item.BackupProxyName) != "" {
				pendingBackups = append(pendingBackups, pendingBackup{
					recordIdx:       existingIdx,
					backupProxyName: strings.TrimSpace(item.BackupProxyName),
				})
			}
			continue
		}

		candidate.ID = uuid.NewString()
		candidate.CreatedAt = nowUnix
		candidate.UpdatedAt = nowUnix
		newIdx := len(s.records)
		s.records = append(s.records, candidate)
		keyToIdx[canonKey] = newIdx
		nameToID[candidate.Name] = candidate.ID
		result.Created++
		modified = true

		if candidate.FallbackMode == FallbackModeProxy && strings.TrimSpace(item.BackupProxyName) != "" {
			pendingBackups = append(pendingBackups, pendingBackup{
				recordIdx:       newIdx,
				backupProxyName: strings.TrimSpace(item.BackupProxyName),
			})
		}
	}

	// Second pass: wire backup_proxy_name -> backup_proxy_id with cycle validation.
	for _, pb := range pendingBackups {
		targetID, ok := nameToID[pb.backupProxyName]
		if !ok {
			continue
		}
		rec := &s.records[pb.recordIdx]
		if errCycle := s.validateBackupRefLocked(rec.ID, FallbackModeProxy, &targetID); errCycle == nil {
			copied := targetID
			rec.BackupProxyID = &copied
			rec.UpdatedAt = nowUnix
			modified = true
		}
	}

	if modified {
		if errSave := s.saveLocked(ctx); errSave != nil {
			s.records = prevRecords
			return ImportResult{}, errSave
		}
	}
	return result, nil
}

// ExportSub2API builds a Sub2API-compatible export payload for selected IDs or a filtered subset.
func (s *Service) ExportSub2API(ctx context.Context, ids []string, filter ListFilter) (Sub2APIExportPayload, error) {
	if errLoad := s.ensureLoaded(ctx); errLoad != nil {
		return Sub2APIExportPayload{}, errLoad
	}

	s.mu.RLock()
	idToName := make(map[string]string, len(s.records))
	for i := range s.records {
		idToName[s.records[i].ID] = s.records[i].Name
	}

	var selected []ProxyRecord
	if len(ids) > 0 {
		idSet := make(map[string]struct{}, len(ids))
		for _, raw := range ids {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				idSet[trimmed] = struct{}{}
			}
		}
		for i := range s.records {
			if _, ok := idSet[s.records[i].ID]; ok {
				selected = append(selected, s.records[i].Clone())
			}
		}
	} else {
		selected = filterRecords(s.records, filter.Protocol, filter.Status, filter.Search)
		sortRecords(selected, filter.SortBy, filter.SortOrder)
	}
	s.mu.RUnlock()

	items := make([]Sub2APIProxyItem, 0, len(selected))
	for i := range selected {
		rec := selected[i]
		warnDays := rec.ExpiryWarnDays
		backupName := ""
		if rec.BackupProxyID != nil {
			backupName = idToName[*rec.BackupProxyID]
		}
		items = append(items, Sub2APIProxyItem{
			ProxyKey:        rec.CanonicalKey(),
			Name:            rec.Name,
			Protocol:        rec.Protocol,
			Host:            rec.Host,
			Port:            rec.Port,
			Username:        rec.Username,
			Password:        rec.Password,
			Status:          rec.Status,
			ExpiresAt:       cloneInt64Ptr(rec.ExpiresAt),
			FallbackMode:    rec.FallbackMode,
			BackupProxyName: backupName,
			ExpiryWarnDays:  &warnDays,
		})
	}

	return Sub2APIExportPayload{
		ExportedAt: s.Now().Format(time.RFC3339),
		Proxies:    items,
		Accounts:   []any{},
	}, nil
}

func (s *Service) buildNewRecordLocked(input CreateInput) (ProxyRecord, error) {
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		status = StatusActive
	}
	fallbackMode := strings.ToLower(strings.TrimSpace(input.FallbackMode))
	if fallbackMode == "" {
		fallbackMode = FallbackModeNone
	}
	warnDays := DefaultExpiryWarnDays
	if input.ExpiryWarnDays != nil {
		warnDays = *input.ExpiryWarnDays
	}
	var backupID *string
	if fallbackMode == FallbackModeProxy && input.BackupProxyID != nil && strings.TrimSpace(*input.BackupProxyID) != "" {
		v := strings.TrimSpace(*input.BackupProxyID)
		backupID = &v
	}

	nowUnix := s.Now().Unix()
	rec := ProxyRecord{
		ID:             uuid.NewString(),
		Name:           strings.TrimSpace(input.Name),
		Protocol:       strings.ToLower(strings.TrimSpace(input.Protocol)),
		Host:           strings.TrimSpace(input.Host),
		Port:           input.Port,
		Username:       strings.TrimSpace(input.Username),
		Password:       strings.TrimSpace(input.Password),
		Status:         status,
		ExpiresAt:      cloneInt64Ptr(input.ExpiresAt),
		ExpiryWarnDays: warnDays,
		FallbackMode:   fallbackMode,
		BackupProxyID:  backupID,
		CreatedAt:      nowUnix,
		UpdatedAt:      nowUnix,
	}
	if errValidate := validateRecordFields(&rec); errValidate != nil {
		return ProxyRecord{}, errValidate
	}
	return rec, nil
}

func validateRecordFields(rec *ProxyRecord) error {
	if rec == nil {
		return fmt.Errorf("%w: record is nil", ErrInvalidInput)
	}
	if rec.Name == "" || utf8.RuneCountInString(rec.Name) > 100 {
		return fmt.Errorf("%w: name must be 1..100 characters", ErrInvalidInput)
	}
	if !ValidateProtocol(rec.Protocol) {
		return fmt.Errorf("%w: protocol must be http, https, socks5, or socks5h", ErrInvalidInput)
	}
	if rec.Host == "" || len(rec.Host) > 255 || strings.ContainsAny(rec.Host, " \t\r\n/@?#") {
		return fmt.Errorf("%w: invalid host", ErrInvalidInput)
	}
	if rec.Port < 1 || rec.Port > 65535 {
		return fmt.Errorf("%w: port must be between 1 and 65535", ErrInvalidInput)
	}
	if len(rec.Username) > 255 || len(rec.Password) > 255 {
		return fmt.Errorf("%w: username/password too long", ErrInvalidInput)
	}
	if !ValidateStatus(rec.Status) {
		return fmt.Errorf("%w: status must be active or inactive", ErrInvalidInput)
	}
	if !ValidateFallbackMode(rec.FallbackMode) {
		return fmt.Errorf("%w: fallback_mode must be none, proxy, or direct", ErrInvalidInput)
	}
	if rec.ExpiryWarnDays < 0 || rec.ExpiryWarnDays > 3650 {
		return fmt.Errorf("%w: expiry_warn_days must be between 0 and 3650", ErrInvalidInput)
	}
	if rec.ExpiresAt != nil && *rec.ExpiresAt <= 0 {
		rec.ExpiresAt = nil
	}

	built := rec.URL()
	setting, errParse := proxyutil.Parse(built)
	if errParse != nil || setting.Mode != proxyutil.ModeProxy {
		return fmt.Errorf("%w: unable to construct valid proxy URL", ErrInvalidInput)
	}
	if _, _, errTransport := proxyutil.BuildHTTPTransport(built); errTransport != nil {
		return fmt.Errorf("%w: unsupported proxy configuration", ErrInvalidInput)
	}
	return nil
}

func (s *Service) validateBackupRefLocked(selfID, fallbackMode string, backupID *string) error {
	if fallbackMode != FallbackModeProxy {
		return nil
	}
	if backupID == nil || strings.TrimSpace(*backupID) == "" {
		return fmt.Errorf("%w: backup_proxy_id is required when fallback_mode is proxy", ErrInvalidInput)
	}
	target := strings.TrimSpace(*backupID)
	if target == selfID {
		return ErrBackupCycle
	}
	if s.findIndexByIDLocked(target) < 0 {
		return ErrInvalidBackupRef
	}
	visited := map[string]struct{}{selfID: {}}
	curr := target
	for curr != "" {
		if _, seen := visited[curr]; seen {
			return ErrBackupCycle
		}
		visited[curr] = struct{}{}
		idx := s.findIndexByIDLocked(curr)
		if idx < 0 {
			break
		}
		if s.records[idx].FallbackMode != FallbackModeProxy || s.records[idx].BackupProxyID == nil {
			break
		}
		curr = strings.TrimSpace(*s.records[idx].BackupProxyID)
	}
	return nil
}

func (s *Service) clearBackupReferencesLocked(deletedIDs map[string]struct{}) {
	for i := range s.records {
		if s.records[i].BackupProxyID == nil {
			continue
		}
		if _, gone := deletedIDs[*s.records[i].BackupProxyID]; gone {
			s.records[i].BackupProxyID = nil
			if s.records[i].FallbackMode == FallbackModeProxy {
				s.records[i].FallbackMode = FallbackModeNone
			}
		}
	}
}

func (s *Service) findIndexByIDLocked(id string) int {
	for i := range s.records {
		if s.records[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *Service) findByCanonicalKeyLocked(key string) int {
	for i := range s.records {
		if s.records[i].CanonicalKey() == key {
			return i
		}
	}
	return -1
}

func filterRecords(records []ProxyRecord, protocol, status, search string) []ProxyRecord {
	protoFilter := strings.ToLower(strings.TrimSpace(protocol))
	statusFilter := strings.ToLower(strings.TrimSpace(status))
	q := strings.ToLower(strings.TrimSpace(search))
	if len(q) > MaxSearchLen {
		q = q[:MaxSearchLen]
	}

	out := make([]ProxyRecord, 0, len(records))
	for i := range records {
		rec := records[i]
		if protoFilter != "" && protoFilter != "all" && rec.Protocol != protoFilter {
			continue
		}
		if statusFilter != "" && statusFilter != "all" && rec.Status != statusFilter {
			continue
		}
		if q != "" && !matchesSearch(rec, q) {
			continue
		}
		out = append(out, rec.Clone())
	}
	return out
}

func matchesSearch(rec ProxyRecord, q string) bool {
	if strings.Contains(strings.ToLower(rec.Name), q) ||
		strings.Contains(strings.ToLower(rec.Host), q) ||
		strings.Contains(strconv.Itoa(rec.Port), q) ||
		strings.Contains(strings.ToLower(rec.Protocol), q) {
		return true
	}
	if rec.LastTest != nil {
		if strings.Contains(strings.ToLower(rec.LastTest.ExitIP), q) ||
			strings.Contains(strings.ToLower(rec.LastTest.Country), q) ||
			strings.Contains(strings.ToLower(rec.LastTest.CountryCode), q) ||
			strings.Contains(strings.ToLower(rec.LastTest.Region), q) ||
			strings.Contains(strings.ToLower(rec.LastTest.City), q) {
			return true
		}
	}
	return false
}

func sortRecords(records []ProxyRecord, sortBy, sortOrder string) {
	field := strings.ToLower(strings.TrimSpace(sortBy))
	if field == "" {
		field = "created_at"
	}
	desc := !strings.EqualFold(strings.TrimSpace(sortOrder), "asc")

	sort.Slice(records, func(i, j int) bool {
		a, b := records[i], records[j]
		cmp := 0
		switch field {
		case "name":
			cmp = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		case "host":
			cmp = strings.Compare(strings.ToLower(a.Host), strings.ToLower(b.Host))
		case "port":
			cmp = compareInt(a.Port, b.Port)
		case "status":
			cmp = strings.Compare(a.Status, b.Status)
		case "expires_at":
			cmp = compareInt64Ptr(a.ExpiresAt, b.ExpiresAt)
		case "latency_ms":
			cmp = compareLatency(a.LastTest, b.LastTest)
		default:
			cmp = compareInt64(a.CreatedAt, b.CreatedAt)
		}
		if cmp == 0 {
			return a.ID < b.ID
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func compareInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func compareInt64(a, b int64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func compareInt64Ptr(a, b *int64) int {
	var av, bv int64
	if a != nil {
		av = *a
	}
	if b != nil {
		bv = *b
	}
	return compareInt64(av, bv)
}

func compareLatency(a, b *ProbeResult) int {
	const unset int64 = 1 << 60
	av, bv := unset, unset
	if a != nil && a.Success && a.LatencyMs > 0 {
		av = a.LatencyMs
	}
	if b != nil && b.Success && b.LatencyMs > 0 {
		bv = b.LatencyMs
	}
	return compareInt64(av, bv)
}

func cloneRecords(records []ProxyRecord) []ProxyRecord {
	out := make([]ProxyRecord, len(records))
	for i := range records {
		out[i] = records[i].Clone()
	}
	return out
}

func cloneInt64Ptr(v *int64) *int64 {
	if v == nil || *v <= 0 {
		return nil
	}
	cp := *v
	return &cp
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
