package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

// ============================================================================
// 预编译正则表达式
// ============================================================================

var (
	// 匹配 charset 声明: <meta charset="xxx"> 或 <meta http-equiv="Content-Type" content="text/html; charset=xxx">
	charsetMetaRe = regexp.MustCompile(`(?i)charset\s*=\s*["']?\s*([a-zA-Z0-9\-_]+)`)
	// 匹配 Content-Type 中的 charset
	contentTypeCharsetRe = regexp.MustCompile(`(?i)charset\s*=\s*([a-zA-Z0-9\-_]+)`)
	// 清理多余空白行
	multiNewlineRe = regexp.MustCompile(`\n{3,}`)
	// 清理行内多余空格
	multiSpaceRe = regexp.MustCompile(`[^\S\n]+`)
	// 匹配数字 HTML 实体 &#NNN;
	numEntityRe = regexp.MustCompile(`&#(\d+);`)
	// 匹配十六进制 HTML 实体 &#xHHHH;
	hexEntityRe = regexp.MustCompile(`(?i)&#x([0-9a-f]+);`)
)

// 需要跳过的标签（不提取其中的文本）
var skipTags = map[atom.Atom]bool{
	atom.Script:   true,
	atom.Style:    true,
	atom.Noscript: true,
	atom.Iframe:   true,
	atom.Object:   true,
	atom.Embed:    true,
	atom.Svg:      true,
}

// 非正文区域标签
var nonContentTags = map[atom.Atom]bool{
	atom.Nav:    true,
	atom.Footer: true,
	atom.Aside:  true,
	atom.Header: true,
}

// 块级元素（前后需要换行）
var blockTags = map[atom.Atom]bool{
	atom.Div:        true,
	atom.P:          true,
	atom.H1:         true,
	atom.H2:         true,
	atom.H3:         true,
	atom.H4:         true,
	atom.H5:         true,
	atom.H6:         true,
	atom.Li:         true,
	atom.Tr:         true,
	atom.Td:         true,
	atom.Th:         true,
	atom.Blockquote: true,
	atom.Pre:        true,
	atom.Article:    true,
	atom.Section:    true,
	atom.Ul:         true,
	atom.Ol:         true,
	atom.Dl:         true,
	atom.Dt:         true,
	atom.Dd:         true,
	atom.Table:      true,
	atom.Figcaption: true,
	atom.Figure:     true,
	atom.Main:       true,
	atom.Details:    true,
	atom.Summary:    true,
}

// WebFetchTool 网页内容抓取工具 — 获取指定 URL 的网页内容
type WebFetchTool struct{}

type webFetchInput struct {
	URL       string `json:"url"`
	Raw       bool   `json:"raw,omitempty"`
	MaxLength int    `json:"max_length,omitempty"`
}

func (t *WebFetchTool) Name() string { return "WebFetch" }

func (t *WebFetchTool) Description() string {
	return `获取指定 URL 的网页内容。
默认会提取正文文本（去除 HTML 标签、脚本、样式等）。
设置 raw=true 可获取原始 HTML。
适用于阅读文档、文章、API 响应等。`
}

func (t *WebFetchTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"url": map[string]interface{}{
				"type":        "string",
				"description": "要获取的网页 URL",
			},
			"raw": map[string]interface{}{
				"type":        "boolean",
				"description": "是否返回原始 HTML（默认 false，返回提取的文本）",
			},
			"max_length": map[string]interface{}{
				"type":        "integer",
				"description": "最大返回字符数（默认 50000）",
			},
		},
		"required": []string{"url"},
	}
}

func (t *WebFetchTool) Call(ctx context.Context, input json.RawMessage) (*Result, error) {
	var in webFetchInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("解析输入失败: %w", err)
	}

	if in.URL == "" {
		return &Result{Output: "URL 不能为空", IsError: true}, nil
	}

	// 验证 URL 格式
	if !strings.HasPrefix(in.URL, "http://") && !strings.HasPrefix(in.URL, "https://") {
		in.URL = "https://" + in.URL
	}

	maxLength := 50000
	if in.MaxLength > 0 {
		maxLength = in.MaxLength
	}
	if maxLength > 200000 {
		maxLength = 200000
	}

	rawBytes, contentType, err := fetchURLBytes(ctx, in.URL)
	if err != nil {
		return &Result{
			Output:  fmt.Sprintf("获取网页失败: %v", err),
			IsError: true,
		}, nil
	}

	// 处理字符编码：将非 UTF-8 内容转换为 UTF-8
	content := convertToUTF8(rawBytes, contentType)

	var output string
	if in.Raw || !strings.Contains(contentType, "text/html") {
		// 返回原始内容
		output = content
	} else {
		// 使用 HTML tokenizer 提取正文文本
		output = extractTextWithTokenizer(content)
	}

	// 截断过长内容
	if utf8.RuneCountInString(output) > maxLength {
		runes := []rune(output)
		output = string(runes[:maxLength]) + "\n\n... (内容已截断，共 " + fmt.Sprintf("%d", utf8.RuneCountInString(content)) + " 字符)"
	}

	if output == "" {
		output = "(页面无文本内容)"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("URL: %s\n", in.URL))
	sb.WriteString(fmt.Sprintf("Content-Type: %s\n", contentType))
	sb.WriteString("---\n")
	sb.WriteString(output)

	return &Result{Output: sb.String()}, nil
}

