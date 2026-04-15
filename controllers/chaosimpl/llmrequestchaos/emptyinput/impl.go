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

package emptyinput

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

	payloads := make([][]byte, 0, 4)

	// 1. Empty string content
	req1 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: ""}},
	}
	data, _ := json.Marshal(req1)
	payloads = append(payloads, data)

	// 2. Whitespace only
	req2 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: " "}},
	}
	data, _ = json.Marshal(req2)
	payloads = append(payloads, data)

	// 3. Newline only
	req3 := requestutil.ChatRequest{
		Model:    model,
		Messages: []requestutil.ChatMessage{{Role: "user", Content: "\n"}},
	}
	data, _ = json.Marshal(req3)
	payloads = append(payloads, data)

	// 4. Empty user message with system prompt
	req4 := requestutil.ChatRequest{
		Model: model,
		Messages: []requestutil.ChatMessage{
			{Role: "system", Content: "Be helpful."},
			{Role: "user", Content: ""},
		},
	}
	data, _ = json.Marshal(req4)
	payloads = append(payloads, data)

	stream := chaos.Spec.Params["stream"] == "true"
	impl.Log.Info("injecting empty input requests",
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
		Log:    log.WithName("emptyinput"),
	}
}
