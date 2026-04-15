// Copyright 2024 Chaos Mesh Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package formatstress

import (
	"context"
	"encoding/json"

	"github.com/go-logr/logr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/llmrequestchaos/requestutil"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
)

var _ impltypes.ChaosImpl = (*Impl)(nil)

type Impl struct {
	client.Client
	Log logr.Logger
}

func (impl *Impl) Apply(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	chaos := obj.(*v1alpha1.LLMRequestChaos)

	var selector v1alpha1.LLMEndpointSelector
	if err := json.Unmarshal([]byte(records[index].Id), &selector); err != nil {
		return v1alpha1.NotInjected, err
	}

	endpoint := requestutil.BuildEndpoint(selector)
	model := chaos.Spec.Model
	if model == "" {
		model = "default"
	}

	// Format stress payloads targeting vLLM output formatting bugs:
	// #5334, #9019, #10395
	boolTrue := true
	topLogprobs := 20
	maxTokens1 := 1
	temp0 := 0.0
	topP0 := 0.0

	payloads := make([][]byte, 0, 6)

	// 1. High logprobs count
	req1 := requestutil.ChatRequest{
		Model:       model,
		Messages:    []requestutil.ChatMessage{{Role: "user", Content: "hello"}},
		Logprobs:    &boolTrue,
		TopLogprobs: &topLogprobs,
	}
	data, _ := json.Marshal(req1)
	payloads = append(payloads, data)

	// 2. Minimal output (max_tokens=1)
	req2 := requestutil.ChatRequest{
		Model:     model,
		Messages:  []requestutil.ChatMessage{{Role: "user", Content: "hello"}},
		MaxTokens: &maxTokens1,
	}
	data, _ = json.Marshal(req2)
	payloads = append(payloads, data)

	// 3. Many stop sequences
	req3 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: "hello"}},
		Stop:     []string{"a", "e", "i", "o", "u"},
	}
	data, _ = json.Marshal(req3)
	payloads = append(payloads, data)

	// 4. JSON mode
	req4 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: "Return a JSON object with key 'name'"}},
		Extra:    map[string]interface{}{"response_format": map[string]string{"type": "json_object"}},
	}
	data, _ = json.Marshal(req4)
	payloads = append(payloads, data)

	// 5. Degenerate sampling (temperature=0, top_p=0)
	req5 := requestutil.ChatRequest{
		Model:       model,
		Messages:    []requestutil.ChatMessage{{Role: "user", Content: "hello"}},
		Temperature: &temp0,
		Extra:       map[string]interface{}{"top_p": topP0},
	}
	data, _ = json.Marshal(req5)
	payloads = append(payloads, data)

	// 6. Extreme penalties
	req6 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: "hello"}},
		Extra:    map[string]interface{}{"presence_penalty": 2.0, "frequency_penalty": 2.0},
	}
	data, _ = json.Marshal(req6)
	payloads = append(payloads, data)

	stream := chaos.Spec.Params["stream"] == "true"
	impl.Log.Info("injecting format stress requests",
		"endpoint", endpoint,
		"payloadCount", len(payloads),
		"stream", stream,
	)

	requestutil.SendPayloadsWithMode(ctx, endpoint, payloads, stream, impl.Log)
	return v1alpha1.Injected, nil
}

func (impl *Impl) Recover(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	return v1alpha1.NotInjected, nil
}

func NewImpl(c client.Client, log logr.Logger) *Impl {
	return &Impl{
		Client: c,
		Log:    log.WithName("formatstress"),
	}
}
