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

package v1alpha1

import (
	"encoding/json"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +kubebuilder:object:root=true
// +kubebuilder:printcolumn:name="action",type=string,JSONPath=`.spec.action`
// +kubebuilder:printcolumn:name="duration",type=string,JSONPath=`.spec.duration`
// +chaos-mesh:experiment
// +genclient

// LLMRequestChaos is the Schema for the llmrequestchaos API
type LLMRequestChaos struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   LLMRequestChaosSpec   `json:"spec"`
	Status LLMRequestChaosStatus `json:"status,omitempty"`
}

var _ InnerObjectWithSelector = (*LLMRequestChaos)(nil)
var _ InnerObject = (*LLMRequestChaos)(nil)

// LLMRequestChaosAction represents the type of adversarial request to send.
type LLMRequestChaosAction string

const (
	UnicodeEdgeCase LLMRequestChaosAction = "unicode-edge-case"
	MalformedPrompt LLMRequestChaosAction = "malformed-prompt"
	MultimodalFuzz  LLMRequestChaosAction = "multimodal-fuzz"
	FormatStress    LLMRequestChaosAction = "format-stress"
	MaxLengthInput  LLMRequestChaosAction = "max-length-input"
	EmptyInput      LLMRequestChaosAction = "empty-input"
)

// LLMRequestChaosSpec is the content of the specification for an LLMRequestChaos
type LLMRequestChaosSpec struct {
	// Action defines the adversarial request type.
	// +kubebuilder:validation:Enum=unicode-edge-case;malformed-prompt;multimodal-fuzz;format-stress;max-length-input;empty-input
	Action LLMRequestChaosAction `json:"action"`

	// Duration represents the duration of the chaos action.
	// +optional
	Duration *string `json:"duration,omitempty" webhook:"Duration"`

	// Model is the model name to include in the request payload (e.g. "meta-llama/Llama-3-8B-Instruct").
	// +optional
	Model string `json:"model,omitempty"`

	// Rate is the number of adversarial requests per second. 0 means send once (one-shot).
	// +optional
	// +kubebuilder:default=0
	Rate int `json:"rate,omitempty"`

	// Params holds action-specific parameters (e.g. {"max_tokens": "100000"} for max-length-input).
	// +optional
	Params map[string]string `json:"params,omitempty"`

	LLMEndpointSelector `json:",inline"`

	// RemoteCluster represents the remote cluster where the chaos will be deployed
	// +optional
	RemoteCluster string `json:"remoteCluster,omitempty"`
}

// LLMRequestChaosStatus represents the status of an LLMRequestChaos
type LLMRequestChaosStatus struct {
	ChaosStatus `json:",inline"`
}

// LLMEndpointSelector selects the target LLM inference endpoint.
type LLMEndpointSelector struct {
	// Target is the Kubernetes service name or IP of the LLM inference endpoint.
	Target string `json:"target"`

	// Port is the port of the LLM inference service.
	// +kubebuilder:default=8000
	Port int32 `json:"port,omitempty"`
}

func (selector *LLMEndpointSelector) Id() string {
	j, _ := json.Marshal(selector)
	return string(j)
}

func (obj *LLMRequestChaos) GetSelectorSpecs() map[string]interface{} {
	return map[string]interface{}{
		".": &obj.Spec.LLMEndpointSelector,
	}
}
