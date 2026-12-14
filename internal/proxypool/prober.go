package proxypool

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/proxyutil"
	log "github.com/sirupsen/logrus"
)

const (
	defaultProbeTimeout = 10 * time.Second
	maxProbeBodyBytes   = 64 << 10
)

type probeTarget struct {
	url    string
	parser string
}

var defaultProbeTargets = []probeTarget{
	{url: "http://ip-api.com/json/?lang=zh-CN", parser: "ip-api"},
	{url: "https://api.ipify.org?format=json", parser: "ipify"},
}

// DefaultProber tests proxy connectivity and resolves exit IP metadata.
// Timeouts here belong strictly to the management diagnostic probe (comparable to
// management APICall) and never affect upstream inference connections.
type DefaultProber struct {
	timeout time.Duration
	targets []probeTarget
	nowFunc func() time.Time
}

// NewDefaultProber creates a DefaultProber with standard probe targets and a 10s timeout.
func NewDefaultProber() *DefaultProber {
	return &DefaultProber{
		timeout: defaultProbeTimeout,
		targets: defaultProbeTargets,
		nowFunc: time.Now,
	}
}

// Probe connects through proxyURL and returns latency and exit-IP metadata.
func (p *DefaultProber) Probe(ctx context.Context, proxyURL string) ProbeResult {
	nowFn := time.Now
	timeout := defaultProbeTimeout
	targets := defaultProbeTargets
	if p != nil {
		if p.nowFunc != nil {
			nowFn = p.nowFunc
		}
		if p.timeout > 0 {
			timeout = p.timeout
		}
		if len(p.targets) > 0 {
			targets = p.targets
		}
	}

	testedAt := nowFn().UTC().Unix()
	transport, mode, errBuild := proxyutil.BuildHTTPTransport(proxyURL)
	if errBuild != nil || mode != proxyutil.ModeProxy || transport == nil {
		errMsg := "invalid proxy transport"
		if errBuild != nil {
			errMsg = redactProxyError(errBuild.Error(), proxyURL)
		}
		return ProbeResult{
			Success:  false,
			Error:    errMsg,
			TestedAt: testedAt,
		}
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var lastErr string
	for _, target := range targets {
		probeCtx, cancel := context.WithTimeout(ctx, timeout)
		res, errTarget := probeSingleTarget(probeCtx, client, target, nowFn)
		cancel()
		if errTarget == nil {
			return res
		}
		lastErr = redactProxyError(errTarget.Error(), proxyURL)
		if ctx.Err() != nil {
			break
		}
	}

	if lastErr == "" {
		lastErr = "proxy connectivity test failed"
	}
	return ProbeResult{
		Success:  false,
		Error:    lastErr,
		TestedAt: nowFn().UTC().Unix(),
	}
}

func probeSingleTarget(ctx context.Context, client *http.Client, target probeTarget, nowFn func() time.Time) (ProbeResult, error) {
	req, errReq := http.NewRequestWithContext(ctx, http.MethodGet, target.url, nil)
	if errReq != nil {
		return ProbeResult{}, errReq
	}
	req.Header.Set("User-Agent", "CLIProxyAPI-ProxyProbe/1.0")
	req.Header.Set("Accept", "application/json")

	start := time.Now()
	resp, errDo := client.Do(req)
	if errDo != nil {
		return ProbeResult{}, errDo
	}
	defer func() {
		if errClose := resp.Body.Close(); errClose != nil {
			log.WithError(errClose).Debug("proxypool: failed to close probe response body")
		}
	}()

	body, errRead := io.ReadAll(io.LimitReader(resp.Body, maxProbeBodyBytes))
	if errRead != nil {
		return ProbeResult{}, errRead
	}
	latencyMs := time.Since(start).Milliseconds()
	if latencyMs < 1 {
		latencyMs = 1
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ProbeResult{}, fmt.Errorf("probe target returned HTTP %d", resp.StatusCode)
	}

	res := ProbeResult{
		Success:   true,
		LatencyMs: latencyMs,
		TestedAt:  nowFn().UTC().Unix(),
	}

	switch target.parser {
	case "ip-api":
		var payload struct {
			Status      string `json:"status"`
			Message     string `json:"message"`
			Query       string `json:"query"`
			Country     string `json:"country"`
			CountryCode string `json:"countryCode"`
			RegionName  string `json:"regionName"`
			City        string `json:"city"`
		}
		if errUnmarshal := json.Unmarshal(body, &payload); errUnmarshal != nil {
			return ProbeResult{}, fmt.Errorf("parse ip-api response: %w", errUnmarshal)
		}
		if strings.ToLower(strings.TrimSpace(payload.Status)) != "success" || strings.TrimSpace(payload.Query) == "" {
			msg := strings.TrimSpace(payload.Message)
			if msg == "" {
				msg = "ip-api lookup failed"
			}
			return ProbeResult{}, fmt.Errorf("%s", msg)
		}
		res.ExitIP = strings.TrimSpace(payload.Query)
		res.Country = strings.TrimSpace(payload.Country)
		res.CountryCode = strings.TrimSpace(payload.CountryCode)
		res.Region = strings.TrimSpace(payload.RegionName)
		res.City = strings.TrimSpace(payload.City)
	case "ipify":
		var payload struct {
			IP string `json:"ip"`
		}
		if errUnmarshal := json.Unmarshal(body, &payload); errUnmarshal != nil {
			return ProbeResult{}, fmt.Errorf("parse ipify response: %w", errUnmarshal)
		}
		if strings.TrimSpace(payload.IP) == "" {
			return ProbeResult{}, fmt.Errorf("ipify returned empty ip")
		}
		res.ExitIP = strings.TrimSpace(payload.IP)
	default:
		res.ExitIP = strings.TrimSpace(string(body))
	}
	return res, nil
}

func redactProxyError(errText, proxyURL string) string {
	out := strings.TrimSpace(errText)
	if out == "" {
		return "probe failed"
	}
	if proxyURL != "" {
		masked := MaskProxyURL(proxyURL)
		out = strings.ReplaceAll(out, proxyURL, masked)
		setting, errParse := proxyutil.Parse(proxyURL)
		if errParse == nil && setting.URL != nil && setting.URL.User != nil {
			if pass, ok := setting.URL.User.Password(); ok && pass != "" {
				out = strings.ReplaceAll(out, pass, "***")
			}
		}
	}
	if len(out) > 240 {
		out = out[:240]
	}
	return out
}
