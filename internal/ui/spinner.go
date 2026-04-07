package ui

import (
	"fmt"
	"sync"
	"time"
)

// ============================================================================
// Spinner 进度指示器 — 轻量级终端 spinner（支持 Reset 复用）
// ============================================================================

// spinner 动画帧
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Spinner 终端进度指示器
type Spinner struct {
	message  string
	active   bool
	stopCh   chan struct{}
	doneCh   chan struct{}
	mu       sync.Mutex
}

// NewSpinner 创建新的 Spinner
func NewSpinner(message string) *Spinner {
	return &Spinner{
		message: message,
		stopCh:  make(chan struct{}),
		doneCh:  make(chan struct{}),
	}
}

// Start 启动 Spinner
func (s *Spinner) Start() {
	s.mu.Lock()
	if s.active {
		s.mu.Unlock()
		return
	}
	s.active = true
	s.mu.Unlock()

	go func() {
		defer close(s.doneCh)
		frame := 0
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-s.stopCh:
				// 清除 spinner 行
				fmt.Printf("\r\033[K")
				return
			case <-ticker.C:
				f := spinnerFrames[frame%len(spinnerFrames)]
				fmt.Printf("\r%s%s %s%s", colorCyan, f, s.message, colorReset)
				frame++
			}
		}
	}()
}

// UpdateMessage 更新 Spinner 消息
func (s *Spinner) UpdateMessage(message string) {
	s.mu.Lock()
	s.message = message
	s.mu.Unlock()
}

// Stop 停止 Spinner
func (s *Spinner) Stop() {
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.active = false
	s.mu.Unlock()

	close(s.stopCh)
	<-s.doneCh // 等待 goroutine 退出
}

// Reset 重置 Spinner 使其可以再次 Start（Stop 后调用）
// 避免频繁 NewSpinner 创建新实例的开销
func (s *Spinner) Reset(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 如果还在运行，先不操作（调用者应先 Stop）
	if s.active {
		return
	}
	s.message = message
	s.stopCh = make(chan struct{})
	s.doneCh = make(chan struct{})
}
