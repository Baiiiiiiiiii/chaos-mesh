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

package maxlengthinput

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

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

	repetitions := 100000
	if v, ok := chaos.Spec.Params["repetitions"]; ok {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			repetitions = parsed
		}
	}

	payloads := make([][]byte, 0, 3)

	// 1. Prompt with many repeated tokens (exceeds most max_model_len)
	longPrompt := strings.Repeat("hello ", repetitions)
	req1 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: longPrompt}},
	}
	data, _ := json.Marshal(req1)
	payloads = append(payloads, data)

	// 2. Single message with ~1MB of text
	megabyteText := strings.Repeat("A", 1024*1024)
	req2 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: megabyteText}},
	}
	data, _ = json.Marshal(req2)
	payloads = append(payloads, data)

	// 3. Extremely long system prompt + short user message
	longSystem := strings.Repeat("You are a helpful assistant. ", repetitions/10)
	req3 := requestutil.ChatRequest{
		Model: model,
		Messages: []requestutil.ChatMessage{
			{Role: "system", Content: longSystem},
			{Role: "user", Content: "hi"},
		},
	}
	data, _ = json.Marshal(req3)
	payloads = append(payloads, data)

	stream := chaos.Spec.Params["stream"] == "true"
	impl.Log.Info("injecting max length input requests",
		"endpoint", endpoint,
		"payloadCount", len(payloads),
		"repetitions", repetitions,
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
		Log:    log.WithName("maxlengthinput"),
	}
}
