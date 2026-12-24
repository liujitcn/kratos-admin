package base

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-core/errorsx"

	kratosHTTP "github.com/go-kratos/kratos/v3/transport/http"
)

var _ = new(context.Context)

const _ = kratosHTTP.SupportPackageIsVersion3

// aiStreamHeartbeatInterval 是流式响应静默期间写入 SSE 注释心跳的间隔，测试可缩短。
var aiStreamHeartbeatInterval = 15 * time.Second

const OperationAiMessageServiceDeleteAiMessage = "/base.v1.AiMessageService/DeleteAiMessage"
const OperationAiMessageServiceRegenerateAiMessage = "/base.v1.AiMessageService/RegenerateAiMessage"
const OperationAiMessageServiceRetryAiUserMessage = "/base.v1.AiMessageService/RetryAiUserMessage"
const OperationAiMessageServiceSendAiMessage = "/base.v1.AiMessageService/SendAiMessage"
const OperationAiMessageServiceUpdateAiMessage = "/base.v1.AiMessageService/UpdateAiMessage"

// AiMessageServiceHTTPServer 定义 AI 助手消息发送 HTTP 服务。
type AiMessageServiceHTTPServer interface {
	// ListAiMessageEvent 只读补读执行事件。
	ListAiMessageEvent(context.Context, *basev1.ListAiMessageEventRequest) (*basev1.ListAiMessageEventResponse, error)
	// DecideAiToolApproval 确认或拒绝当前用户的待执行工具调用。
	DecideAiToolApproval(context.Context, *basev1.DecideAiToolApprovalRequest) (*basev1.SendAiMessageResponse, error)
	// DeleteAiMessage 删除 AI 助手消息。
	DeleteAiMessage(context.Context, *basev1.DeleteAiMessageRequest) (*basev1.DeleteAiMessageResponse, error)
	// RegenerateAiMessage 重新生成 AI 助手输出。
	RegenerateAiMessage(context.Context, *basev1.RegenerateAiMessageRequest) (*basev1.SendAiMessageResponse, error)
	// RetryAiUserMessage 重试失败的 AI 助手消息。
	RetryAiUserMessage(context.Context, *basev1.RetryAiUserMessageRequest) (*basev1.SendAiMessageResponse, error)
	// StopAiMessage 停止正在生成的 AI 助手消息。
	StopAiMessage(context.Context, *basev1.StopAiMessageRequest) (*basev1.SendAiMessageResponse, error)
	// StreamAiMessage 流式发送 AI 助手消息。
	StreamAiMessage(context.Context, *basev1.SendAiMessageRequest, dto.AiStreamEmitter) error
	// UpdateAiMessage 更新 AI 助手消息并重新生成输出。
	UpdateAiMessage(context.Context, *basev1.UpdateAiMessageRequest) (*basev1.SendAiMessageResponse, error)
}

// RegisterAiMessageServiceHTTPServer 注册 AI 助手消息发送 HTTP 接口。
func RegisterAiMessageServiceHTTPServer(s *kratosHTTP.Server, srv AiMessageServiceHTTPServer) {
	r := s.Route("/")
	r.GET("/api/v1/base/ai/session/{session_id}/message/{message_id}/event", _AiMessageService_ListAiMessageEvent_HTTP_Handler(srv))
	r.POST("/api/v1/base/ai/session/{session_id}/message/{message_id}/approval", _AiMessageService_DecideAiToolApproval0_HTTP_Handler(srv))
	r.POST("/api/v1/base/ai/session/{session_id}/message", _AiMessageService_SendAiMessage0_HTTP_Handler(srv))
	r.DELETE("/api/v1/base/ai/session/{session_id}/message/{message_id}", _AiMessageService_DeleteAiMessage0_HTTP_Handler(srv))
	r.PUT("/api/v1/base/ai/session/{session_id}/message/{message_id}", _AiMessageService_UpdateAiMessage0_HTTP_Handler(srv))
	r.POST("/api/v1/base/ai/session/{session_id}/message/{message_id}/retry", _AiMessageService_RetryAiUserMessage0_HTTP_Handler(srv))
	r.POST("/api/v1/base/ai/session/{session_id}/message/{message_id}/regeneration", _AiMessageService_RegenerateAiMessage0_HTTP_Handler(srv))
	r.POST("/api/v1/base/ai/session/{session_id}/message/{message_id}/stop", _AiMessageService_StopAiMessage0_HTTP_Handler(srv))
}

