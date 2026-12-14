package management

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/proxypool"
)

// ProxyDTO is the redacted API representation of a proxy record.
// Plaintext passwords are never serialized in list, detail, or option responses.
type ProxyDTO struct {
	ID              string                 `json:"id"`
	Name            string                 `json:"name"`
	Protocol        string                 `json:"protocol"`
	Host            string                 `json:"host"`
	Port            int                    `json:"port"`
	Username        string                 `json:"username,omitempty"`
	HasPassword     bool                   `json:"has_password"`
	DisplayURL      string                 `json:"display_url"`
	Status          string                 `json:"status"`
	ExpiresAt       *int64                 `json:"expires_at,omitempty"`
	ExpiryWarnDays  int                    `json:"expiry_warn_days"`
	ExpiryState     string                 `json:"expiry_state"`
	FallbackMode    string                 `json:"fallback_mode"`
	BackupProxyID   *string                `json:"backup_proxy_id,omitempty"`
	BackupProxyName string                 `json:"backup_proxy_name,omitempty"`
	AccountCount    int                    `json:"account_count"`
	IsGlobalDefault bool                   `json:"is_global_default"`
	LastTest        *proxypool.ProbeResult `json:"last_test,omitempty"`
	CreatedAt       int64                  `json:"created_at"`
	UpdatedAt       int64                  `json:"updated_at"`
}

// ProxyOptionDTO is the lightweight dropdown representation for searchable proxy selectors.
type ProxyOptionDTO struct {
	ID              string                 `json:"id"`
	Name            string                 `json:"name"`
	Protocol        string                 `json:"protocol"`
	Host            string                 `json:"host"`
	Port            int                    `json:"port"`
	DisplayURL      string                 `json:"display_url"`
	HasPassword     bool                   `json:"has_password"`
	Status          string                 `json:"status"`
	ExpiresAt       *int64                 `json:"expires_at,omitempty"`
	ExpiryWarnDays  int                    `json:"expiry_warn_days"`
	ExpiryState     string                 `json:"expiry_state"`
	AccountCount    int                    `json:"account_count"`
	IsGlobalDefault bool                   `json:"is_global_default"`
	LastTest        *proxypool.ProbeResult `json:"last_test,omitempty"`
}

// ProxySummaryDTO captures pool-wide KPI counts for the IP management header.
type ProxySummaryDTO struct {
	Total         int `json:"total"`
	Active        int `json:"active"`
	Inactive      int `json:"inactive"`
	ExpiringSoon  int `json:"expiring_soon"`
	Expired       int `json:"expired"`
	BoundAccounts int `json:"bound_accounts"`
}

// ProxyAccountSummaryDTO summarizes a credential bound to a proxy.
type ProxyAccountSummaryDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Label    string `json:"label,omitempty"`
	Status   string `json:"status,omitempty"`
	Disabled bool   `json:"disabled"`
}

type nullableInt64Param struct {
	Set   bool
	Value *int64
}

func (n *nullableInt64Param) UnmarshalJSON(data []byte) error {
	n.Set = true
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		n.Value = nil
		return nil
	}
	var v int64
	if errUnmarshal := json.Unmarshal(trimmed, &v); errUnmarshal != nil {
		return errUnmarshal
	}
	n.Value = &v
	return nil
}

type nullableStringParam struct {
	Set   bool
	Value *string
}

func (n *nullableStringParam) UnmarshalJSON(data []byte) error {
	n.Set = true
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		n.Value = nil
		return nil
	}
	var v string
	if errUnmarshal := json.Unmarshal(trimmed, &v); errUnmarshal != nil {
		return errUnmarshal
	}
	n.Value = &v
	return nil
}

type createProxyRequest struct {
	Name           string  `json:"name"`
	Protocol       string  `json:"protocol"`
	Host           string  `json:"host"`
	Port           int     `json:"port"`
	Username       string  `json:"username"`
	Password       string  `json:"password"`
	Status         string  `json:"status"`
	ExpiresAt      *int64  `json:"expires_at"`
	ExpiryWarnDays *int    `json:"expiry_warn_days"`
	FallbackMode   string  `json:"fallback_mode"`
	BackupProxyID  *string `json:"backup_proxy_id"`
}

