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

package worker

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"

	"github.com/llm-d/llm-d-batch-gateway/internal/processor/config"
	"github.com/llm-d/llm-d-batch-gateway/internal/util/ptr"
	"github.com/llm-d/llm-d-batch-gateway/pkg/clients/inference"
)

type tryCountingClient struct {
	fakeInferenceClient
	tries, refused int64
}

func (c *tryCountingClient) TryCounts() (int64, int64) { return c.tries, c.refused }

func TestInitConcurrencyControls_HookController(t *testing.T) {
	newProcessorLogged := func(t *testing.T, client inference.InferenceClient, hook bool, logger logr.Logger) *Processor {
		t.Helper()
		cfg := config.NewConfig()
		cfg.Concurrency.AIMD.HookController = hook
		cfg.Concurrency.AIMD.Min = 1
		p := &Processor{cfg: cfg, inference: inference.NewSingleClientResolver(client)}
		if err := p.initConcurrencyControls(logger, func() {}); err != nil {
			t.Fatalf("initConcurrencyControls: %v", err)
		}
		return p
	}
	newProcessor := func(t *testing.T, client inference.InferenceClient, hook bool) *Processor {
		t.Helper()
		return newProcessorLogged(t, client, hook, testLogger(t))
	}

	t.Run("a client that counts tries gets a hook, one that cannot does not and is warned of", func(t *testing.T) {
		const warning = "hook_controller is on, but this endpoint's client cannot count its tries"
		warnings := func(t *testing.T, client inference.InferenceClient, hook bool) (*Processor, []string) {
			t.Helper()
			var got []string
			logger := funcr.New(func(prefix, args string) {
				if strings.Contains(args, warning) {
					got = append(got, args)
				}
			}, funcr.Options{})
			return newProcessorLogged(t, client, hook, logger), got
		}

		counting := &tryCountingClient{}
		if p, w := warnings(t, counting, true); !p.hasHooks() || len(w) != 0 {
			t.Fatalf("counting client: hasHooks() = %v, warnings %q; want true, none", p.hasHooks(), w)
		}
		p, w := warnings(t, &fakeInferenceClient{}, true)
		if p.hasHooks() {
			t.Fatal("hasHooks() = true for a client without TryCounts, want false")
		}
		if len(w) != 1 || !strings.Contains(w[0], `"endpoint"="test"`) {
			t.Fatalf("warnings = %q, want one naming endpoint \"test\"", w)
		}
		if p, w := warnings(t, counting, false); p.hasHooks() || len(w) != 0 {
			t.Fatalf("controller off: hasHooks() = %v, warnings %q; want false, none", p.hasHooks(), w)
		}
	})

	t.Run("a tick at the cut share cuts the endpoint's limit", func(t *testing.T) {
		client := &tryCountingClient{}
		p := newProcessor(t, client, true)
		ep := p.endpointLimits[client]
		start := ep.aimd.Limit()
		t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

		client.tries, client.refused = 100, 3
		p.hookTickAll(t0)
		if got := ep.aimd.Limit(); got != start {
			t.Fatalf("Limit() = %d after a 3%% share, want %d", got, start)
		}

		client.tries, client.refused = 130, 40
		p.hookTickAll(t0.Add(time.Second))
		want := start / 2
		if got := ep.aimd.Limit(); got != want {
			t.Fatalf("aimd Limit() = %d, want %d", got, want)
		}
		if got := ep.sem.Limit(); got != want {
			t.Fatalf("semaphore Limit() = %d, want %d", got, want)
		}
	})

	t.Run("the ticker stops when its context is done", func(t *testing.T) {
		p := newProcessor(t, &tryCountingClient{}, true)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			p.runHookTicker(ctx)
			close(done)
		}()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("runHookTicker did not return after cancel")
		}
	})
}

func TestInitConcurrencyControls_PerModelLimits(t *testing.T) {
	cfg := config.NewConfig()
	cfg.DispatchMode = config.DispatchModeSync
	cfg.Concurrency.Global = 1000
	cfg.Concurrency.PerEndpoint = 100
	cfg.Concurrency.AIMD.Min = 5
	cfg.Concurrency.AIMD.BackoffFactor = 0.5
	gateway := func(gw config.ModelGatewayConfig) config.ModelGatewayConfig {
		gw.URL = "http://llm-d:8000"
		gw.RequestTimeout = ptr.To(time.Minute)
		gw.MaxRetries = ptr.To(0)
		gw.InitialBackoff = ptr.To(time.Second)
		gw.MaxBackoff = ptr.To(time.Second)
		return gw
	}
	cfg.ModelGateways = map[string]config.ModelGatewayConfig{
		"qwen": gateway(config.ModelGatewayConfig{
			PerEndpoint: ptr.To(135),
			AIMD:        &config.AIMDOverrides{HookController: ptr.To(true)},
		}),
		"ming": gateway(config.ModelGatewayConfig{
			PerEndpoint: ptr.To(6),
			AIMD:        &config.AIMDOverrides{Min: ptr.To(1)},
		}),
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	resolved, err := config.ResolveModelGateways(cfg)
	if err != nil {
		t.Fatalf("ResolveModelGateways: %v", err)
	}
	resolver, err := inference.NewPerModelResolver(resolved.PerModel, testLogger(t))
	if err != nil {
		t.Fatalf("NewPerModelResolver: %v", err)
	}
	defer func() { _ = resolver.Close() }()

	p := &Processor{cfg: cfg, inference: resolver}
	if err := p.initConcurrencyControls(testLogger(t), func() {}); err != nil {
		t.Fatalf("initConcurrencyControls: %v", err)
	}
	if got := len(p.endpointLimits); got != 2 {
		t.Fatalf("len(endpointLimits) = %d, want 2", got)
	}

	tests := []struct {
		model     string
		wantLabel string
		wantLimit int
		wantHook  bool
	}{
		{model: "qwen", wantLabel: "http://llm-d:8000#qwen", wantLimit: 135, wantHook: true},
		{model: "ming", wantLabel: "http://llm-d:8000#ming", wantLimit: 6},
	}
	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			ep := p.endpointLimits[resolver.ClientFor(tt.model)]
			if ep == nil {
				t.Fatal("no endpoint limit for the model's client")
			}
			if ep.label != tt.wantLabel {
				t.Fatalf("label = %q, want %q", ep.label, tt.wantLabel)
			}
			if got := ep.sem.Limit(); got != tt.wantLimit {
				t.Fatalf("semaphore limit = %d, want %d", got, tt.wantLimit)
			}
			if got := ep.aimd.Limit(); got != tt.wantLimit {
				t.Fatalf("aimd limit = %d, want %d", got, tt.wantLimit)
			}
			if got := ep.hook != nil; got != tt.wantHook {
				t.Fatalf("has hook = %v, want %v", got, tt.wantHook)
			}
		})
	}

	ming := p.endpointLimits[resolver.ClientFor("ming")]
	ming.aimd.RecordRateLimit("429")
	if got := ming.aimd.Limit(); got != 3 {
		t.Fatalf("ming limit after a cut = %d, want 3 (its own min 1, not the global 5)", got)
	}
}