// _AiMessageService_ListAiMessageEvent_HTTP_Handler 复用鉴权中间件提供只读JSON补读。
func _AiMessageService_ListAiMessageEvent_HTTP_Handler(srv AiMessageServiceHTTPServer) func(kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.ListAiMessageEventRequest
		err := ctx.BindQuery(&in)
		if err != nil {
			return err
		}
		if err = ctx.BindVars(&in); err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, basev1.OperationAiMessageServiceListAiMessageEvent)
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			return srv.ListAiMessageEvent(ctx, req.(*basev1.ListAiMessageEventRequest))
		})
		var out any
		out, err = h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(http.StatusOK, out.(*basev1.ListAiMessageEventResponse))
	}
}

// _AiMessageService_DecideAiToolApproval0_HTTP_Handler 保留工具确认的普通 JSON 请求和权限操作标识。
func _AiMessageService_DecideAiToolApproval0_HTTP_Handler(srv AiMessageServiceHTTPServer) func(ctx kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.DecideAiToolApprovalRequest
		err := ctx.Bind(&in)
		if err != nil {
			return err
		}
		err = ctx.BindQuery(&in)
		if err != nil {
			return err
		}
		err = ctx.BindVars(&in)
		if err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, basev1.OperationAiMessageServiceDecideAiToolApproval)
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			return srv.DecideAiToolApproval(ctx, req.(*basev1.DecideAiToolApprovalRequest))
		})
		var out any
		out, err = h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(http.StatusOK, out.(*basev1.SendAiMessageResponse))
	}
}

// EmitAiStream 写入单条 AI 助手 SSE 事件。
func (e *aiStreamEmitter) EmitAiStream(event dto.AiStreamEvent, payload dto.AiStreamPayload) error {
	if e == nil || e.writer == nil {
		return fmt.Errorf("AI助手流式响应写入器未初始化")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	e.mutex.Lock()
	defer e.mutex.Unlock()
	if payload.EventID != "" {
		if _, err = fmt.Fprintf(e.writer, "id: %s\n", payload.EventID); err != nil {
			return err
		}
	}
	if _, err = fmt.Fprintf(e.writer, "event: %s\n", event); err != nil {
		return err
	}
	if _, err = fmt.Fprintf(e.writer, "data: %s\n\n", data); err != nil {
		return err
	}
	if e.flusher != nil {
		e.flusher.Flush()
	}
	return nil
}

// keepAlive 周期写入 SSE 注释心跳，直到上下文结束或连接写出失败。
func (e *aiStreamEmitter) keepAlive(ctx context.Context) {
	ticker := time.NewTicker(aiStreamHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := e.emitKeepalive(); err != nil {
				return
			}
		}
	}
}

// emitKeepalive 写入一行 SSE 注释心跳并立即刷新，前端解析器忽略注释行。
func (e *aiStreamEmitter) emitKeepalive() error {
	if e == nil || e.writer == nil {
		return fmt.Errorf("AI助手流式响应写入器未初始化")
	}
	e.mutex.Lock()
	defer e.mutex.Unlock()
	if _, err := fmt.Fprint(e.writer, ": keepalive\n\n"); err != nil {
		return err
	}
	if e.flusher != nil {
		e.flusher.Flush()
	}
	return nil
}

// _AiMessageService_SendAiMessage0_HTTP_Handler 处理 AI 助手消息发送流式请求。
func _AiMessageService_SendAiMessage0_HTTP_Handler(srv AiMessageServiceHTTPServer) func(ctx kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.SendAiMessageRequest
		if err := ctx.Bind(&in); err != nil {
			return err
		}
		if err := ctx.BindQuery(&in); err != nil {
			return err
		}
		if err := ctx.BindVars(&in); err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, OperationAiMessageServiceSendAiMessage)
		response := ctx.Response()
		flusher, ok := response.(http.Flusher)
		if !ok {
			return errorsx.Internal("流式响应不支持")
		}
		emitter := &aiStreamEmitter{
			writer:  response,
			flusher: flusher,
		}
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			header := response.Header()
			header.Set("Content-Type", "text/event-stream; charset=utf-8")
			header.Set("Cache-Control", "no-cache")
			header.Set("Connection", "keep-alive")
			header.Set("X-Accel-Buffering", "no")
			return nil, srv.StreamAiMessage(ctx, req.(*basev1.SendAiMessageRequest), emitter)
		})
		// 长静默阶段持续写入注释心跳，避免中间代理按空闲超时掐断连接；处理器返回前等待心跳退出，防止复用响应写入器。
		heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
		heartbeatDone := make(chan struct{})
		go func() {
			defer close(heartbeatDone)
			emitter.keepAlive(heartbeatCtx)
		}()
		_, err := h(ctx, &in)
		stopHeartbeat()
		<-heartbeatDone
		return err
	}
}

