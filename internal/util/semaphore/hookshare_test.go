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

import "testing"

func TestHookShare(t *testing.T) {
	t.Run("no tries is a share of 0", func(t *testing.T) {
		h := NewHookShare(5)
		if got := h.Observe(0, 0); got != 0 {
			t.Fatalf("Observe(0, 0) = %v, want 0", got)
		}
	})

	t.Run("the first tick counts from 0 and old ticks roll out", func(t *testing.T) {
		h := NewHookShare(5)
		if got := h.Observe(10, 1); got != 0.1 {
			t.Fatalf("first tick = %v, want 0.1", got)
		}
		tries := int64(10)
		for i := 2; i <= 5; i++ {
			tries += 10
			got := h.Observe(tries, 1)
			if i == 5 && got != 0.02 {
				t.Fatalf("tick 5 = %v, want 0.02", got)
			}
		}
		tries += 10
		if got := h.Observe(tries, 1); got != 0 {
			t.Fatalf("tick 6 = %v, want 0 (the refused try left the span)", got)
		}
	})
}