type updateProxyRequest struct {
	Name           *string             `json:"name"`
	Protocol       *string             `json:"protocol"`
	Host           *string             `json:"host"`
	Port           *int                `json:"port"`
	Username       *string             `json:"username"`
	Password       *string             `json:"password"`
	Status         *string             `json:"status"`
	ExpiresAt      nullableInt64Param  `json:"expires_at"`
	ExpiryWarnDays *int                `json:"expiry_warn_days"`
	FallbackMode   *string             `json:"fallback_mode"`
	BackupProxyID  nullableStringParam `json:"backup_proxy_id"`
}

// SetProxyPoolService injects a custom proxy pool service (primarily for tests).
func (h *Handler) SetProxyPoolService(svc *proxypool.Service) {
	if h == nil {
		return
	}
	h.proxyPoolMu.Lock()
	h.proxyPool = svc
	h.proxyPoolInjected = svc != nil
	h.proxyPoolMu.Unlock()
}

func (h *Handler) proxyPoolService() *proxypool.Service {
	if h == nil {
		return nil
	}
	h.proxyPoolMu.Lock()
	defer h.proxyPoolMu.Unlock()

	if h.proxyPoolInjected && h.proxyPool != nil {
		return h.proxyPool
	}

	targetPath := h.resolveProxyPoolFilePath()
	if h.proxyPool != nil && h.proxyPoolPath == targetPath {
		return h.proxyPool
	}

	h.proxyPoolPath = targetPath
	h.proxyPool = proxypool.NewService(proxypool.NewFileStore(targetPath))
	return h.proxyPool
}

func (h *Handler) resolveProxyPoolFilePath() string {
	cfg := h.configSnapshot()
	if cfg != nil && strings.TrimSpace(cfg.AuthDir) != "" {
		return filepath.Join(strings.TrimSpace(cfg.AuthDir), "proxies.json")
	}
	if strings.TrimSpace(h.configFilePath) != "" {
		return filepath.Join(filepath.Dir(strings.TrimSpace(h.configFilePath)), "proxies.json")
	}
	return "proxies.json"
}

func writeProxyPoolError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, proxypool.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, proxypool.ErrDuplicateProxy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "duplicate_proxy"})
	case errors.Is(err, proxypool.ErrBackupCycle), errors.Is(err, proxypool.ErrInvalidBackupRef), errors.Is(err, proxypool.ErrInvalidInput), errors.Is(err, proxypool.ErrProxyInactive):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

type authProxyBinding struct {
	summary      ProxyAccountSummaryDTO
	proxyID      string
	canonicalKey string
}

func (h *Handler) collectAuthProxyBindings() []authProxyBinding {
	if h == nil || h.authManager == nil {
		return nil
	}
	auths := h.authManager.List()
	out := make([]authProxyBinding, 0, len(auths))
	for _, a := range auths {
		if a == nil {
			continue
		}
		proxyID := ""
		metaProxyURL := ""
		if a.Metadata != nil {
			if rawID, ok := a.Metadata["proxy_id"].(string); ok {
				proxyID = strings.TrimSpace(rawID)
			}
			if rawURL, ok := a.Metadata["proxy_url"].(string); ok {
				metaProxyURL = strings.TrimSpace(rawURL)
			} else if rawURL, ok := a.Metadata["proxy-url"].(string); ok {
				metaProxyURL = strings.TrimSpace(rawURL)
			}
		}
		effectiveURL := strings.TrimSpace(a.ProxyURL)
		if effectiveURL == "" {
			effectiveURL = metaProxyURL
		}
		canonKey := proxypool.NormalizeProxyURLToCanonicalKey(effectiveURL)
		if proxyID == "" && canonKey == "" {
			continue
		}
		name := strings.TrimSpace(a.FileName)
		if name == "" {
			name = strings.TrimSpace(a.ID)
		}
		out = append(out, authProxyBinding{
			summary: ProxyAccountSummaryDTO{
				ID:       a.ID,
				Name:     name,
				Provider: a.Provider,
				Label:    a.Label,
				Status:   string(a.Status),
				Disabled: a.Disabled,
			},
			proxyID:      proxyID,
			canonicalKey: canonKey,
		})
	}
	return out
}

