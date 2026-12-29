package middleware

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"buf.build/go/protovalidate"
	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/liujitcn/kratos-core/errorsx"
	"google.golang.org/protobuf/proto"
)

// ErrToolOutcomeUnknown 表示工具已调用但没有得到可确认的结果。
var ErrToolOutcomeUnknown = errors.New("工具调用结果未知")

// toolErrorWithDetails 携带业务显式允许展示给模型和用户的失败说明。
type toolErrorWithDetails struct {
	cause       error
	message     string
	details     map[string]any
	correctable bool
}

// WithToolErrorDetails 附加已按当前用户授权核实的工具回应字段，保留原错误分类。
func WithToolErrorDetails(err error, message string, details map[string]any) error {
	return &toolErrorWithDetails{cause: err, message: message, details: details}
}

// WithToolArgumentError 标记执行前的解码和字段校验错误，仅公开契约中的字段路径。
func WithToolArgumentError(err error) error {
	if kratosErrors.Reason(err) != errorsx.ReasonInvalidArgument {
		return err
	}
	validation, ok := errors.AsType[*protovalidate.ValidationError](err)
	if !ok {
		if errors.Is(err, proto.Error) {
			return &toolErrorWithDetails{cause: err, message: "工具参数格式无效，请检查字段名和类型", correctable: true}
		}
		return err
	}
	var fields []string
	for _, violation := range validation.Violations {
		var path []string
		for _, element := range violation.Proto.GetField().GetElements() {
			if element.GetFieldName() != "" {
				path = append(path, element.GetFieldName())
			}
		}
		if key := strings.Join(path, "."); key != "" && !slices.Contains(fields, key) {
			fields = append(fields, key)
		}
	}
	if len(fields) == 0 {
		return &toolErrorWithDetails{cause: err, message: "工具参数校验失败，请检查参数组合", correctable: true}
	}
	return &toolErrorWithDetails{
		cause:       err,
		message:     "工具参数校验失败，请检查 " + strings.Join(fields, "、"),
		details:     map[string]any{"invalid_fields": fields},
		correctable: true,
	}
}

// Error 返回原始业务错误说明。
func (e *toolErrorWithDetails) Error() string { return e.cause.Error() }

// Unwrap 供错误分类检查原始原因。
func (e *toolErrorWithDetails) Unwrap() error { return e.cause }

// toolFailureRetryNote 附加在失败 JSON 中的防重试指令，避免模型原样重发同一调用形成审批循环。
const toolFailureRetryNote = "The same call with identical arguments has already failed. Do not re-issue it; summarize the available information or ask the user for clarification."

// MarshalToolError 将工具错误转换成稳定 JSON 文本。
func MarshalToolError(message string) string {
	raw, err := json.Marshal(map[string]string{"error": message})
	// 理论上 map[string]string 不会序列化失败；保留兜底是为了稳定工具协议。
	if err != nil {
		return `{"error":"tool execution failed"}`
	}
	return string(raw)
}

// describeToolFailure 仅允许修正执行前的参数错误，其他失败保持原有防重试策略。
func describeToolFailure(err error, message string) (string, string) {
	note := toolFailureRetryNote
	var reason string
	if kratosErrors.Reason(err) == errorsx.ReasonPermissionDenied {
		reason = errorsx.ReasonPermissionDenied
	}
	var details map[string]any
	if visible, ok := errors.AsType[*toolErrorWithDetails](err); ok {
		message = visible.message
		details = visible.details
		if visible.correctable {
			reason = errorsx.ReasonInvalidArgument
			note = "The tool did not run. Check the schema and correct the invalid fields before retrying. Do not re-issue identical arguments."
		}
	}
	var raw []byte
	raw, err = json.Marshal(struct {
		Error   string         `json:"error"`
		Reason  string         `json:"reason,omitempty"`
		Details map[string]any `json:"details,omitempty"`
		Note    string         `json:"note"`
	}{Error: message, Reason: reason, Details: details, Note: note})
	if err != nil {
		return message, MarshalToolError(message)
	}
	return message, string(raw)
}
