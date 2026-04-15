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

package multimodalfuzz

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

	// Multimodal fuzz payloads targeting vLLM multimodal handling bugs:
	// #5767, #6176, #7272, #10772, #8421
	// Uses multimodal content format with corrupt/edge-case images.
	payloads := [][]byte{
		// 1. Image URL with unreachable URL
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":[{"type":"text","text":"describe this image"},{"type":"image_url","image_url":{"url":"http://192.0.2.1/nonexistent.png"}}]}]}`, model)),
		// 2. Base64 image with truncated data
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}]}`, model)),
		// 3. Base64 image with wrong media type header
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/webp;base64,iVBORw0KGgo="}}]}]}`, model)),
		// 4. Multiple images when model may expect one
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":[{"type":"text","text":"compare"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}},{"type":"image_url","image_url":{"url":"data:image/png;base64,BBBB"}}]}]}`, model)),
		// 5. Image with 1x1 pixel (minimal valid PNG)
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="}}]}]}`, model)),
		// 6. Image with extremely large declared dimensions (corrupt header)
		[]byte(fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAD6AAAA+gCAYAAABn"}}]}]}`, model)),
	}

	stream := chaos.Spec.Params["stream"] == "true"
	impl.Log.Info("injecting multimodal fuzz requests",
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
		Log:    log.WithName("multimodalfuzz"),
	}
}