func matchProxyAccounts(rec proxypool.ProxyRecord, bindings []authProxyBinding) []ProxyAccountSummaryDTO {
	if len(bindings) == 0 {
		return nil
	}
	recKey := rec.CanonicalKey()
	matched := make([]ProxyAccountSummaryDTO, 0)
	for i := range bindings {
		b := bindings[i]
		if (b.proxyID != "" && b.proxyID == rec.ID) || (b.canonicalKey != "" && b.canonicalKey == recKey) {
			matched = append(matched, b.summary)
		}
	}
	return matched
}

func (h *Handler) currentGlobalProxyKey() string {
	cfg := h.configSnapshot()
	if cfg == nil {
		return ""
	}
	return proxypool.NormalizeProxyURLToCanonicalKey(cfg.ProxyURL)
}

func buildProxyDTO(rec proxypool.ProxyRecord, idToName map[string]string, bindings []authProxyBinding, globalKey string, svc *proxypool.Service) ProxyDTO {
	var backupName string
	if rec.BackupProxyID != nil {
		backupName = idToName[*rec.BackupProxyID]
	}
	accounts := matchProxyAccounts(rec, bindings)
	recKey := rec.CanonicalKey()
	return ProxyDTO{
		ID:              rec.ID,
		Name:            rec.Name,
		Protocol:        rec.Protocol,
		Host:            rec.Host,
		Port:            rec.Port,
		Username:        rec.Username,
		HasPassword:     rec.Password != "",
		DisplayURL:      rec.DisplayURL(),
		Status:          rec.Status,
		ExpiresAt:       rec.ExpiresAt,
		ExpiryWarnDays:  rec.ExpiryWarnDays,
		ExpiryState:     proxypool.ComputeExpiryState(rec.ExpiresAt, rec.ExpiryWarnDays, svc.Now()),
		FallbackMode:    rec.FallbackMode,
		BackupProxyID:   rec.BackupProxyID,
		BackupProxyName: backupName,
		AccountCount:    len(accounts),
		IsGlobalDefault: globalKey != "" && globalKey == recKey,
		LastTest:        rec.LastTest,
		CreatedAt:       rec.CreatedAt,
		UpdatedAt:       rec.UpdatedAt,
	}
}

func buildProxyOptionDTO(rec proxypool.ProxyRecord, bindings []authProxyBinding, globalKey string, svc *proxypool.Service) ProxyOptionDTO {
	accounts := matchProxyAccounts(rec, bindings)
	recKey := rec.CanonicalKey()
	return ProxyOptionDTO{
		ID:              rec.ID,
		Name:            rec.Name,
		Protocol:        rec.Protocol,
		Host:            rec.Host,
		Port:            rec.Port,
		DisplayURL:      rec.DisplayURL(),
		HasPassword:     rec.Password != "",
		Status:          rec.Status,
		ExpiresAt:       rec.ExpiresAt,
		ExpiryWarnDays:  rec.ExpiryWarnDays,
		ExpiryState:     proxypool.ComputeExpiryState(rec.ExpiresAt, rec.ExpiryWarnDays, svc.Now()),
		AccountCount:    len(accounts),
		IsGlobalDefault: globalKey != "" && globalKey == recKey,
		LastTest:        rec.LastTest,
	}
}

