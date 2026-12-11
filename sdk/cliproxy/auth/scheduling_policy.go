package auth

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/auth/codex"
)

// ActiveHoursPolicy defines a daily time window during which a credential may serve traffic.
type ActiveHoursPolicy struct {
	Start    string `json:"start"`
	End      string `json:"end"`
	Timezone string `json:"timezone,omitempty"`
}

// ParseActiveHours validates and normalizes an active_hours configuration object.
// Supported shapes: map[string]any{"start": "09:00", "end": "23:00", "timezone": "Asia/Shanghai"}
// or *ActiveHoursPolicy / ActiveHoursPolicy. A nil value clears the policy.
func ParseActiveHours(raw any) (*ActiveHoursPolicy, error) {
	if raw == nil {
		return nil, nil
	}
	var start, end, tz string
	switch typed := raw.(type) {
	case *ActiveHoursPolicy:
		if typed == nil {
			return nil, nil
		}
		start, end, tz = typed.Start, typed.End, typed.Timezone
	case ActiveHoursPolicy:
		start, end, tz = typed.Start, typed.End, typed.Timezone
	case map[string]any:
		if len(typed) == 0 {
			return nil, nil
		}
		s, _ := typed["start"].(string)
		e, _ := typed["end"].(string)
		z, _ := typed["timezone"].(string)
		start, end, tz = s, e, z
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil, nil
		}
		var parsed ActiveHoursPolicy
		if errUnmarshal := json.Unmarshal([]byte(trimmed), &parsed); errUnmarshal != nil {
			return nil, fmt.Errorf("active_hours must be an object with start and end HH:MM")
		}
		start, end, tz = parsed.Start, parsed.End, parsed.Timezone
	default:
		return nil, fmt.Errorf("active_hours must be an object with start and end HH:MM")
	}

	start = strings.TrimSpace(start)
	end = strings.TrimSpace(end)
	tz = strings.TrimSpace(tz)
	if start == "" && end == "" {
		return nil, nil
	}
	startMin, okStart := parseClockMinutes(start)
	endMin, okEnd := parseClockMinutes(end)
	if !okStart || !okEnd {
		return nil, fmt.Errorf("active_hours start and end must use HH:MM (00:00-23:59)")
	}
	if startMin == endMin {
		return nil, fmt.Errorf("active_hours start and end cannot be identical")
	}
	if tz != "" {
		if _, errLoc := time.LoadLocation(tz); errLoc != nil {
			return nil, fmt.Errorf("invalid active_hours timezone %q", tz)
		}
	}
	return &ActiveHoursPolicy{
		Start:    fmt.Sprintf("%02d:%02d", startMin/60, startMin%60),
		End:      fmt.Sprintf("%02d:%02d", endMin/60, endMin%60),
		Timezone: tz,
	}, nil
}

