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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-logr/logr"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

// AdversarialHTTPClientTimeout is the HTTP client timeout for POST /v1/chat/completions.
// Traffic via Gateway → InferencePool → EPP → CPU vLLM often exceeds 30s; keep this high enough for slow completions.
const AdversarialHTTPClientTimeout = 300 * time.Second

// Logging limits for controller observability (full bodies still not stored in CR status).
const (
	adversarialHTTPBodyReadLimit   = 65536 // max response bytes read for logging + Result.ResponseBody
	adversarialRequestPreviewLen   = 2000  // chars in structured log requestPreview
	adversarialResponsePreviewLen  = 8000  // chars in structured log responsePreview
)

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

// Result captures the outcome of one adversarial request (non-streaming).
type Result struct {
	StatusCode   int
	ResponseBody string
	Latency      time.Duration
	Err          error
}

// StreamingResult captures per-token timing from a streaming SSE response.
type StreamingResult struct {
	StatusCode   int
	TTFT         time.Duration // Time to First Token: request start → first content chunk
	TPOT         time.Duration // Time Per Output Token: average inter-chunk interval (excluding first)
	OutputTokens int           // Number of SSE data chunks with content (approximates output tokens)
	TotalLatency time.Duration // Request start → final chunk / stream close
	Err          error
	ErrorBody    string // Non-empty when StatusCode != 200 (error response body)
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

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, adversarialHTTPBodyReadLimit))
	log.Info("adversarial request sent",
		"endpoint", endpoint,
		"statusCode", resp.StatusCode,
		"latency", latency,
		"requestPreview", truncate(string(body), adversarialRequestPreviewLen),
		"responsePreview", truncate(string(respBody), adversarialResponsePreviewLen),
	)
	return Result{
		StatusCode:   resp.StatusCode,
		ResponseBody: string(respBody),
		Latency:      latency,
	}
}

// SendStreamingRequest sends an HTTP POST and parses the SSE stream to measure TTFT and TPOT.
// The body must already contain "stream": true (or this function injects it).
func SendStreamingRequest(ctx context.Context, endpoint string, body []byte, log logr.Logger) StreamingResult {
	if err := ctx.Err(); err != nil {
		return StreamingResult{Err: err}
	}

	// Inject "stream": true into the JSON body if not already present.
	body = injectStreamFlag(body)

	start := time.Now()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return StreamingResult{Err: err}
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: AdversarialHTTPClientTimeout}
	resp, err := client.Do(req)
	if err != nil {
		lat := time.Since(start)
		log.Info("streaming request failed", "endpoint", endpoint, "error", err, "latency", lat)
		return StreamingResult{Err: err, TotalLatency: lat}
	}
	defer resp.Body.Close()

	// If non-200, the response is not SSE — read as error body.
	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, adversarialHTTPBodyReadLimit))
		lat := time.Since(start)
		log.Info("streaming request error",
			"endpoint", endpoint,
			"statusCode", resp.StatusCode,
			"latency", lat,
			"requestPreview", truncate(string(body), adversarialRequestPreviewLen),
			"responsePreview", truncate(string(errBody), adversarialResponsePreviewLen),
		)
		return StreamingResult{
			StatusCode:   resp.StatusCode,
			TotalLatency: lat,
			ErrorBody:    string(errBody),
		}
	}

	// Parse SSE stream: each "data: {...}" line with a non-empty delta.content is one output token.
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 256*1024)

	var ttft time.Duration
	var lastChunkTime time.Time
	var interChunkSum time.Duration
	outputTokens := 0

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}

		// Parse the SSE chunk to check for content.
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			continue
		}
		// Skip chunks with no content (e.g., role-only first chunk).
		if len(chunk.Choices) == 0 || chunk.Choices[0].Delta.Content == "" {
			continue
		}

		now := time.Now()
		outputTokens++

		if outputTokens == 1 {
			ttft = now.Sub(start)
			lastChunkTime = now
		} else {
			interChunkSum += now.Sub(lastChunkTime)
			lastChunkTime = now
		}
	}

	totalLatency := time.Since(start)

	var tpot time.Duration
	if outputTokens > 1 {
		tpot = interChunkSum / time.Duration(outputTokens-1)
	}

	log.Info("streaming request completed",
		"endpoint", endpoint,
		"statusCode", resp.StatusCode,
		"ttft", ttft,
		"tpot", tpot,
		"outputTokens", outputTokens,
		"totalLatency", totalLatency,
	)

	return StreamingResult{
		StatusCode:   resp.StatusCode,
		TTFT:         ttft,
		TPOT:         tpot,
		OutputTokens: outputTokens,
		TotalLatency: totalLatency,
	}
}

// injectStreamFlag adds "stream": true to a JSON body if not already present.
func injectStreamFlag(body []byte) []byte {
	var m map[string]interface{}
	if json.Unmarshal(body, &m) != nil {
		return body // not valid JSON; return as-is (will likely fail server-side)
	}
	if _, ok := m["stream"]; ok {
		return body // already has stream field
	}
	m["stream"] = true
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// SendPayloads sends multiple payloads sequentially to the endpoint.
// If stream is true, uses streaming mode and logs TTFT/TPOT per payload.
func SendPayloads(ctx context.Context, endpoint string, payloads [][]byte, log logr.Logger) []Result {
	return SendPayloadsWithMode(ctx, endpoint, payloads, false, log)
}

// SendPayloadsStreaming sends multiple payloads in streaming mode and returns StreamingResults.
func SendPayloadsStreaming(ctx context.Context, endpoint string, payloads [][]byte, log logr.Logger) []StreamingResult {
	results := make([]StreamingResult, 0, len(payloads))
	for i, payload := range payloads {
		log.Info("sending streaming adversarial payload", "index", i, "size", len(payload))
		r := SendStreamingRequest(ctx, endpoint, payload, log)
		results = append(results, r)
		if ctx.Err() != nil {
			break
		}
	}
	return results
}

// SendPayloadsWithMode sends payloads in either streaming or non-streaming mode.
func SendPayloadsWithMode(ctx context.Context, endpoint string, payloads [][]byte, stream bool, log logr.Logger) []Result {
	if stream {
		// Use streaming mode; convert StreamingResults to Results for backward compatibility.
		sResults := SendPayloadsStreaming(ctx, endpoint, payloads, log)
		results := make([]Result, len(sResults))
		for i, sr := range sResults {
			results[i] = Result{
				StatusCode:   sr.StatusCode,
				ResponseBody: sr.ErrorBody,
				Latency:      sr.TotalLatency,
				Err:          sr.Err,
			}
		}
		return results
	}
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
