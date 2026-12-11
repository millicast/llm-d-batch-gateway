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

// HookShare tracks the share of tries that got a 429 over the last span
// observations. It is fed the running totals once per tick and keeps the
// per-tick deltas in a ring. It is not safe for concurrent use: one ticker
// goroutine owns it.
type HookShare struct {
	tries, refused []int64
	next           int
	filled         int
	lastTries      int64
	lastRefused    int64
}

// NewHookShare returns a HookShare over the last span observations.
func NewHookShare(span int) *HookShare {
	span = max(span, 1)
	return &HookShare{
		tries:   make([]int64, span),
		refused: make([]int64, span),
	}
}

// Observe records the running totals and returns the share of tries that got a
// 429 over the last span observations (0 when there were no tries). The totals
// are counted from 0, so the first call counts everything seen so far.
func (h *HookShare) Observe(totalTries, totalRefused int64) float64 {
	h.tries[h.next] = totalTries - h.lastTries
	h.refused[h.next] = totalRefused - h.lastRefused
	h.lastTries, h.lastRefused = totalTries, totalRefused
	h.next = (h.next + 1) % len(h.tries)
	h.filled = min(h.filled+1, len(h.tries))

	var tries, refused int64
	for i := range h.filled {
		tries += h.tries[i]
		refused += h.refused[i]
	}
	if tries == 0 {
		return 0
	}
	return float64(refused) / float64(tries)
}