func parseClockMinutes(value string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, errH := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil {
		return 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// IsWithinActiveHours reports whether now falls inside policy. When false, nextStart
// gives the next time the window opens.
func IsWithinActiveHours(policy *ActiveHoursPolicy, now time.Time) (bool, time.Time) {
	if policy == nil {
		return true, time.Time{}
	}
	startMin, okStart := parseClockMinutes(policy.Start)
	endMin, okEnd := parseClockMinutes(policy.End)
	if !okStart || !okEnd || startMin == endMin {
		return true, time.Time{}
	}
	if now.IsZero() {
		now = time.Now()
	}
	loc := time.UTC
	if tz := strings.TrimSpace(policy.Timezone); tz != "" {
		if loaded, errLoc := time.LoadLocation(tz); errLoc == nil && loaded != nil {
			loc = loaded
		}
	}
	localNow := now.In(loc)
	nowMin := localNow.Hour()*60 + localNow.Minute()

	var active bool
	if startMin < endMin {
		active = nowMin >= startMin && nowMin < endMin
	} else {
		// Cross-midnight window, e.g. 22:00 -> 06:00.
		active = nowMin >= startMin || nowMin < endMin
	}
	if active {
		return true, time.Time{}
	}

	y, mo, d := localNow.Date()
	candidate := time.Date(y, mo, d, startMin/60, startMin%60, 0, 0, loc)
	if !candidate.After(localNow) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	return false, candidate.UTC()
}

// AuthActiveHours extracts the configured ActiveHoursPolicy from auth metadata/attributes.
func AuthActiveHours(auth *Auth) (*ActiveHoursPolicy, bool) {
	if auth == nil {
		return nil, false
	}
	if auth.Metadata != nil {
		if raw, exists := auth.Metadata["active_hours"]; exists && raw != nil {
			if policy, err := ParseActiveHours(raw); err == nil && policy != nil {
				return policy, true
			}
		}
	}
	if len(auth.Attributes) > 0 {
		if raw := strings.TrimSpace(auth.Attributes["active_hours"]); raw != "" {
			if policy, err := ParseActiveHours(raw); err == nil && policy != nil {
				return policy, true
			}
		}
	}
	return nil, false
}

// AuthMaxConcurrency extracts the positive per-auth concurrency cap (0 = unlimited).
func AuthMaxConcurrency(auth *Auth) int {
	return authPositiveIntLimit(auth, "max_concurrency")
}

// AuthMaxRPM extracts the positive per-auth requests-per-minute cap (0 = unlimited).
func AuthMaxRPM(auth *Auth) int {
	return authPositiveIntLimit(auth, "max_rpm")
}

func authPositiveIntLimit(auth *Auth, key string) int {
	if auth == nil {
		return 0
	}
	if len(auth.Attributes) > 0 {
		if raw := strings.TrimSpace(auth.Attributes[key]); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	if auth.Metadata != nil {
		if raw, exists := auth.Metadata[key]; exists && raw != nil {
			if parsed, ok := parseNonNegativeIntAny(raw); ok && parsed > 0 {
				return parsed
			}
		}
	}
	return 0
}

func parseNonNegativeIntAny(raw any) (int, bool) {
	switch v := raw.(type) {
	case int:
		return v, v >= 0
	case int64:
		return int(v), v >= 0
	case float64:
		if v < 0 || v != float64(int(v)) {
			return 0, false
		}
		return int(v), true
	case json.Number:
		n, err := v.Int64()
		if err != nil || n < 0 {
			return 0, false
		}
		return int(n), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 0 {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

// ValidateSubscriptionExpiresAt validates a manual subscription expiry value.
// Accepts RFC3339 or YYYY-MM-DD (interpreted as end-of-day UTC). Empty clears the override.
func ValidateSubscriptionExpiresAt(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if ts, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return ts.UTC().Format(time.RFC3339), nil
	}
	if ts, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return ts.UTC().Format(time.RFC3339), nil
	}
	if ts, err := time.Parse("2006-01-02", trimmed); err == nil {
		return ts.UTC().Format(time.RFC3339), nil
	}
	return "", fmt.Errorf("subscription_expires_at must be RFC3339 or YYYY-MM-DD")
}

// AuthSubscriptionExpiresAt resolves the effective subscription expiry and its source
// ("manual" for explicit override, "oauth" for Codex ID token claim, or "" when absent).
func AuthSubscriptionExpiresAt(auth *Auth) (string, string) {
	if auth == nil {
		return "", ""
	}
	if auth.Metadata != nil {
		if raw, ok := auth.Metadata["subscription_expires_at"].(string); ok {
			if normalized, err := ValidateSubscriptionExpiresAt(raw); err == nil && normalized != "" {
				return normalized, "manual"
			}
		}
	}
	if len(auth.Attributes) > 0 {
		if raw := strings.TrimSpace(auth.Attributes["subscription_expires_at"]); raw != "" {
			if normalized, err := ValidateSubscriptionExpiresAt(raw); err == nil && normalized != "" {
				return normalized, "manual"
			}
		}
	}
	if auth.Metadata != nil && strings.EqualFold(strings.TrimSpace(auth.Provider), "codex") {
		if idToken, ok := auth.Metadata["id_token"].(string); ok && strings.TrimSpace(idToken) != "" {
			if claims, err := codex.ParseJWTToken(strings.TrimSpace(idToken)); err == nil && claims != nil {
				if until := formatSubscriptionClaim(claims.CodexAuthInfo.ChatgptSubscriptionActiveUntil); until != "" {
					return until, "oauth"
				}
			}
		}
	}
	return "", ""
}

func formatSubscriptionClaim(raw any) string {
	switch v := raw.(type) {
	case string:
		if normalized, err := ValidateSubscriptionExpiresAt(v); err == nil {
			return normalized
		}
		return strings.TrimSpace(v)
	case float64:
		if v <= 0 {
			return ""
		}
		sec := int64(v)
		if sec >= 1_000_000_000_000 {
			return time.UnixMilli(sec).UTC().Format(time.RFC3339)
		}
		return time.Unix(sec, 0).UTC().Format(time.RFC3339)
	case int64:
		if v <= 0 {
			return ""
		}
		if v >= 1_000_000_000_000 {
			return time.UnixMilli(v).UTC().Format(time.RFC3339)
		}
		return time.Unix(v, 0).UTC().Format(time.RFC3339)
	case json.Number:
		if sec, err := v.Int64(); err == nil && sec > 0 {
			if sec >= 1_000_000_000_000 {
				return time.UnixMilli(sec).UTC().Format(time.RFC3339)
			}
			return time.Unix(sec, 0).UTC().Format(time.RFC3339)
		}
	}
	return ""
}

type authCapacityChecker interface {
	isAuthOverCapacity(auth *Auth, now time.Time) (bool, time.Time)
}

type authCapacityCheckerContextKey struct{}

func withAuthCapacityChecker(ctx context.Context, checker authCapacityChecker) context.Context {
	if ctx == nil || checker == nil {
		return ctx
	}
	return context.WithValue(ctx, authCapacityCheckerContextKey{}, checker)
}

func authCapacityCheckerFromContext(ctx context.Context) authCapacityChecker {
	if ctx == nil {
		return nil
	}
	checker, _ := ctx.Value(authCapacityCheckerContextKey{}).(authCapacityChecker)
	return checker
}

func (m *Manager) isAuthOverCapacity(auth *Auth, now time.Time) (bool, time.Time) {
	if m == nil || auth == nil {
		return false, time.Time{}
	}
	if maxConc := AuthMaxConcurrency(auth); maxConc > 0 && !m.HomeEnabled() {
		if m.InFlightCountForAuth(auth.ID) >= int64(maxConc) {
			return true, now.Add(5 * time.Second)
		}
	}
	if maxRPM := AuthMaxRPM(auth); maxRPM > 0 && m.rpmTracker != nil {
		count, recoverAt := m.rpmTracker.countAndNextRecover(auth.ID, maxRPM, now)
		if count >= maxRPM {
			if recoverAt.IsZero() || !recoverAt.After(now) {
				recoverAt = now.Add(time.Second)
			}
			return true, recoverAt
		}
	}
	return false, time.Time{}
}
