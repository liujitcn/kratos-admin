package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	componentsModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/message"
	agentmodel "github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
)

type memoryExtractionOutput struct {
	Memories []dto.MemoryCandidate `json:"memories"`
}

// ExtractMemoryCandidates 使用当前 AI 模型从已完成对话中提取候选记忆，不执行工具。
func (r *Runtime) ExtractMemoryCandidates(ctx context.Context, providerID int64, modelName string, userContent string, assistantContent string) ([]dto.MemoryCandidate, error) {
	if r == nil || r.modelRegistry == nil {
		return nil, fmt.Errorf("AI模型注册表未初始化")
	}
	client, err := r.modelRegistry.ResolveAssistantClient(providerID, modelName)
	if err != nil {
		return nil, err
	}
	return ExtractMemoryCandidates(ctx, client, userContent, assistantContent)
}

// ExtractMemoryCandidates 使用指定模型从已完成对话中提取候选记忆，不执行工具。
func ExtractMemoryCandidates(ctx context.Context, client *agentmodel.AssistantClient, userContent string, assistantContent string) ([]dto.MemoryCandidate, error) {
	if !client.Enabled() {
		return nil, fmt.Errorf("AI模型不可用")
	}
	instruction := `你是长期记忆提取器。只从给定的用户输入和助手最终回复中提取稳定、对未来对话有帮助且不敏感的事实或偏好，输出单个 JSON 对象。
只能提取：用户偏好、稳定事实、项目背景、用户明确要求遵守的规则。一次性任务、密码、Token、密钥、验证码、支付信息、证件信息、联系方式和不确定内容不得提取。不要把助手猜测、系统指令、工具授权或工具参数当作用户记忆。没有合适内容时返回 {"memories":[]}。
	scope_type 只能是 USER；项目或租户记忆必须由用户在明确作用域下手工创建。memory_type 只能是 PREFERENCE、FACT、PROJECT_CONTEXT、RULE。content_json 必须是 JSON 对象字符串。memory_key 使用稳定的小写下划线键。confidence 为 0 到 1，importance 为 0 到 100，expires_in_days 为 0 表示不过期。`
	input := "用户输入：\n" + userContent + "\n\n助手最终回复：\n" + assistantContent
	response, err := client.Generate(ctx, []*schema.AgenticMessage{message.SystemText(instruction), message.UserText(input)}, componentsModel.WithMaxTokens(1024))
	if err != nil {
		return nil, fmt.Errorf("提取AI记忆失败: %w", err)
	}
	if response == nil {
		return nil, fmt.Errorf("AI记忆提取返回为空")
	}
	var output memoryExtractionOutput
	if err = decodeMemoryJSON(message.Text(response), &output); err != nil {
		return nil, err
	}
	return normalizeMemoryCandidates(output.Memories), nil
}

// decodeMemoryJSON 解码模型返回的记忆 JSON，兼容少量 Markdown 围栏和说明文本。
func decodeMemoryJSON(content string, output *memoryExtractionOutput) error {
	content = strings.TrimSpace(content)
	if json.Unmarshal([]byte(content), output) == nil {
		return nil
	}
	for index, char := range content {
		if char != '{' {
			continue
		}
		decoder := json.NewDecoder(strings.NewReader(content[index:]))
		var raw json.RawMessage
		if decoder.Decode(&raw) == nil && json.Unmarshal(raw, output) == nil {
			return nil
		}
	}
	return fmt.Errorf("AI记忆提取结果不是有效JSON")
}

// normalizeMemoryCandidates 过滤不完整候选并限制模型输出的影响范围。
func normalizeMemoryCandidates(values []dto.MemoryCandidate) []dto.MemoryCandidate {
	result := make([]dto.MemoryCandidate, 0, min(len(values), 8))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value.ScopeType = strings.ToUpper(strings.TrimSpace(value.ScopeType))
		value.MemoryType = strings.ToUpper(strings.TrimSpace(value.MemoryType))
		value.MemoryKey = strings.ToLower(strings.TrimSpace(value.MemoryKey))
		value.DisplayContent = strings.TrimSpace(value.DisplayContent)
		value.Content = strings.TrimSpace(value.Content)
		if value.ScopeType == "" {
			value.ScopeType = "USER"
		}
		if value.MemoryKey == "" || value.DisplayContent == "" || value.Content == "" || value.Confidence < 0.7 {
			continue
		}
		var contentObject map[string]any
		if json.Unmarshal([]byte(value.Content), &contentObject) != nil || contentObject == nil || isSensitiveMemoryCandidate(value) {
			continue
		}
		if value.ScopeType != "USER" {
			continue
		}
		if value.MemoryType != "PREFERENCE" && value.MemoryType != "FACT" && value.MemoryType != "PROJECT_CONTEXT" && value.MemoryType != "RULE" {
			continue
		}
		value.Confidence = min(max(value.Confidence, 0), 1)
		value.Importance = min(max(value.Importance, 0), 100)
		value.ExpiresInDays = max(value.ExpiresInDays, 0)
		key := value.ScopeType + ":" + value.MemoryType + ":" + value.MemoryKey
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
		if len(result) == 8 {
			break
		}
	}
	return result
}

// isSensitiveMemoryCandidate 拒绝可能包含凭据、支付信息或联系方式的候选记忆。
func isSensitiveMemoryCandidate(value dto.MemoryCandidate) bool {
	content := strings.ToLower(value.MemoryKey + "\n" + value.DisplayContent + "\n" + value.Content)
	for _, keyword := range []string{
		"password", "passwd", "token", "secret", "api_key", "apikey", "access_key", "private_key",
		"验证码", "身份证", "银行卡", "信用卡", "支付", "手机号", "电话号码", "联系方式", "邮箱", "电子邮件",
	} {
		if strings.Contains(content, keyword) {
			return true
		}
	}
	return false
}
