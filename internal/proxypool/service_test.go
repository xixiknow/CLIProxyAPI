package proxypool

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type stubProber struct {
	fn func(ctx context.Context, proxyURL string) ProbeResult
}

func (p stubProber) Probe(ctx context.Context, proxyURL string) ProbeResult {
	return p.fn(ctx, proxyURL)
}

func newTestService(t *testing.T, now time.Time, prober Prober) (*Service, *time.Time) {
	t.Helper()
	clock := now
	store := NewFileStore(filepath.Join(t.TempDir(), "proxies.json"))
	opts := []ServiceOption{
		WithNowFunc(func() time.Time { return clock }),
	}
	if prober != nil {
		opts = append(opts, WithProber(prober))
	}
	return NewService(store, opts...), &clock
}

func TestServiceCRUDDedupAndPasswordTriState(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now, stubProber{fn: func(_ context.Context, _ string) ProbeResult {
		return ProbeResult{Success: true, LatencyMs: 42, ExitIP: "161.77.70.195", Country: "US", TestedAt: now.Unix()}
	}})

	created, errCreate := svc.Create(ctx, CreateInput{
		Name:     "default",
		Protocol: "socks5",
		Host:     "161.77.70.195",
		Port:     50101,
		Username: "alice",
		Password: "secret",
	})
	if errCreate != nil {
		t.Fatalf("Create failed: %v", errCreate)
	}
	if created.ID == "" || created.Status != StatusActive {
		t.Fatalf("unexpected created record: %+v", created)
	}
	if created.DisplayURL() != "socks5://***@161.77.70.195:50101" {
		t.Fatalf("DisplayURL leaked credentials: %s", created.DisplayURL())
	}

	// Duplicate must return ErrDuplicateProxy.
	if _, errDup := svc.Create(ctx, CreateInput{
		Name:     "dup",
		Protocol: "SOCKS5",
		Host:     "161.77.70.195",
		Port:     50101,
		Username: "alice",
		Password: "secret",
	}); !errors.Is(errDup, ErrDuplicateProxy) {
		t.Fatalf("expected ErrDuplicateProxy, got %v", errDup)
	}

	// Run probe so LastTest is populated.
	if _, errTest := svc.Test(ctx, created.ID); errTest != nil {
		t.Fatalf("Test failed: %v", errTest)
	}

	// Update name only -> preserves password and LastTest.
	newName := "renamed-default"
	updated, errUpdate := svc.Update(ctx, created.ID, UpdateInput{
		Name: &newName,
	})
	if errUpdate != nil {
		t.Fatalf("Update name failed: %v", errUpdate)
	}
	if updated.Password != "secret" {
		t.Fatalf("expected password preserved, got %q", updated.Password)
	}
	if updated.LastTest == nil || updated.LastTest.LatencyMs != 42 {
		t.Fatalf("expected LastTest preserved on metadata-only update")
	}

	// Clearing password explicitly invalidates LastTest.
	emptyPass := ""
	cleared, errClear := svc.Update(ctx, created.ID, UpdateInput{
		Password: &emptyPass,
	})
	if errClear != nil {
		t.Fatalf("Update clear password failed: %v", errClear)
	}
	if cleared.Password != "" {
		t.Fatalf("expected empty password, got %q", cleared.Password)
	}
	if cleared.LastTest != nil {
		t.Fatalf("expected LastTest invalidated after credential change")
	}

	// Reload from disk to verify atomic FileStore persistence.
	reloaded := NewService(svc.store)
	got, errGet := reloaded.Get(ctx, created.ID)
	if errGet != nil {
		t.Fatalf("reloaded Get failed: %v", errGet)
	}
	if got.Name != newName || got.Password != "" {
		t.Fatalf("persisted state mismatch: %+v", got)
	}
}

func TestServiceBackupCycleValidation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now, nil)

	a, errA := svc.Create(ctx, CreateInput{Name: "A", Protocol: "socks5", Host: "1.1.1.1", Port: 1080})
	if errA != nil {
		t.Fatalf("create A: %v", errA)
	}
	b, errB := svc.Create(ctx, CreateInput{
		Name:          "B",
		Protocol:      "socks5",
		Host:          "2.2.2.2",
		Port:          1080,
		FallbackMode:  FallbackModeProxy,
		BackupProxyID: &a.ID,
	})
	if errB != nil {
		t.Fatalf("create B: %v", errB)
	}

	// Pointing A -> B forms a cycle A -> B -> A.
	mode := FallbackModeProxy
	if _, errCycle := svc.Update(ctx, a.ID, UpdateInput{
		FallbackMode:  &mode,
		BackupProxyID: NullableString{Set: true, Value: &b.ID},
	}); !errors.Is(errCycle, ErrBackupCycle) {
		t.Fatalf("expected ErrBackupCycle, got %v", errCycle)
	}

	// Deleting A clears B's dangling backup reference.
	if errDel := svc.Delete(ctx, a.ID); errDel != nil {
		t.Fatalf("delete A: %v", errDel)
	}
	afterB, errGetB := svc.Get(ctx, b.ID)
	if errGetB != nil {
		t.Fatalf("get B: %v", errGetB)
	}
	if afterB.FallbackMode != FallbackModeNone || afterB.BackupProxyID != nil {
		t.Fatalf("expected dangling backup cleared, got mode=%s backup=%v", afterB.FallbackMode, afterB.BackupProxyID)
	}
}