func (t *WebFetchTool) IsReadOnly(input json.RawMessage) bool       { return true }
func (t *WebFetchTool) IsConcurrencySafe(input json.RawMessage) bool { return true }
func (t *WebFetchTool) NeedsPermission(input json.RawMessage) bool   { return true }
func (t *WebFetchTool) UserFacingName(input json.RawMessage) string  { return "WebFetch" }

// fetchURLBytes 获取 URL 原始字节内容
func fetchURLBytes(ctx context.Context, targetURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", targetURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("创建请求失败: %w", err)
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,application/json,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7")

	client := &http.Client{
		Timeout: 30 * time.Second,
		// 允许重定向
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("重定向次数过多")
			}
			return nil
		},
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP 状态码: %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")

	// 限制读取大小（最大 5MB）
	limitReader := io.LimitReader(resp.Body, 5*1024*1024)
	body, err := io.ReadAll(limitReader)
	if err != nil {
		return nil, "", fmt.Errorf("读取响应失败: %w", err)
	}

	return body, contentType, nil
}

// convertToUTF8 将字节内容转换为 UTF-8 字符串
// 自动检测 Content-Type 和 HTML meta 中的 charset 声明
func convertToUTF8(data []byte, contentType string) string {
	// 如果已经是有效的 UTF-8，直接返回
	if utf8.Valid(data) {
		return string(data)
	}

	// 尝试从 Content-Type header 中提取 charset
	charsetName := detectCharset(data, contentType)
	if charsetName == "" {
		// 无法检测编码，尝试作为 UTF-8 返回（替换无效字节）
		return strings.ToValidUTF8(string(data), "�")
	}

	// 使用 golang.org/x/text 进行编码转换
	enc, err := htmlindex.Get(charsetName)
	if err != nil {
		return strings.ToValidUTF8(string(data), "�")
	}

	decoder := enc.NewDecoder()
	result, _, err := transform.Bytes(decoder, data)
	if err != nil {
		return strings.ToValidUTF8(string(data), "�")
	}

	return string(result)
}

// detectCharset 从 Content-Type 和 HTML meta 标签中检测字符编码
func detectCharset(data []byte, contentType string) string {
	// 优先从 Content-Type header 中提取
	if matches := contentTypeCharsetRe.FindStringSubmatch(contentType); len(matches) >= 2 {
		charset := strings.ToLower(strings.TrimSpace(matches[1]))
		if charset != "utf-8" && charset != "utf8" {
			return charset
		}
		return ""
	}

	// 从 HTML 前 1024 字节中查找 meta charset
	searchLen := 1024
	if len(data) < searchLen {
		searchLen = len(data)
	}
	head := string(data[:searchLen])
	if matches := charsetMetaRe.FindStringSubmatch(head); len(matches) >= 2 {
		charset := strings.ToLower(strings.TrimSpace(matches[1]))
		if charset != "utf-8" && charset != "utf8" {
			return charset
		}
	}

	return ""
}

// extractTextWithTokenizer 使用 golang.org/x/net/html tokenizer 从 HTML 中提取可读文本
// 比正则方式更精准，能正确处理嵌套标签
func extractTextWithTokenizer(htmlContent string) string {
	doc, err := html.Parse(strings.NewReader(htmlContent))
	if err != nil {
		// 解析失败时回退到简单的正则提取
		return fallbackExtractText(htmlContent)
	}

	var sb strings.Builder
	title := extractTitle(doc)

	// 递归遍历 DOM 树提取文本
	extractNodeText(doc, &sb, false)

	text := sb.String()

	// 解码 HTML 实体
	text = decodeHTMLEntities(text)

	// 清理多余空白
	text = cleanWhitespace(text)

	// 添加标题
	if title != "" {
		text = "标题: " + title + "\n\n" + text
	}

	return text
}

