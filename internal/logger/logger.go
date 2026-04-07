package logger

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"
)

// ============================================================================
// 结构化 JSON 日志系统
// ============================================================================

// Level 日志级别
type Level string

const (
	LevelDebug Level = "debug"
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

// Entry 日志条目
type Entry struct {
	Timestamp string                 `json:"timestamp"`
	Level     Level                  `json:"level"`
	Message   string                 `json:"message"`
	Component string                 `json:"component,omitempty"`
	Fields    map[string]interface{} `json:"fields,omitempty"`
}

// Logger 结构化日志器
type Logger struct {
	mu        sync.Mutex
	output    io.Writer
	level     Level
	component string
	enabled   bool
}

var (
	globalLogger *Logger
	once         sync.Once
)

// Global 获取全局日志器
func Global() *Logger {
	once.Do(func() {
		globalLogger = New(os.Stderr, LevelInfo, "")
	})
	return globalLogger
}

// Init 初始化全局日志器
func Init(output io.Writer, level Level, enabled bool) {
	once.Do(func() {})
	globalLogger = &Logger{
		output:  output,
		level:   level,
		enabled: enabled,
	}
}

// New 创建日志器
func New(output io.Writer, level Level, component string) *Logger {
	return &Logger{
		output:    output,
		level:     level,
		component: component,
		enabled:   true,
	}
}

// WithComponent 创建带组件名的子日志器
func (l *Logger) WithComponent(component string) *Logger {
	return &Logger{
		output:    l.output,
		level:     l.level,
		component: component,
		enabled:   l.enabled,
	}
}

// SetEnabled 设置是否启用
func (l *Logger) SetEnabled(enabled bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.enabled = enabled
}

// shouldLog 检查是否应该记录该级别的日志
func (l *Logger) shouldLog(level Level) bool {
	if !l.enabled {
		return false
	}
	levelOrder := map[Level]int{
		LevelDebug: 0,
		LevelInfo:  1,
		LevelWarn:  2,
		LevelError: 3,
	}
	return levelOrder[level] >= levelOrder[l.level]
}

// log 写入日志条目
func (l *Logger) log(level Level, msg string, fields map[string]interface{}) {
	if !l.shouldLog(level) {
		return
	}

	entry := Entry{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Level:     level,
		Message:   msg,
		Component: l.component,
		Fields:    fields,
	}

	data, err := json.Marshal(entry)
	if err != nil {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintln(l.output, string(data))
}

// Debug 调试日志
func (l *Logger) Debug(msg string, fields ...map[string]interface{}) {
	var f map[string]interface{}
	if len(fields) > 0 {
		f = fields[0]
	}
	l.log(LevelDebug, msg, f)
}

// Info 信息日志
func (l *Logger) Info(msg string, fields ...map[string]interface{}) {
	var f map[string]interface{}
	if len(fields) > 0 {
		f = fields[0]
	}
	l.log(LevelInfo, msg, f)
}

// Warn 警告日志
func (l *Logger) Warn(msg string, fields ...map[string]interface{}) {
	var f map[string]interface{}
	if len(fields) > 0 {
		f = fields[0]
	}
	l.log(LevelWarn, msg, f)
}

// Error 错误日志
func (l *Logger) Error(msg string, fields ...map[string]interface{}) {
	var f map[string]interface{}
	if len(fields) > 0 {
		f = fields[0]
	}
	l.log(LevelError, msg, f)
}

// ============================================================================
// 全局便捷函数
// ============================================================================

// Debug 全局调试日志
func Debug(msg string, fields ...map[string]interface{}) {
	Global().Debug(msg, fields...)
}

// Info 全局信息日志
func Info(msg string, fields ...map[string]interface{}) {
	Global().Info(msg, fields...)
}

// Warn 全局警告日志
func Warn(msg string, fields ...map[string]interface{}) {
	Global().Warn(msg, fields...)
}

// Error 全局错误日志
func Error(msg string, fields ...map[string]interface{}) {
	Global().Error(msg, fields...)
}

// F 快捷创建 fields map
func F(keyvals ...interface{}) map[string]interface{} {
	fields := make(map[string]interface{})
	for i := 0; i+1 < len(keyvals); i += 2 {
		key, ok := keyvals[i].(string)
		if !ok {
			key = fmt.Sprintf("%v", keyvals[i])
		}
		fields[key] = keyvals[i+1]
	}
	return fields
}

// ============================================================================
// HTTP 请求日志中间件
// ============================================================================

// HTTPLogEntry HTTP 请求日志条目
type HTTPLogEntry struct {
	Timestamp  string `json:"timestamp"`
	Level      Level  `json:"level"`
	Message    string `json:"message"`
	Component  string `json:"component"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	StatusCode int    `json:"status_code"`
	Duration   string `json:"duration_ms"`
	ClientIP   string `json:"client_ip"`
	UserAgent  string `json:"user_agent,omitempty"`
}

// responseWriter 包装 http.ResponseWriter 以捕获状态码
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}
