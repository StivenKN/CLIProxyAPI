package cliproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	claudeauth "github.com/router-for-me/CLIProxyAPI/v8/internal/auth/claude"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

const (
	claudeUsageFirstPoll = 15 * time.Second
	// The loop wakes every claudeUsageTick to prime idle windows, but polls a
	// credential at most every claudeUsagePollEvery: weekly resets move once a
	// week, and the usage endpoint has a strict per-credential rate limit
	// (shared with the management panel). Failures retry after
	// claudeUsageRetryAfter.
	claudeUsageTick       = 30 * time.Minute
	claudeUsagePollEvery  = 6 * time.Hour
	claudeUsageRetryAfter = 30 * time.Minute
	// Credentials whose signals are younger than claudeUsageFreshFor are not
	// polled: serving traffic keeps them fresh from response headers.
	claudeUsageFreshFor = 30 * time.Minute
	// claudeUsageRequestTimeout bounds a background probe so one stalled
	// request cannot stop later polls. No client request waits on it.
	claudeUsageRequestTimeout = 30 * time.Second
)

// claudeUsageWindow is one window of the /api/oauth/usage response.
// Utilization is a percentage (0-100).
type claudeUsageWindow struct {
	Utilization float64 `json:"utilization"`
	ResetsAt    *string `json:"resets_at"`
}

type claudeUsageResponse struct {
	FiveHour *claudeUsageWindow `json:"five_hour"`
	SevenDay *claudeUsageWindow `json:"seven_day"`
}

// runClaudeUsagePoller keeps the reset-first routing strategy informed. While
// that strategy is active it polls the usage of each Claude OAuth credential
// that isn't serving traffic, at most every claudeUsagePollEvery, recording its
// 5-hour and weekly windows. It then
// primes idle 5-hour windows of Claude and Codex credentials (see
// primeQuotaWindows).
func (s *Service) runClaudeUsagePoller(ctx context.Context) {
	timer := time.NewTimer(claudeUsageFirstPoll)
	defer timer.Stop()
	// nextPollAt holds when each credential is due for a poll, failing which
	// credentials' last poll failed, and primedUntil the hold after a prime.
	// Only this goroutine touches them.
	nextPollAt := make(map[string]time.Time)
	failing := make(map[string]bool)
	primedUntil := make(map[string]time.Time)
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if s.resetFirstRoutingActive() {
				s.pollClaudeUsage(ctx, nextPollAt, failing)
				s.primeQuotaWindows(ctx, primedUntil)
			}
			timer.Reset(claudeUsageTick)
		}
	}
}

func (s *Service) resetFirstRoutingActive() bool {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg != nil && normalizedRoutingRuntimeState(s.cfg).strategy == "reset-first"
}

// pollClaudeUsage logs a credential's first failed poll at Warn and repeats
// at Debug until a poll succeeds again.
func (s *Service) pollClaudeUsage(ctx context.Context, nextPollAt map[string]time.Time, failing map[string]bool) {
	if s.coreManager == nil {
		return
	}
	for _, auth := range s.coreManager.List() {
		now := time.Now()
		if !isPollableClaudeAuth(auth) || now.Before(nextPollAt[auth.ID]) {
			continue
		}
		if observedAt := auth.Quota.ObservedAt; !observedAt.IsZero() && now.Sub(observedAt) < claudeUsageFreshFor {
			continue
		}
		usage, errFetch := s.fetchClaudeUsage(ctx, auth)
		if errFetch != nil {
			nextPollAt[auth.ID] = now.Add(claudeUsageRetryAfter)
			entry := log.WithField("auth_id", auth.ID)
			if failing[auth.ID] {
				entry.Debugf("claude usage poll failed, retrying in %s: %v", claudeUsageRetryAfter, errFetch)
			} else {
				failing[auth.ID] = true
				entry.Warnf("claude usage poll failed, retrying in %s: %v", claudeUsageRetryAfter, errFetch)
			}
			continue
		}
		delete(failing, auth.ID)
		nextPollAt[auth.ID] = now.Add(claudeUsagePollEvery)
		s.coreManager.ObserveQuotaHeaders(ctx, auth.ID, claudeUsageHeaders(usage))
	}
}

func isPollableClaudeAuth(auth *coreauth.Auth) bool {
	return auth != nil &&
		strings.EqualFold(auth.Provider, "claude") &&
		auth.AuthKind() == coreauth.AuthKindOAuth &&
		!auth.Disabled &&
		auth.Status != coreauth.StatusDisabled &&
		claudeAccessToken(auth) != ""
}

func claudeAccessToken(auth *coreauth.Auth) string {
	token, _ := auth.Metadata["access_token"].(string)
	return strings.TrimSpace(token)
}

// fetchClaudeUsage reads a credential's usage windows through the same
// Claude Code-shaped OAuth client the proxy uses for token refresh and profile
// lookups, so the poll doesn't present a different TLS and header fingerprint.
func (s *Service) fetchClaudeUsage(ctx context.Context, auth *coreauth.Auth) (claudeUsageResponse, error) {
	var usage claudeUsageResponse
	s.cfgMu.RLock()
	cfg := s.cfg
	s.cfgMu.RUnlock()

	reqCtx, cancel := context.WithTimeout(ctx, claudeUsageRequestTimeout)
	defer cancel()
	body, errFetch := claudeauth.NewClaudeAuthWithProxyURL(cfg, auth.ProxyURL).FetchOAuthUsage(reqCtx, claudeAccessToken(auth))
	if errFetch != nil {
		return usage, errFetch
	}
	if errDecode := json.Unmarshal(body, &usage); errDecode != nil {
		return usage, fmt.Errorf("decode usage: %w", errDecode)
	}
	return usage, nil
}

// claudeUsageHeaders renders the 5-hour and weekly windows as the unified
// rate-limit headers Claude returns on messages responses.
func claudeUsageHeaders(usage claudeUsageResponse) http.Header {
	headers := http.Header{}
	setClaudeUsageWindowHeaders(headers, "5h", usage.FiveHour)
	setClaudeUsageWindowHeaders(headers, "7d", usage.SevenDay)
	return headers
}

func setClaudeUsageWindowHeaders(headers http.Header, window string, usage *claudeUsageWindow) {
	if usage == nil || math.IsNaN(usage.Utilization) || math.IsInf(usage.Utilization, 0) {
		return
	}
	prefix := "Anthropic-Ratelimit-Unified-" + window + "-"
	fraction := usage.Utilization / 100
	headers.Set(prefix+"Utilization", strconv.FormatFloat(fraction, 'f', -1, 64))
	status := "allowed"
	if fraction >= 1 {
		status = "rejected"
	}
	headers.Set(prefix+"Status", status)
	if usage.ResetsAt == nil {
		return
	}
	if resetAt, errParse := time.Parse(time.RFC3339, strings.TrimSpace(*usage.ResetsAt)); errParse == nil {
		headers.Set(prefix+"Reset", strconv.FormatInt(resetAt.Unix(), 10))
	}
}