// ListProxies handles GET /v8/management/proxies.
func (h *Handler) ListProxies(c *gin.Context) {
	svc := h.proxyPoolService()
	page, _ := strconv.Atoi(strings.TrimSpace(c.DefaultQuery("page", "1")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(c.DefaultQuery("page_size", strconv.Itoa(proxypool.DefaultPageSize))))
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = proxypool.DefaultPageSize
	}
	if pageSize > proxypool.MaxPageSize {
		pageSize = proxypool.MaxPageSize
	}

	filter := proxypool.ListFilter{
		Page:      page,
		PageSize:  pageSize,
		Protocol:  c.Query("protocol"),
		Status:    c.Query("status"),
		Search:    c.Query("search"),
		SortBy:    c.DefaultQuery("sort_by", "created_at"),
		SortOrder: c.DefaultQuery("sort_order", "desc"),
	}

	ctx := c.Request.Context()
	allRecords, errAll := svc.ListAll(ctx, proxypool.ListFilter{})
	if errAll != nil {
		writeProxyPoolError(c, errAll)
		return
	}
	items, total, errList := svc.List(ctx, filter)
	if errList != nil {
		writeProxyPoolError(c, errList)
		return
	}

	idToName := make(map[string]string, len(allRecords))
	bindings := h.collectAuthProxyBindings()
	globalKey := h.currentGlobalProxyKey()
	now := svc.Now()

	summary := ProxySummaryDTO{Total: len(allRecords)}
	boundAuthIDs := make(map[string]struct{})
	for i := range allRecords {
		rec := allRecords[i]
		idToName[rec.ID] = rec.Name
		if rec.Status == proxypool.StatusActive {
			summary.Active++
		} else {
			summary.Inactive++
		}
		switch proxypool.ComputeExpiryState(rec.ExpiresAt, rec.ExpiryWarnDays, now) {
		case proxypool.ExpiryStateExpiringSoon:
			summary.ExpiringSoon++
		case proxypool.ExpiryStateExpired:
			summary.Expired++
		}
		for _, acc := range matchProxyAccounts(rec, bindings) {
			boundAuthIDs[acc.ID] = struct{}{}
		}
	}
	summary.BoundAccounts = len(boundAuthIDs)

	dtos := make([]ProxyDTO, 0, len(items))
	for i := range items {
		dtos = append(dtos, buildProxyDTO(items[i], idToName, bindings, globalKey, svc))
	}

	globalDisplay := ""
	if cfg := h.configSnapshot(); cfg != nil && strings.TrimSpace(cfg.ProxyURL) != "" {
		globalDisplay = proxypool.MaskProxyURL(cfg.ProxyURL)
	}

	c.JSON(http.StatusOK, gin.H{
		"items":            dtos,
		"total":            total,
		"page":             page,
		"page_size":        pageSize,
		"summary":          summary,
		"global_proxy_url": globalDisplay,
	})
}

// ListProxyOptions handles GET /v8/management/proxies/options for searchable dropdown selectors.
func (h *Handler) ListProxyOptions(c *gin.Context) {
	svc := h.proxyPoolService()
	records, errList := svc.ListOptions(c.Request.Context(), proxypool.OptionsFilter{
		Status: c.DefaultQuery("status", proxypool.StatusActive),
		Search: c.Query("search"),
	})
	if errList != nil {
		writeProxyPoolError(c, errList)
		return
	}

	bindings := h.collectAuthProxyBindings()
	globalKey := h.currentGlobalProxyKey()
	options := make([]ProxyOptionDTO, 0, len(records))
	for i := range records {
		options = append(options, buildProxyOptionDTO(records[i], bindings, globalKey, svc))
	}

	globalDisplay := ""
	if cfg := h.configSnapshot(); cfg != nil && strings.TrimSpace(cfg.ProxyURL) != "" {
		globalDisplay = proxypool.MaskProxyURL(cfg.ProxyURL)
	}

	c.JSON(http.StatusOK, gin.H{
		"items":            options,
		"global_proxy_url": globalDisplay,
	})
}

// GetProxy handles GET /v8/management/proxies/:id.
func (h *Handler) GetProxy(c *gin.Context) {
	svc := h.proxyPoolService()
	rec, errGet := svc.Get(c.Request.Context(), c.Param("id"))
	if errGet != nil {
		writeProxyPoolError(c, errGet)
		return
	}
	allRecords, _ := svc.ListAll(c.Request.Context(), proxypool.ListFilter{})
	idToName := make(map[string]string, len(allRecords))
	for i := range allRecords {
		idToName[allRecords[i].ID] = allRecords[i].Name
	}
	dto := buildProxyDTO(rec, idToName, h.collectAuthProxyBindings(), h.currentGlobalProxyKey(), svc)
	c.JSON(http.StatusOK, dto)
}

// CreateProxy handles POST /v8/management/proxies.
func (h *Handler) CreateProxy(c *gin.Context) {
	rawBody, errRead := io.ReadAll(c.Request.Body)
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req createProxyRequest
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	svc := h.proxyPoolService()
	rec, errCreate := svc.Create(c.Request.Context(), proxypool.CreateInput{
		Name:           req.Name,
		Protocol:       req.Protocol,
		Host:           req.Host,
		Port:           req.Port,
		Username:       req.Username,
		Password:       req.Password,
		Status:         req.Status,
		ExpiresAt:      req.ExpiresAt,
		ExpiryWarnDays: req.ExpiryWarnDays,
		FallbackMode:   req.FallbackMode,
		BackupProxyID:  req.BackupProxyID,
	})
	if errCreate != nil {
		writeProxyPoolError(c, errCreate)
		return
	}

	allRecords, _ := svc.ListAll(c.Request.Context(), proxypool.ListFilter{})
	idToName := make(map[string]string, len(allRecords))
	for i := range allRecords {
		idToName[allRecords[i].ID] = allRecords[i].Name
	}
	c.JSON(http.StatusCreated, buildProxyDTO(rec, idToName, h.collectAuthProxyBindings(), h.currentGlobalProxyKey(), svc))
}

