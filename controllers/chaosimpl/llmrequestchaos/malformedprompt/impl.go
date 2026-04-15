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

package malformedprompt

import (
	"context"
	"encoding/json"
	"fmt"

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

	// Malformed request payloads targeting vLLM request parsing bugs:
	// #525, #4339, #4507, #4795
	// These are raw JSON bytes — some intentionally malformed.
	payloads := [][]byte{
		// 1. Empty messages array
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[]}`, model)),
		// 2. Missing content field
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user"}]}`, model)),
		// 3. Wrong type for messages (string instead of array)
		[]byte(fmt.Sprintf(`{"model":"%s","messages":"not an array"}`, model)),
		// 4. Conflicting params: response_format + guided_json
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"json"},"guided_json":"{}"}`, model)),
		// 5. Missing messages entirely
		[]byte(fmt.Sprintf(`{"model":"%s"}`, model)),
		// 6. Invalid role
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"invalid","content":"hi"}]}`, model)),
		// 7. Invalid n value
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":"hi"}],"n":-1}`, model)),
	}

	stream := chaos.Spec.Params["stream"] == "true"
	impl.Log.Info("injecting malformed prompt requests",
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
		Log:    log.WithName("malformedprompt"),
	}
}