func TestServiceExpiryStateDeterministicClock(t *testing.T) {
	base := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	exp10Days := base.Add(10 * 24 * time.Hour).Unix()
	exp3Days := base.Add(3 * 24 * time.Hour).Unix()
	expPast := base.Add(-1 * time.Second).Unix()

	if state := ComputeExpiryState(nil, 7, base); state != ExpiryStateNone {
		t.Fatalf("want none, got %s", state)
	}
	if state := ComputeExpiryState(&exp10Days, 7, base); state != ExpiryStateOK {
		t.Fatalf("want ok, got %s", state)
	}
	if state := ComputeExpiryState(&exp3Days, 7, base); state != ExpiryStateExpiringSoon {
		t.Fatalf("want expiring_soon, got %s", state)
	}
	if state := ComputeExpiryState(&expPast, 7, base); state != ExpiryStateExpired {
		t.Fatalf("want expired, got %s", state)
	}
}

func TestServiceImportAndExportSub2APICompat(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 13, 32, 15, 0, time.UTC)
	svc, _ := newTestService(t, now, nil)
	warn7 := 7

	payload := Sub2APIExportPayload{
		ExportedAt: "2026-12-10T13:32:15Z",
		Proxies: []Sub2APIProxyItem{
			{
				ProxyKey:     "socks5|161.77.70.195|50101|u1|p1",
				Name:         "default",
				Protocol:     "socks5",
				Host:         "161.77.70.195",
				Port:         50101,
				Username:     "u1",
				Password:     "p1",
				Status:       "active",
				FallbackMode: "none",
			},
			{
				ProxyKey:        "socks5|209.39.16.46|443|u2|p2",
				Name:            "salt-lake",
				Protocol:        "socks5",
				Host:            "209.39.16.46",
				Port:            443,
				Username:        "u2",
				Password:        "p2",
				Status:          "active",
				FallbackMode:    "proxy",
				BackupProxyName: "default",
				ExpiryWarnDays:  &warn7,
			},
			{
				Name:     "invalid-port",
				Protocol: "socks5",
				Host:     "1.2.3.4",
				Port:     99999,
			},
		},
		Accounts: []any{},
	}

	res1, errImport1 := svc.ImportSub2API(ctx, payload)
	if errImport1 != nil {
		t.Fatalf("ImportSub2API first pass failed: %v", errImport1)
	}
	if res1.Created != 2 || res1.Reused != 0 || res1.Failed != 1 {
		t.Fatalf("unexpected import result #1: %+v", res1)
	}

	// Re-importing same payload must reuse both valid entries idempotently.
	res2, errImport2 := svc.ImportSub2API(ctx, payload)
	if errImport2 != nil {
		t.Fatalf("ImportSub2API second pass failed: %v", errImport2)
	}
	if res2.Created != 0 || res2.Reused != 2 || res2.Failed != 1 {
		t.Fatalf("unexpected import result #2: %+v", res2)
	}

	exported, errExport := svc.ExportSub2API(ctx, nil, ListFilter{SortBy: "name", SortOrder: "asc"})
	if errExport != nil {
		t.Fatalf("ExportSub2API failed: %v", errExport)
	}
	if len(exported.Proxies) != 2 {
		t.Fatalf("expected 2 exported proxies, got %d", len(exported.Proxies))
	}
	if exported.Proxies[1].Name != "salt-lake" || exported.Proxies[1].BackupProxyName != "default" {
		t.Fatalf("backup_proxy_name not preserved on export: %+v", exported.Proxies[1])
	}
}

func TestServiceBatchTestConcurrencyAndPersistence(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	var inFlight, maxObserved atomic.Int32
	svc, _ := newTestService(t, now, stubProber{fn: func(_ context.Context, proxyURL string) ProbeResult {
		cur := inFlight.Add(1)
		for {
			prev := maxObserved.Load()
			if cur <= prev || maxObserved.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)
		return ProbeResult{
			Success:   true,
			LatencyMs: 88,
			ExitIP:    "203.0.113.10",
			Country:   "US",
			TestedAt:  now.Unix(),
		}
	}})

	ids := make([]string, 0, 8)
	for i := 1; i <= 8; i++ {
		rec, errCreate := svc.Create(ctx, CreateInput{
			Name:     "node-" + string(rune('a'+i)),
			Protocol: "socks5",
			Host:     "203.0.113." + string(rune('0'+i)),
			Port:     1080 + i,
		})
		if errCreate != nil {
			t.Fatalf("create %d: %v", i, errCreate)
		}
		ids = append(ids, rec.ID)
	}

	results, errBatch := svc.BatchTest(ctx, ids)
	if errBatch != nil {
		t.Fatalf("BatchTest failed: %v", errBatch)
	}
	if len(results) != 8 {
		t.Fatalf("expected 8 results, got %d", len(results))
	}
	if maxObserved.Load() > batchTestConcurrency {
		t.Fatalf("exceeded concurrency cap: %d > %d", maxObserved.Load(), batchTestConcurrency)
	}

	got, errGet := svc.Get(ctx, ids[0])
	if errGet != nil || got.LastTest == nil || got.LastTest.LatencyMs != 88 {
		t.Fatalf("expected persisted probe result, got %+v err=%v", got.LastTest, errGet)
	}
}
