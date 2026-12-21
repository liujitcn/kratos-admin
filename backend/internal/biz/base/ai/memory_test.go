package ai

import (
	"testing"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
)

func TestNormalizeMemoryCandidatesFiltersUnsafeValues(t *testing.T) {
	values := normalizeMemoryCandidates([]dto.MemoryCandidate{
		{MemoryType: "PREFERENCE", MemoryKey: "response_style", Content: `{"style":"concise"}`, DisplayContent: "用户偏好简洁回答", Confidence: 0.9, Importance: 80},
		{MemoryType: "FACT", MemoryKey: "api_token", Content: `{"token":"secret"}`, DisplayContent: "用户的 API token", Confidence: 0.99, Importance: 100},
		{MemoryType: "FACT", MemoryKey: "not_object", Content: `["value"]`, DisplayContent: "数组内容", Confidence: 0.9, Importance: 50},
		{MemoryType: "FACT", MemoryKey: "low_confidence", Content: `{"value":true}`, DisplayContent: "低置信度", Confidence: 0.69, Importance: 50},
	})
	if len(values) != 1 || values[0].MemoryKey != "response_style" {
		t.Fatalf("unexpected normalized memories: %+v", values)
	}
}

// TestNormalizeMemoryCandidatesRejectsUnverifiedScopes 验证自动提取只接受用户个人作用域。
func TestNormalizeMemoryCandidatesRejectsUnverifiedScopes(t *testing.T) {
	values := normalizeMemoryCandidates([]dto.MemoryCandidate{{ScopeType: "PROJECT", MemoryType: "FACT", MemoryKey: "stack", Content: `{"name":"Go"}`, DisplayContent: "项目使用 Go", Confidence: 0.9, Importance: 50}})
	if len(values) != 0 {
		t.Fatalf("unexpected scoped memories: %+v", values)
	}
}

func TestDecodeMemoryJSON(t *testing.T) {
	var output memoryExtractionOutput
	if err := decodeMemoryJSON("说明文本\n```json\n{\"memories\":[]}\n```", &output); err != nil {
		t.Fatalf("decode fenced JSON: %v", err)
	}
}