// _AiMessageService_DeleteAiMessage0_HTTP_Handler 处理 AI 助手消息删除请求。
func _AiMessageService_DeleteAiMessage0_HTTP_Handler(srv AiMessageServiceHTTPServer) func(ctx kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.DeleteAiMessageRequest
		if err := ctx.BindQuery(&in); err != nil {
			return err
		}
		if err := ctx.BindVars(&in); err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, OperationAiMessageServiceDeleteAiMessage)
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			return srv.DeleteAiMessage(ctx, req.(*basev1.DeleteAiMessageRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*basev1.DeleteAiMessageResponse))
	}
}

// _AiMessageService_UpdateAiMessage0_HTTP_Handler 处理 AI 助手消息文本更新请求。
func _AiMessageService_UpdateAiMessage0_HTTP_Handler(srv AiMessageServiceHTTPServer) func(ctx kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.UpdateAiMessageRequest
		if err := ctx.Bind(&in); err != nil {
			return err
		}
		if err := ctx.BindQuery(&in); err != nil {
			return err
		}
		if err := ctx.BindVars(&in); err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, OperationAiMessageServiceUpdateAiMessage)
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			return srv.UpdateAiMessage(ctx, req.(*basev1.UpdateAiMessageRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*basev1.SendAiMessageResponse))
	}
}

// _AiMessageService_RetryAiUserMessage0_HTTP_Handler 处理失败消息重试请求。
func _AiMessageService_RetryAiUserMessage0_HTTP_Handler(srv AiMessageServiceHTTPServer) func(ctx kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.RetryAiUserMessageRequest
		if err := ctx.Bind(&in); err != nil {
			return err
		}
		if err := ctx.BindQuery(&in); err != nil {
			return err
		}
		if err := ctx.BindVars(&in); err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, OperationAiMessageServiceRetryAiUserMessage)
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			return srv.RetryAiUserMessage(ctx, req.(*basev1.RetryAiUserMessageRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*basev1.SendAiMessageResponse))
	}
}

type aiStreamEmitter struct {
	writer  http.ResponseWriter
	flusher http.Flusher
	mutex   sync.Mutex
}

// _AiMessageService_RegenerateAiMessage0_HTTP_Handler 处理 AI 助手输出重新生成请求。
func _AiMessageService_RegenerateAiMessage0_HTTP_Handler(srv AiMessageServiceHTTPServer) func(ctx kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.RegenerateAiMessageRequest
		if err := ctx.Bind(&in); err != nil {
			return err
		}
		if err := ctx.BindQuery(&in); err != nil {
			return err
		}
		if err := ctx.BindVars(&in); err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, OperationAiMessageServiceRegenerateAiMessage)
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			return srv.RegenerateAiMessage(ctx, req.(*basev1.RegenerateAiMessageRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*basev1.SendAiMessageResponse))
	}
}

// _AiMessageService_StopAiMessage0_HTTP_Handler 处理 AI 助手消息停止生成请求。
func _AiMessageService_StopAiMessage0_HTTP_Handler(srv AiMessageServiceHTTPServer) func(ctx kratosHTTP.Context) error {
	return func(ctx kratosHTTP.Context) error {
		var in basev1.StopAiMessageRequest
		if err := ctx.Bind(&in); err != nil {
			return err
		}
		if err := ctx.BindQuery(&in); err != nil {
			return err
		}
		if err := ctx.BindVars(&in); err != nil {
			return err
		}
		kratosHTTP.SetOperation(ctx, basev1.OperationAiMessageServiceStopAiMessage)
		h := ctx.Middleware(func(ctx context.Context, req any) (any, error) {
			return srv.StopAiMessage(ctx, req.(*basev1.StopAiMessageRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*basev1.SendAiMessageResponse))
	}
}
