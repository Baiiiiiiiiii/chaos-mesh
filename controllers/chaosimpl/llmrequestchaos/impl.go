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

package llmrequestchaos

import (
	"go.uber.org/fx"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/action"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/llmrequestchaos/emptyinput"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/llmrequestchaos/formatstress"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/llmrequestchaos/malformedprompt"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/llmrequestchaos/maxlengthinput"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/llmrequestchaos/multimodalfuzz"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/llmrequestchaos/unicodeedgecase"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
)

type Impl struct {
	fx.In

	UnicodeEdgeCase *unicodeedgecase.Impl `action:"unicode-edge-case"`
	MalformedPrompt *malformedprompt.Impl `action:"malformed-prompt"`
	MultimodalFuzz  *multimodalfuzz.Impl  `action:"multimodal-fuzz"`
	FormatStress    *formatstress.Impl    `action:"format-stress"`
	MaxLengthInput  *maxlengthinput.Impl  `action:"max-length-input"`
	EmptyInput      *emptyinput.Impl      `action:"empty-input"`
}

func NewImpl(impl Impl) *types.ChaosImplPair {
	delegate := action.NewMultiplexer(&impl)
	return &types.ChaosImplPair{
		Name:   "llmrequestchaos",
		Object: &v1alpha1.LLMRequestChaos{},
		Impl:   &delegate,
	}
}

var Module = fx.Provide(
	fx.Annotated{
		Group:  "impl",
		Target: NewImpl,
	},
	unicodeedgecase.NewImpl,
	malformedprompt.NewImpl,
	multimodalfuzz.NewImpl,
	formatstress.NewImpl,
	maxlengthinput.NewImpl,
	emptyinput.NewImpl,
)