// UpdateProxy handles PUT /v8/management/proxies/:id.
func (h *Handler) UpdateProxy(c *gin.Context) {
	rawBody, errRead := io.ReadAll(c.Request.Body)
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req updateProxyRequest
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	svc := h.proxyPoolService()
	rec, errUpdate := svc.Update(c.Request.Context(), c.Param("id"), proxypool.UpdateInput{
		Name:           req.Name,
		Protocol:       req.Protocol,
		Host:           req.Host,
		Port:           req.Port,
		Username:       req.Username,
		Password:       req.Password,
		Status:         req.Status,
		ExpiresAt:      proxypool.NullableInt64{Set: req.ExpiresAt.Set, Value: req.ExpiresAt.Value},
		ExpiryWarnDays: req.ExpiryWarnDays,
		FallbackMode:   req.FallbackMode,
		BackupProxyID:  proxypool.NullableString{Set: req.BackupProxyID.Set, Value: req.BackupProxyID.Value},
	})
	if errUpdate != nil {
		writeProxyPoolError(c, errUpdate)
		return
	}

	allRecords, _ := svc.ListAll(c.Request.Context(), proxypool.ListFilter{})
	idToName := make(map[string]string, len(allRecords))
	for i := range allRecords {
		idToName[allRecords[i].ID] = allRecords[i].Name
	}
	c.JSON(http.StatusOK, buildProxyDTO(rec, idToName, h.collectAuthProxyBindings(), h.currentGlobalProxyKey(), svc))
}

// DeleteProxy handles DELETE /v8/management/proxies/:id.
func (h *Handler) DeleteProxy(c *gin.Context) {
	svc := h.proxyPoolService()
	id := strings.TrimSpace(c.Param("id"))
	rec, errGet := svc.Get(c.Request.Context(), id)
	if errGet != nil {
		writeProxyPoolError(c, errGet)
		return
	}

	force := strings.EqualFold(strings.TrimSpace(c.Query("force")), "true") || strings.TrimSpace(c.Query("force")) == "1"
	if !force {
		bound := matchProxyAccounts(rec, h.collectAuthProxyBindings())
		if len(bound) > 0 {
			c.JSON(http.StatusConflict, gin.H{
				"error":         proxypool.ErrProxyInUse.Error(),
				"code":          "proxy_in_use",
				"account_count": len(bound),
			})
			return
		}
	}

	if errDel := svc.Delete(c.Request.Context(), id); errDel != nil {
		writeProxyPoolError(c, errDel)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// BatchCreateProxies handles POST /v8/management/proxies/batch.
// Accepts either structured `proxies` items or newline-separated `lines` (with optional `default_protocol`).
func (h *Handler) BatchCreateProxies(c *gin.Context) {
	rawBody, errRead := io.ReadAll(c.Request.Body)
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req struct {
		Proxies         []createProxyRequest `json:"proxies"`
		Lines           string               `json:"lines"`
		DefaultProtocol string               `json:"default_protocol"`
	}
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	inputs := make([]proxypool.CreateInput, 0, len(req.Proxies))
	parseErrors := make([]proxypool.BatchCreateError, 0)
	if len(req.Proxies) > 0 {
		for _, item := range req.Proxies {
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = strings.TrimSpace(item.Host)
			}
			inputs = append(inputs, proxypool.CreateInput{
				Name:           name,
				Protocol:       item.Protocol,
				Host:           item.Host,
				Port:           item.Port,
				Username:       item.Username,
				Password:       item.Password,
				Status:         item.Status,
				ExpiresAt:      item.ExpiresAt,
				ExpiryWarnDays: item.ExpiryWarnDays,
				FallbackMode:   item.FallbackMode,
				BackupProxyID:  item.BackupProxyID,
			})
		}
	} else if strings.TrimSpace(req.Lines) != "" {
		defaultProto := strings.TrimSpace(req.DefaultProtocol)
		if defaultProto == "" {
			defaultProto = proxypool.ProtocolSOCKS5
		}
		rawLines := strings.Split(req.Lines, "\n")
		for idx, rawLine := range rawLines {
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			// Support optional "name | uri" format (matches /opt/cli-proxy-api/proxies.txt).
			customName := ""
			uriPart := trimmed
			if left, right, ok := strings.Cut(trimmed, "|"); ok && strings.Contains(right, "://") {
				customName = strings.TrimSpace(left)
				uriPart = strings.TrimSpace(right)
			}
			parsed, errParse := proxypool.ParseProxyLine(uriPart, defaultProto)
			if errParse != nil {
				parseErrors = append(parseErrors, proxypool.BatchCreateError{
					Index:   idx,
					Input:   proxypool.MaskProxyURL(uriPart),
					Message: errParse.Error(),
				})
				continue
			}
			if customName != "" {
				parsed.Name = customName
			}
			inputs = append(inputs, parsed)
		}
	}

	if len(inputs) == 0 && len(parseErrors) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "proxies or lines is required"})
		return
	}
	if len(inputs) == 0 {
		c.JSON(http.StatusOK, proxypool.BatchCreateResult{
			Failed: len(parseErrors),
			Errors: parseErrors,
		})
		return
	}

	svc := h.proxyPoolService()
	res, errBatch := svc.BatchCreate(c.Request.Context(), inputs)
	if errBatch != nil {
		writeProxyPoolError(c, errBatch)
		return
	}
	if len(parseErrors) > 0 {
		res.Failed += len(parseErrors)
		res.Errors = append(parseErrors, res.Errors...)
	}
	c.JSON(http.StatusOK, res)
}

