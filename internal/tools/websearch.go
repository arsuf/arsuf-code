package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// ============================================================================
// 预编译正则表达式（包级变量，只编译一次）
// ============================================================================

var (
	// 匹配整个搜索结果块
	resultBlockRe = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*result[^"]*"[^>]*>(.*?)</div>\s*(?:<div|$)`)
	// 匹配搜索结果链接: <a rel="nofollow" class="result__a" href="...">...</a>
	resultLinkRe = regexp.MustCompile(`(?is)<a[^>]*class="result__a"[^>]*href="([^"]*)"[^>]*>(.*?)</a>`)
	// 匹配摘要: <a class="result__snippet" ...>...</a>
	resultSnippetRe = regexp.MustCompile(`(?is)<a[^>]*class="result__snippet"[^>]*>(.*?)</a>`)
	// 移除 HTML 标签
	htmlTagRe = regexp.MustCompile(`<[^>]*>`)
)

// WebSearchTool 网页搜索工具 — 通过 DuckDuckGo 进行网页搜索
type WebSearchTool struct{}

type webSearchInput struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results,omitempty"`
}

func (t *WebSearchTool) Name() string { return "WebSearch" }

func (t *WebSearchTool) Description() string {
	return `在互联网上搜索信息。使用 DuckDuckGo 搜索引擎。
返回搜索结果列表，包含标题、URL 和摘要。
适用于查找最新信息、文档、技术问题等。`
}

func (t *WebSearchTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"query": map[string]interface{}{
				"type":        "string",
				"description": "搜索关键词",
			},
			"max_results": map[string]interface{}{
				"type":        "integer",
				"description": "最大返回结果数（默认 10，最大 20）",
			},
		},
		"required": []string{"query"},
	}
}

func (t *WebSearchTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in webSearchInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	if in.Query == "" {
		return &Result{Output: "搜索关键词不能为空", IsError: true}, nil
	}

	maxResults := 10
	if in.MaxResults > 0 {
		maxResults = in.MaxResults
	}
	if maxResults > 20 {
		maxResults = 20
	}

	results, err := duckDuckGoSearch(ctx, in.Query, maxResults)
	if err != nil {
		return &Result{
			Output:  fmt.Sprintf("搜索失败: %v", err),
			IsError: true,
		}, nil
	}

	if len(results) == 0 {
		return &Result{Output: fmt.Sprintf("未找到与 \"%s\" 相关的结果", in.Query)}, nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("搜索 \"%s\" 的结果（共 %d 条）:\n\n", in.Query, len(results)))
	for i, r := range results {
		sb.WriteString(fmt.Sprintf("--- 结果 %d ---\n", i+1))
		sb.WriteString(fmt.Sprintf("标题: %s\n", r.Title))
		sb.WriteString(fmt.Sprintf("URL:  %s\n", r.URL))
		if r.Snippet != "" {
			sb.WriteString(fmt.Sprintf("摘要: %s\n", r.Snippet))
		}
		sb.WriteString("\n")
	}

	return &Result{Output: sb.String()}, nil
}

func (t *WebSearchTool) IsReadOnly(input json.RawMessage) bool       { return true }
func (t *WebSearchTool) IsConcurrencySafe(input json.RawMessage) bool { return true }
func (t *WebSearchTool) NeedsPermission(input json.RawMessage) bool   { return true }
func (t *WebSearchTool) UserFacingName(input json.RawMessage) string  { return "WebSearch" }

// searchResult 搜索结果
type searchResult struct {
	Title   string
	URL     string
	Snippet string
}

// duckDuckGoSearch 使用 DuckDuckGo HTML 版本进行搜索
func duckDuckGoSearch(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	searchURL := fmt.Sprintf("https://html.duckduckgo.com/html/?q=%s", url.QueryEscape(query))

	req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}

	// 设置真实的 User-Agent 模拟浏览器
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.5")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP 状态码: %d", resp.StatusCode)
	}

	// 限制读取大小（最大 2MB，搜索结果页不应超过此大小）
	limitReader := io.LimitReader(resp.Body, 2*1024*1024)
	body, err := io.ReadAll(limitReader)
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}

	return parseDuckDuckGoHTML(string(body), maxResults), nil
}

// parseDuckDuckGoHTML 解析 DuckDuckGo HTML 搜索结果
// 按结果块解析，确保标题、链接、摘要正确对应
func parseDuckDuckGoHTML(html string, maxResults int) []searchResult {
	var results []searchResult

	// 方案：在整个 HTML 中查找所有 result__a 链接，
	// 然后对每个链接位置向后查找最近的 result__snippet
	linkMatches := resultLinkRe.FindAllStringSubmatchIndex(html, -1)
	snippetMatches := resultSnippetRe.FindAllStringSubmatchIndex(html, -1)

	snippetIdx := 0
	for _, linkMatch := range linkMatches {
		if len(results) >= maxResults {
			break
		}

		// 提取链接和标题
		rawURL := html[linkMatch[2]:linkMatch[3]]
		titleHTML := html[linkMatch[4]:linkMatch[5]]
		title := stripHTMLTagsPrecompiled(titleHTML)

		// DuckDuckGo 的链接可能是重定向 URL，尝试提取真实 URL
		realURL := extractRealURL(rawURL)

		// 查找此链接之后最近的摘要
		snippet := ""
		linkEnd := linkMatch[1]
		for snippetIdx < len(snippetMatches) {
			sMatch := snippetMatches[snippetIdx]
			if sMatch[0] >= linkEnd {
				// 找到了此链接之后的摘要
				snippetHTML := html[sMatch[2]:sMatch[3]]
				snippet = stripHTMLTagsPrecompiled(snippetHTML)
				snippetIdx++
				break
			}
			snippetIdx++
		}

		if title == "" && realURL == "" {
			continue
		}

		results = append(results, searchResult{
			Title:   strings.TrimSpace(title),
			URL:     realURL,
			Snippet: strings.TrimSpace(snippet),
		})
	}

	return results
}

// extractRealURL 从 DuckDuckGo 重定向 URL 中提取真实 URL
func extractRealURL(rawURL string) string {
	// DuckDuckGo 使用 //duckduckgo.com/l/?uddg=<encoded_url> 格式
	if strings.Contains(rawURL, "duckduckgo.com/l/") {
		parsed, err := url.Parse(rawURL)
		if err == nil {
			if uddg := parsed.Query().Get("uddg"); uddg != "" {
				return uddg
			}
		}
	}
	// 处理相对协议 URL
	if strings.HasPrefix(rawURL, "//") {
		return "https:" + rawURL
	}
	return rawURL
}

// stripHTMLTagsPrecompiled 使用预编译正则移除 HTML 标签
func stripHTMLTagsPrecompiled(s string) string {
	result := htmlTagRe.ReplaceAllString(s, "")
	// 解码常见 HTML 实体
	result = strings.ReplaceAll(result, "&amp;", "&")
	result = strings.ReplaceAll(result, "&lt;", "<")
	result = strings.ReplaceAll(result, "&gt;", ">")
	result = strings.ReplaceAll(result, "&quot;", "\"")
	result = strings.ReplaceAll(result, "&#39;", "'")
	result = strings.ReplaceAll(result, "&nbsp;", " ")
	return result
}
