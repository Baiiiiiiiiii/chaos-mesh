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

package requestutil

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-logr/logr"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

// AdversarialHTTPClientTimeout is the HTTP client timeout for POST /v1/chat/completions.
// Traffic via Gateway → InferencePool → EPP → CPU vLLM often exceeds 30s; keep this high enough for slow completions.
const AdversarialHTTPClientTimeout = 300 * time.Second

// ChatMessage represents an OpenAI chat message.
type ChatMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"` // string or multimodal content array
}

// ChatRequest represents an OpenAI-compatible /v1/chat/completions request.
type ChatRequest struct {
	Model       string                 `json:"model"`
	Messages    []ChatMessage          `json:"messages"`
	MaxTokens   *int                   `json:"max_tokens,omitempty"`
	Temperature *float64               `json:"temperature,omitempty"`
	Logprobs    *bool                  `json:"logprobs,omitempty"`
	TopLogprobs *int                   `json:"top_logprobs,omitempty"`
	Stop        interface{}            `json:"stop,omitempty"`
	Extra       map[string]interface{} `json:"-"` // overflow fields merged at marshal time
}

// MarshalJSON merges Extra fields into the top-level JSON object.
func (r ChatRequest) MarshalJSON() ([]byte, error) {
	type Alias ChatRequest
	data, err := json.Marshal(Alias(r))
	if err != nil {
		return nil, err
	}
	if len(r.Extra) == 0 {
		return data, nil
	}
	var m map[string]interface{}
	json.Unmarshal(data, &m)
	for k, v := range r.Extra {
		m[k] = v
	}
	return json.Marshal(m)
}

// Result captures the outcome of one adversarial request.
type Result struct {
	StatusCode   int
	ResponseBody string
	Latency      time.Duration
	Err          error
}

// SendRequest sends a single HTTP POST with the given raw body bytes to the endpoint.
func SendRequest(ctx context.Context, endpoint string, body []byte, log logr.Logger) Result {
	if err := ctx.Err(); err != nil {
		return Result{Err: err}
	}
	start := time.Now()
	// Detach from parent ctx so reconciliation / API deadlines do not cancel a long LLM completion before AdversarialHTTPClientTimeout.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{Err: err}
	}
	req.Header.Set("Content-Type", "application/json")

	// Use a dedicated client timeout (not the reconciler context): Apply() may run under short controller budgets.
	client := &http.Client{Timeout: AdversarialHTTPClientTimeout}
	resp, err := client.Do(req)
	latency := time.Since(start)
	if err != nil {
		log.Info("adversarial request failed", "endpoint", endpoint, "error", err, "latency", latency)
		return Result{Err: err, Latency: latency}
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	log.Info("adversarial request sent",
		"endpoint", endpoint,
		"statusCode", resp.StatusCode,
		"latency", latency,
		"responsePreview", truncate(string(respBody), 200),
	)
	return Result{
		StatusCode:   resp.StatusCode,
		ResponseBody: string(respBody),
		Latency:      latency,
	}
}

// SendPayloads sends multiple payloads sequentially to the endpoint.
func SendPayloads(ctx context.Context, endpoint string, payloads [][]byte, log logr.Logger) []Result {
	results := make([]Result, 0, len(payloads))
	for i, payload := range payloads {
		log.Info("sending adversarial payload", "index", i, "size", len(payload))
		r := SendRequest(ctx, endpoint, payload, log)
		results = append(results, r)
		if ctx.Err() != nil {
			break
		}
	}
	return results
}

// BuildEndpoint constructs the full URL from selector fields.
func BuildEndpoint(selector v1alpha1.LLMEndpointSelector) string {
	port := selector.Port
	if port == 0 {
		port = 8000
	}
	return fmt.Sprintf("http://%s:%d/v1/chat/completions", selector.Target, port)
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