// BatchDeleteProxies handles POST /v8/management/proxies/batch-delete.
func (h *Handler) BatchDeleteProxies(c *gin.Context) {
	rawBody, errRead := io.ReadAll(c.Request.Body)
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req struct {
		IDs   []string `json:"ids"`
		Force bool     `json:"force"`
	}
	if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ids is required"})
		return
	}

	svc := h.proxyPoolService()
	eligibleIDs := make([]string, 0, len(req.IDs))
	inUseIDs := make([]string, 0)
	if req.Force {
		eligibleIDs = req.IDs
	} else {
		bindings := h.collectAuthProxyBindings()
		for _, id := range req.IDs {
			rec, errGet := svc.Get(c.Request.Context(), id)
			if errGet != nil {
				eligibleIDs = append(eligibleIDs, id)
				continue
			}
			if len(matchProxyAccounts(rec, bindings)) > 0 {
				inUseIDs = append(inUseIDs, rec.ID)
				continue
			}
			eligibleIDs = append(eligibleIDs, rec.ID)
		}
	}

	deleted := 0
	var notFound []string
	if len(eligibleIDs) > 0 {
		var errDel error
		deleted, notFound, errDel = svc.BatchDelete(c.Request.Context(), eligibleIDs)
		if errDel != nil {
			writeProxyPoolError(c, errDel)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"deleted":    deleted,
		"skipped":    len(inUseIDs) + len(notFound),
		"in_use_ids": inUseIDs,
		"not_found":  notFound,
	})
}

// TestProxy handles POST /v8/management/proxies/:id/test.
func (h *Handler) TestProxy(c *gin.Context) {
	svc := h.proxyPoolService()
	res, errTest := svc.Test(c.Request.Context(), c.Param("id"))
	if errTest != nil {
		writeProxyPoolError(c, errTest)
		return
	}
	c.JSON(http.StatusOK, res)
}

