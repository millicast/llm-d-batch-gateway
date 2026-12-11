/*
Copyright 2026 The llm-d Authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package semaphore

import (
	"math"
	"sync"
	"time"

	"github.com/go-logr/logr"

	"github.com/llm-d/llm-d-batch-gateway/internal/util/logging"
)

// AIMDConfig holds parameters for the AIMD controller.
type AIMDConfig struct {
	// MinLimit is the floor for the concurrency limit.
	MinLimit int
	// MaxLimit is the ceiling for the concurrency limit.
	MaxLimit int
	// BackoffFactor is the multiplicative decrease factor applied on 429.
	// Must be in (0, 1). Typical value: 0.5.
	BackoffFactor float64
	// AdditiveIncrease is how many slots to add per successful window.
	AdditiveIncrease int
	// HookController turns on the 429-share controller (see ApplyHookShare).
	HookController bool
	// HookHoldShare is the 429 share at or above which successes stop counting.
	HookHoldShare float64
	// HookCutShare is the 429 share at or above which the limit is cut.
	HookCutShare float64
	// HookCutEvery is the minimum time between two cuts by the 429 share.
	HookCutEvery time.Duration
}

// AIMDController implements Additive Increase / Multiplicative Decrease
// concurrency control. It tracks successes and rate-limit signals, adjusting
// the concurrency limit via a caller-provided callback.
//
// A "window" equals the current limit: after `limit` consecutive successes
// the limit increases by AdditiveIncrease. A rate-limit signal resets the
// success count and cuts the limit by BackoffFactor, but only one cut is
// applied per window: after a cut to L, the next L-1 results (successes and
// rate-limit signals alike) cannot cut again, and the L-th result may.
//
// setFn is called outside the controller mutex to avoid lock-ordering issues
// with the semaphore's own mutex. This means concurrent RecordSuccess and
// RecordRateLimit calls may interleave their setFn invocations, causing the
// semaphore's limit to temporarily diverge from c.limit. The divergence is
// corrected by the next setFn call. This eventual consistency is acceptable
// for AIMD's approximate control semantics.
type AIMDController struct {
	mu           sync.Mutex
	cfg          AIMDConfig
	limit        int
	successCount int
	// sinceCut counts the results since the last applied cut; window is the
	// limit that cut set (0 before any cut, so the first cut is always applied).
	sinceCut    int
	window      int
	lastHookCut time.Time
	setFn       func(int)
	logger      logr.Logger
}

// NewAIMDController creates a controller that calls setFn whenever the
// concurrency limit changes. initialLimit is clamped to [MinLimit, MaxLimit].
func NewAIMDController(cfg AIMDConfig, initialLimit int, setFn func(int), logger logr.Logger) *AIMDController {
	limit := clamp(initialLimit, cfg.MinLimit, cfg.MaxLimit)
	c := &AIMDController{
		cfg:    cfg,
		limit:  limit,
		setFn:  setFn,
		logger: logger,
	}
	// Ensure the semaphore matches the clamped limit from the start.
	if limit != initialLimit {
		logger.V(logging.INFO).Info("AIMD initial clamp", "requested", initialLimit, "clamped", limit)
		setFn(limit)
	}
	return c
}

// RecordSuccess records a successful request. After `limit` consecutive
// successes (one full window), the limit increases by AdditiveIncrease.
func (c *AIMDController) RecordSuccess() {
	newLimit := c.computeSuccessLimit()
	if newLimit > 0 {
		c.setFn(newLimit)
	}
}

func (c *AIMDController) computeSuccessLimit() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sinceCut++
	c.successCount++
	if c.successCount >= c.limit {
		oldLimit := c.limit
		c.limit = min(c.limit+c.cfg.AdditiveIncrease, c.cfg.MaxLimit)
		c.successCount = 0
		if c.limit != oldLimit {
			c.logger.V(logging.INFO).Info("AIMD increase", "old", oldLimit, "new", c.limit)
			return c.limit
		}
	}
	return 0
}

// RecordRateLimit records a rate-limit or overload signal and reports whether
// the cut was applied. The success counter is reset. The limit is cut by
// BackoffFactor unless fewer results than the current window (the limit the
// last cut set) have been recorded since that cut, in which case the cut is
// held and false is returned. A cut at MinLimit is applied and opens a window
// even though the limit does not change. The reason parameter (e.g. "429",
// "5xx", "capacity_retry") is included in the log for diagnostics.
func (c *AIMDController) RecordRateLimit(reason string) bool {
	newLimit, applied := c.computeBackoffLimit(reason)
	if newLimit > 0 {
		c.setFn(newLimit)
	}
	return applied
}

func (c *AIMDController) computeBackoffLimit(reason string) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sinceCut++
	c.successCount = 0
	if c.sinceCut < c.window {
		c.logger.V(logging.DEBUG).Info("AIMD cut held by window", "limit", c.limit, "sinceCut", c.sinceCut, "window", c.window, "reason", reason)
		return 0, false
	}

	oldLimit := c.limit
	c.limit = max(c.cfg.MinLimit, int(math.Floor(float64(c.limit)*c.cfg.BackoffFactor)))
	c.sinceCut = 0
	c.window = c.limit
	if c.limit != oldLimit {
		c.logger.V(logging.INFO).Info("AIMD decrease", "old", oldLimit, "new", c.limit, "reason", reason)
		return c.limit, true
	}
	return 0, true
}

// RecordRetriedSuccess records a success that needed a capacity retry: it uses
// up a window place, cuts nothing and does not count toward an increase. It
// resets the success count, unless the 429-share controller is on, which
// carries that signal itself.
func (c *AIMDController) RecordRetriedSuccess() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sinceCut++
	if !c.cfg.HookController {
		c.successCount = 0
	}
}

// ApplyHookShare applies the 429-share controller to the share of tries that
// got a 429 over the recent span, and reports whether it cut the limit.
// At or above HookCutShare it cuts by BackoffFactor, paced by time only
// (HookCutEvery since its last cut, not held by the window), resets the
// success count and opens a window. Paced out, or at or above HookHoldShare,
// it resets the success count. Below HookHoldShare it does nothing.
func (c *AIMDController) ApplyHookShare(share float64, now time.Time) bool {
	newLimit, cut := c.computeHookLimit(share, now)
	if newLimit > 0 {
		c.setFn(newLimit)
	}
	return cut
}

func (c *AIMDController) computeHookLimit(share float64, now time.Time) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch {
	case share >= c.cfg.HookCutShare:
		c.successCount = 0
		if !c.lastHookCut.IsZero() && now.Sub(c.lastHookCut) < c.cfg.HookCutEvery {
			return 0, false
		}
		oldLimit := c.limit
		c.limit = max(c.cfg.MinLimit, int(math.Floor(float64(c.limit)*c.cfg.BackoffFactor)))
		c.sinceCut = 0
		c.window = c.limit
		c.lastHookCut = now
		if c.limit != oldLimit {
			c.logger.V(logging.INFO).Info("AIMD decrease", "old", oldLimit, "new", c.limit, "reason", "hook_share", "share", share)
			return c.limit, true
		}
		return 0, true
	case share >= c.cfg.HookHoldShare:
		c.successCount = 0
	}
	return 0, false
}

// Limit returns the current concurrency limit.
func (c *AIMDController) Limit() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.limit
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
