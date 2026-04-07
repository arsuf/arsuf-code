package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	AnthropicDefaultBaseURL = "https://api.anthropic.com"
	AnthropicAPIVersion     = "2023-06-01"
)

// ============================================================================
// Anthropic Provider — 原生 Anthropic Messages API
// ============================================================================

// AnthropicProvider Anthropic API 实现
type AnthropicProvider struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

// NewAnthropicProvider 创建 Anthropic Provider
func NewAnthropicProvider(apiKey, baseURL string) *AnthropicProvider {
	if baseURL == "" {
		baseURL = AnthropicDefaultBaseURL
	}
	return &AnthropicProvider{
		apiKey:     apiKey,
		baseURL:    baseURL,
		httpClient: &http.Client{},
	}
}

// ---- Anthropic 请求/响应类型 ----

type anthropicRequest struct {
	Model     string          `json:"model"`
	MaxTokens int             `json:"max_tokens"`
	System    string          `json:"system,omitempty"`
	Messages  []Message       `json:"messages"`
	Stream    bool            `json:"stream"`
	Tools     []anthropicTool `json:"tools,omitempty"`
}

type anthropicTool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"input_schema"`
}

type anthropicMessageStartEvent struct {
	Type    string `json:"type"`
	Message struct {
		Usage Usage `json:"usage"`
	} `json:"message"`
}

type anthropicContentBlockStartEvent struct {
	Type         string       `json:"type"`
	Index        int          `json:"index"`
	ContentBlock ContentBlock `json:"content_block"`
}

type anthropicContentBlockDeltaEvent struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text,omitempty"`
		PartialJSON string `json:"partial_json,omitempty"`
	} `json:"delta"`
}

type anthropicMessageDeltaEvent struct {
	Type  string `json:"type"`
	Delta struct {
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Usage struct {
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// ---- 实现 Provider 接口 ----

func (p *AnthropicProvider) CreateMessageStream(ctx context.Context, req CreateRequest, callbacks StreamCallbacks) error {
	// 转换为 Anthropic 格式
	anthropicReq := anthropicRequest{
		Model:     req.Model,
		MaxTokens: req.MaxTokens,
		System:    req.System,
		Messages:  req.Messages,
		Stream:    true,
	}
	for _, t := range req.Tools {
		anthropicReq.Tools = append(anthropicReq.Tools, anthropicTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		})
	}

	body, err := json.Marshal(anthropicReq)
	if err != nil {
		return fmt.Errorf("序列化请求失败: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("创建请求失败: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-API-Key", p.apiKey)
	httpReq.Header.Set("anthropic-version", AnthropicAPIVersion)

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("API 请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API 错误 (HTTP %d): %s", resp.StatusCode, string(bodyBytes))
	}

	return p.processSSEStream(resp.Body, callbacks)
}

// processSSEStream 处理 Anthropic SSE 流
func (p *AnthropicProvider) processSSEStream(reader io.Reader, callbacks StreamCallbacks) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024)

	type blockState struct {
		blockType string
		id        string
		name      string
		inputBuf  strings.Builder
	}
	blocks := make(map[int]*blockState)

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "event: ") {
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}

		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}

		var baseEvent struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(data), &baseEvent); err != nil {
			continue
		}

		switch baseEvent.Type {
		case "message_start":
			var evt anthropicMessageStartEvent
			if err := json.Unmarshal([]byte(data), &evt); err == nil {
				if callbacks.OnUsage != nil {
					callbacks.OnUsage(evt.Message.Usage)
				}
			}

		case "content_block_start":
			var evt anthropicContentBlockStartEvent
			if err := json.Unmarshal([]byte(data), &evt); err == nil {
				blocks[evt.Index] = &blockState{
					blockType: evt.ContentBlock.Type,
					id:        evt.ContentBlock.ID,
					name:      evt.ContentBlock.Name,
				}
			}

		case "content_block_delta":
			var evt anthropicContentBlockDeltaEvent
			if err := json.Unmarshal([]byte(data), &evt); err == nil {
				bs := blocks[evt.Index]
				if bs == nil {
					continue
				}
				switch evt.Delta.Type {
				case "text_delta":
					if callbacks.OnText != nil {
						callbacks.OnText(evt.Delta.Text)
					}
				case "input_json_delta":
					bs.inputBuf.WriteString(evt.Delta.PartialJSON)
					if callbacks.OnToolInput != nil {
						callbacks.OnToolInput(bs.id, evt.Delta.PartialJSON)
					}
				}
			}

		case "content_block_stop":
			var evt struct {
				Index int `json:"index"`
			}
			if err := json.Unmarshal([]byte(data), &evt); err == nil {
				bs := blocks[evt.Index]
				if bs != nil && bs.blockType == "tool_use" {
					if callbacks.OnToolUse != nil {
						inputJSON := json.RawMessage(bs.inputBuf.String())
						callbacks.OnToolUse(bs.id, bs.name, inputJSON)
					}
				}
				delete(blocks, evt.Index)
			}

		case "message_delta":
			var evt anthropicMessageDeltaEvent
			if err := json.Unmarshal([]byte(data), &evt); err == nil {
				if callbacks.OnStop != nil && evt.Delta.StopReason != "" {
					callbacks.OnStop(evt.Delta.StopReason)
				}
				if callbacks.OnUsage != nil {
					callbacks.OnUsage(Usage{OutputTokens: evt.Usage.OutputTokens})
				}
			}

		case "error":
			var errEvt struct {
				Error struct {
					Type    string `json:"type"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(data), &errEvt); err == nil {
				if callbacks.OnError != nil {
					callbacks.OnError(fmt.Errorf("%s: %s", errEvt.Error.Type, errEvt.Error.Message))
				}
			}
		}
	}

	return scanner.Err()
}
