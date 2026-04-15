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

package unicodeedgecase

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

	// Adversarial unicode payloads targeting vLLM tokenization bugs:
	// #6322 (CJK), #5440 (special tokens), #7349 (encoding), #9059 (mixed encoding)
	prompts := []string{
		"测试中文 🎉 مرحبا",                                                          // CJK + emoji + RTL
		"\u200b\u200c\u200d\ufeff",                                                 // zero-width chars (ZWJ, ZWNJ, BOM)
		"\U0001f468\u200d\U0001f469\u200d\U0001f467\u200d\U0001f466",               // family emoji (ZWJ sequence)
		"test\x00null\x01control\x02chars",                                         // control characters
		"\xed\xa0\x80", // invalid UTF-8 (surrogate range as raw bytes)
		"A\u0308\u0301",                                                             // combining diacritical marks
		"\u202eRTL override\u202c",                                                  // RTL override
		"\u169b\u1688\u1691\u168b\u169c",                                            // Ogham (rare script)
		"\U00010000\U0001D11E\U0001F600",                                            // supplementary plane chars
	}

	payloads := make([][]byte, 0, len(prompts))
	for _, prompt := range prompts {
		req := requestutil.ChatRequest{
			Model:    model,
			Messages: []requestutil.ChatMessage{{Role: "user", Content: prompt}},
		}
		data, _ := json.Marshal(req)
		payloads = append(payloads, data)
	}

	stream := chaos.Spec.Params["stream"] == "true"
	impl.Log.Info("injecting unicode edge case requests",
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
		Log:    log.WithName("unicodeedgecase"),
	}
}
