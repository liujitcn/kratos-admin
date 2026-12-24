package base

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
)

// syncResponseWriter 提供线程安全的响应写入器，供并发心跳与事件写入测试。
type syncResponseWriter struct {
	mutex   sync.Mutex
	body    strings.Builder
	header  http.Header
	flushes int
}

// Header 返回响应头。
func (w *syncResponseWriter) Header() http.Header { return w.header }

// Write 追加响应正文。
func (w *syncResponseWriter) Write(value []byte) (int, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	return w.body.Write(value)
}

// WriteHeader 忽略状态码，测试只关注流式正文。
func (w *syncResponseWriter) WriteHeader(int) {}

// Flush 记录刷新次数。
func (w *syncResponseWriter) Flush() {
	w.mutex.Lock()
	w.flushes++
	w.mutex.Unlock()
}

// snapshot 返回当前正文快照。
func (w *syncResponseWriter) snapshot() string {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	return w.body.String()
}

// flushCount 返回已执行的刷新次数。
func (w *syncResponseWriter) flushCount() int {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	return w.flushes
}

// TestAiStreamEmitterKeepAliveWritesCommentFrame 验证心跳按注释帧写入、立即刷新且不破坏事件帧。
func TestAiStreamEmitterKeepAliveWritesCommentFrame(t *testing.T) {
	previous := aiStreamHeartbeatInterval
	aiStreamHeartbeatInterval = 10 * time.Millisecond
	t.Cleanup(func() { aiStreamHeartbeatInterval = previous })
	writer := &syncResponseWriter{header: http.Header{}}
	emitter := &aiStreamEmitter{writer: writer, flusher: writer}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		emitter.keepAlive(ctx)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(writer.snapshot(), ": keepalive\n\n") {
		if time.Now().After(deadline) {
			t.Fatalf("心跳未写入响应: %q", writer.snapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if writer.flushCount() == 0 {
		t.Fatal("心跳未触发刷新")
	}
	// 注释帧与事件帧共用同一把锁，正文不会被交错写坏。
	if err := emitter.EmitAiStream(dto.AiStreamEventDelta, dto.AiStreamPayload{Delta: "片段"}); err != nil {
		t.Fatal(err)
	}
	body := writer.snapshot()
	if !strings.Contains(body, ": keepalive\n\n") || !strings.Contains(body, "event: delta\ndata: ") {
		t.Fatalf("心跳与事件帧交织后正文损坏: %q", body)
	}
}

// TestAiStreamEmitterKeepAliveStopsOnError 验证心跳写出失败后立即退出循环。
func TestAiStreamEmitterKeepAliveStopsOnError(t *testing.T) {
	previous := aiStreamHeartbeatInterval
	aiStreamHeartbeatInterval = 5 * time.Millisecond
	t.Cleanup(func() { aiStreamHeartbeatInterval = previous })
	emitter := &aiStreamEmitter{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		emitter.keepAlive(ctx)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("心跳写出失败后未退出")
	}
	cancel()
}