// extractTitle 从 DOM 树中提取 <title> 标签内容
func extractTitle(n *html.Node) string {
	if n.Type == html.ElementNode && n.DataAtom == atom.Title {
		return getTextContent(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if title := extractTitle(c); title != "" {
			return title
		}
	}
	return ""
}

// getTextContent 获取节点的纯文本内容
func getTextContent(n *html.Node) string {
	var sb strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return strings.TrimSpace(sb.String())
}

// extractNodeText 递归遍历 DOM 树，提取可读文本
func extractNodeText(n *html.Node, sb *strings.Builder, inSkip bool) {
	if n.Type == html.ElementNode {
		a := n.DataAtom

		// 跳过 script/style 等不可见内容
		if skipTags[a] {
			return
		}

		// 跳过非正文区域（nav/footer/aside/header）
		if nonContentTags[a] {
			return
		}

		// 跳过 hidden 元素
		if hasAttr(n, "hidden") || hasAttrValue(n, "style", "display:none") || hasAttrValue(n, "style", "display: none") {
			return
		}

		// 跳过 head 标签（title 已单独提取）
		if a == atom.Head {
			return
		}

		// 块级元素前添加换行
		if blockTags[a] {
			sb.WriteString("\n")
		}

		// <br> 标签转换为换行
		if a == atom.Br {
			sb.WriteString("\n")
			return
		}

		// <hr> 标签转换为分隔线
		if a == atom.Hr {
			sb.WriteString("\n---\n")
			return
		}

		// <a> 标签提取链接文本
		if a == atom.A {
			href := getAttr(n, "href")
			linkText := getTextContent(n)
			if linkText != "" && href != "" && strings.HasPrefix(href, "http") {
				sb.WriteString(fmt.Sprintf("[%s](%s)", linkText, href))
			} else if linkText != "" {
				sb.WriteString(linkText)
			}
			// 已处理子节点，直接返回
			if blockTags[a] {
				sb.WriteString("\n")
			}
			return
		}

		// <img> 标签提取 alt 文本
		if a == atom.Img {
			alt := getAttr(n, "alt")
			if alt != "" {
				sb.WriteString(fmt.Sprintf("[图片: %s]", alt))
			}
			return
		}
	}

	if n.Type == html.TextNode {
		text := n.Data
		if strings.TrimSpace(text) != "" {
			sb.WriteString(text)
		}
	}

	// 递归处理子节点
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		extractNodeText(c, sb, inSkip)
	}

	// 块级元素后添加换行
	if n.Type == html.ElementNode && blockTags[n.DataAtom] {
		sb.WriteString("\n")
	}
}

// hasAttr 检查节点是否有指定属性
func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

// hasAttrValue 检查节点属性值是否包含指定字符串
func hasAttrValue(n *html.Node, key, substr string) bool {
	for _, a := range n.Attr {
		if a.Key == key && strings.Contains(a.Val, substr) {
			return true
		}
	}
	return false
}

// getAttr 获取节点属性值
func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// fallbackExtractText 正则回退方案：当 HTML 解析失败时使用
func fallbackExtractText(htmlContent string) string {
	// 简单移除所有标签
	result := htmlTagRe.ReplaceAllString(htmlContent, " ")
	result = decodeHTMLEntities(result)
	result = cleanWhitespace(result)
	return result
}

// decodeHTMLEntities 解码 HTML 实体
func decodeHTMLEntities(s string) string {
	replacements := map[string]string{
		"&amp;":    "&",
		"&lt;":     "<",
		"&gt;":     ">",
		"&quot;":   "\"",
		"&#39;":    "'",
		"&apos;":   "'",
		"&nbsp;":   " ",
		"&mdash;":  "—",
		"&ndash;":  "–",
		"&laquo;":  "«",
		"&raquo;":  "»",
		"&bull;":   "•",
		"&hellip;": "…",
		"&copy;":   "©",
		"&reg;":    "®",
		"&trade;":  "™",
		"&ldquo;":  "\u201c",
		"&rdquo;":  "\u201d",
		"&lsquo;":  "\u2018",
		"&rsquo;":  "\u2019",
		"&ensp;":   "\u2002",
		"&emsp;":   "\u2003",
		"&thinsp;": "\u2009",
		"&zwj;":    "\u200d",
		"&zwnj;":   "\u200c",
	}
	for entity, char := range replacements {
		s = strings.ReplaceAll(s, entity, char)
	}

	// 处理十进制数字实体 &#NNN;
	s = numEntityRe.ReplaceAllStringFunc(s, func(match string) string {
		sub := numEntityRe.FindStringSubmatch(match)
		if len(sub) >= 2 {
			var n int
			fmt.Sscanf(sub[1], "%d", &n)
			if n > 0 && n < 0x10FFFF {
				return string(rune(n))
			}
		}
		return match
	})

	// 处理十六进制数字实体 &#xHHHH;
	s = hexEntityRe.ReplaceAllStringFunc(s, func(match string) string {
		sub := hexEntityRe.FindStringSubmatch(match)
		if len(sub) >= 2 {
			var n int
			fmt.Sscanf(sub[1], "%x", &n)
			if n > 0 && n < 0x10FFFF {
				return string(rune(n))
			}
		}
		return match
	})

	return s
}

// cleanWhitespace 清理多余空白
func cleanWhitespace(s string) string {
	// 将连续空格/制表符合并为单个空格
	s = multiSpaceRe.ReplaceAllString(s, " ")

	// 清理每行首尾空格
	lines := strings.Split(s, "\n")
	var cleaned []string
	emptyCount := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			emptyCount++
			if emptyCount <= 2 {
				cleaned = append(cleaned, "")
			}
		} else {
			emptyCount = 0
			cleaned = append(cleaned, line)
		}
	}

	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}

// ensureUTF8 确保字符串是有效的 UTF-8（兼容函数）
func ensureUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	// 替换无效的 UTF-8 字节
	return string(bytes.ToValidUTF8(data, []byte("�")))
}