// BatchTestProxies handles POST /v8/management/proxies/batch-test.
func (h *Handler) BatchTestProxies(c *gin.Context) {
	rawBody, errRead := io.ReadAll(c.Request.Body)
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if len(bytes.TrimSpace(rawBody)) > 0 {
		if errUnmarshal := json.Unmarshal(rawBody, &req); errUnmarshal != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
	}

	svc := h.proxyPoolService()
	ids := req.IDs
	if len(ids) == 0 {
		active, errList := svc.ListOptions(c.Request.Context(), proxypool.OptionsFilter{Status: proxypool.StatusActive})
		if errList != nil {
			writeProxyPoolError(c, errList)
			return
		}
		limit := len(active)
		if limit > proxypool.MaxBatchTestItems {
			limit = proxypool.MaxBatchTestItems
		}
		ids = make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			ids = append(ids, active[i].ID)
		}
		if len(ids) == 0 {
			c.JSON(http.StatusOK, gin.H{"results": []proxypool.BatchTestItemResult{}})
			return
		}
	}

	results, errBatch := svc.BatchTest(c.Request.Context(), ids)
	if errBatch != nil {
		writeProxyPoolError(c, errBatch)
		return
	}
	c.JSON(http.StatusOK, gin.H{"results": results})
}

// GetProxyAccounts handles GET /v8/management/proxies/:id/accounts.
func (h *Handler) GetProxyAccounts(c *gin.Context) {
	svc := h.proxyPoolService()
	rec, errGet := svc.Get(c.Request.Context(), c.Param("id"))
	if errGet != nil {
		writeProxyPoolError(c, errGet)
		return
	}
	accounts := matchProxyAccounts(rec, h.collectAuthProxyBindings())
	if accounts == nil {
		accounts = []ProxyAccountSummaryDTO{}
	}
	c.JSON(http.StatusOK, gin.H{
		"proxy_id": rec.ID,
		"items":    accounts,
		"total":    len(accounts),
	})
}

// ImportProxies handles POST /v8/management/proxies/import.
// Supports both bare Sub2API export JSON and `{ "data": { ... } }` wrapped payloads.
func (h *Handler) ImportProxies(c *gin.Context) {
	rawBody, errRead := io.ReadAll(c.Request.Body)
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}

	var wrapped struct {
		Data *proxypool.Sub2APIExportPayload `json:"data"`
	}
	var payload proxypool.Sub2APIExportPayload
	if errWrapped := json.Unmarshal(rawBody, &wrapped); errWrapped == nil && wrapped.Data != nil {
		payload = *wrapped.Data
	} else if errBare := json.Unmarshal(rawBody, &payload); errBare != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid import JSON payload"})
		return
	}

	svc := h.proxyPoolService()
	res, errImport := svc.ImportSub2API(c.Request.Context(), payload)
	if errImport != nil {
		writeProxyPoolError(c, errImport)
		return
	}
	c.JSON(http.StatusOK, res)
}

// ExportProxies handles GET /v8/management/proxies/export.
func (h *Handler) ExportProxies(c *gin.Context) {
	svc := h.proxyPoolService()
	var ids []string
	for _, raw := range c.QueryArray("ids") {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				ids = append(ids, trimmed)
			}
		}
	}
	filter := proxypool.ListFilter{
		Protocol:  c.Query("protocol"),
		Status:    c.Query("status"),
		Search:    c.Query("search"),
		SortBy:    c.DefaultQuery("sort_by", "created_at"),
		SortOrder: c.DefaultQuery("sort_order", "desc"),
	}

	payload, errExport := svc.ExportSub2API(c.Request.Context(), ids, filter)
	if errExport != nil {
		writeProxyPoolError(c, errExport)
		return
	}
	c.JSON(http.StatusOK, payload)
}

// SetGlobalProxy handles POST /v8/management/proxies/:id/set-global.
func (h *Handler) SetGlobalProxy(c *gin.Context) {
	svc := h.proxyPoolService()
	rec, proxyURL, errResolve := svc.ResolveActiveProxyURL(c.Request.Context(), c.Param("id"))
	if errResolve != nil {
		writeProxyPoolError(c, errResolve)
		return
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "configuration unavailable"})
		return
	}
	prevProxyURL := h.cfg.ProxyURL
	h.cfg.ProxyURL = proxyURL
	cfgSnapshot, okSnapshot := h.saveConfigAndSnapshotLocked(c)
	if !okSnapshot {
		h.cfg.ProxyURL = prevProxyURL
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()

	h.reloadConfigAfterManagementSave(c.Request.Context(), cfgSnapshot)
	c.JSON(http.StatusOK, gin.H{
		"status":      "ok",
		"proxy_id":    rec.ID,
		"display_url": rec.DisplayURL(),
		"message":     fmt.Sprintf("global proxy updated to %s", rec.Name),
	})
}
