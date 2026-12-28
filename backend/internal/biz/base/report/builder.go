package report

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/tool"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/plugin"
	"github.com/liujitcn/kratos-core/errorsx"
)

// BuilderSchema 限定宿主读取工具只能接收周期与业务范围。
const BuilderSchema = `{"type":"object","additionalProperties":false,"required":["period"],"properties":{"period":{"type":"string","enum":["daily","weekly","monthly"]},"tenant_id":{"type":"string"},"project_id":{"type":"string"}}}`

// ReferenceDescription 引导模型只提交本轮引用和可选的定性建议。
const ReferenceDescription = "按报告引用生成图文分析报告 PDF。只用本轮返回的 report_ref，可选 insights 按摘要章节补充定性建议，不传正文或数据集。导出前须审批。"

// ReferenceSchema 是引用式 PDF 工具独立的模型输入与校验契约。
const ReferenceSchema = `{"type":"object","additionalProperties":false,"required":["report_ref"],"properties":{"report_ref":{"type":"string","minLength":1,"maxLength":64},"insights":{"type":"array","maxItems":5,"items":{"type":"object","additionalProperties":false,"required":["evidence","text"],"properties":{"evidence":{"type":"string","enum":["S1","S2","S3","S4","S5"]},"text":{"type":"string","minLength":1,"maxLength":160,"description":"定性建议，每节至多一条，不可添加数字、金额或比例"}}}}}}`

var qualitativeText = regexp.MustCompile(`^[\p{Han}，。；、：！？（）“” ]+$`)

// Authorize 只复核现有只读工具并返回补全后的参数，不执行查询。
type Authorize = func(context.Context, string, string) (string, error)

// Builder 绑定宿主提供的取数和不取数的权限复核逻辑。
type Builder struct {
	Name        string
	Description string
	Build       func(context.Context, string, Authorize) (string, string, string, error)
	Recheck     func(context.Context, string, Authorize) error
}

// Scope 为单次解析的工具池独占，多个获准转换账号共享同一批只读引用。
type Scope struct {
	Builder
	Tools     []string
	Authorize Authorize
	mu        sync.Mutex
	attempts  int
	snapshots map[string]dto.ReportSnapshot
}

// Collect 保存有限份标准报告，只向模型返回证据、随机引用与本轮有效转换工具。
func (s *Scope) Collect(ctx context.Context, arguments string) (string, error) {
	// 取数前预占本轮额度，避免并发调用绕过上限，也不持锁访问宿主业务。
	s.mu.Lock()
	if s.attempts >= 8 {
		s.mu.Unlock()
		return "", errorsx.InvalidArgument("本轮报告构建次数已达上限")
	}
	s.attempts++
	s.mu.Unlock()
	document, summary, grant, err := s.Build(ctx, arguments, s.Authorize)
	if err != nil {
		return "", err
	}
	if len(summary) == 0 || len(summary) > 16<<10 || len(grant) > 256<<10 || !json.Valid([]byte(grant)) || strings.TrimSpace(grant) == "null" {
		return "", errorsx.InvalidArgument("报告摘要或授权依据无效")
	}
	if err = Validate(document); err != nil {
		return "", errorsx.InvalidArgument("报告不符合标准契约").WithCause(err)
	}
	ref := uuid.NewString()
	s.mu.Lock()
	if s.snapshots == nil {
		s.snapshots = make(map[string]dto.ReportSnapshot)
	}
	s.snapshots[ref] = dto.ReportSnapshot{Document: document, Grant: grant}
	s.mu.Unlock()
	var output []byte
	output, err = json.Marshal(map[string]any{"summary": summary, "report_ref": ref, "report_tools": s.Tools})
	return string(output), err
}

// Prepare 首次按引用展开并复权，审批恢复和执行前仅使用检查点内的授权依据。
func (s *Scope) Prepare(ctx context.Context, arguments string) (string, error) {
	call := tool.CallSnapshot(ctx)
	if call != nil && call.Metadata != "" {
		name, grant, ok := strings.Cut(call.Metadata, "\n")
		if !ok || name != s.Name {
			return "", errorsx.PermissionDenied("报告构建器已变化")
		}
		return arguments, s.Recheck(ctx, grant, s.Authorize)
	}
	err := plugin.ValidateArguments(ReferenceSchema, arguments)
	if err != nil {
		return "", errorsx.InvalidArgument("报告引用参数无效").WithCause(err)
	}
	var input dto.ReportReference
	if err = json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errorsx.InvalidArgument("报告引用参数无效").WithCause(err)
	}
	s.mu.Lock()
	snapshot, ok := s.snapshots[input.Ref]
	s.mu.Unlock()
	if !ok {
		return "", errorsx.PermissionDenied("报告引用不属于本轮工具池")
	}
	if err = s.Recheck(ctx, snapshot.Grant, s.Authorize); err != nil {
		return "", err
	}
	if call != nil {
		call.Metadata = s.Name + "\n" + snapshot.Grant
	}
	if len(input.Insights) == 0 {
		return snapshot.Document, nil
	}
	// 保留原文中缺省与 null 的区别，避免用展示 DTO 回写不符合契约的空字段。
	var doc map[string]any
	if err = json.Unmarshal([]byte(snapshot.Document), &doc); err != nil {
		return "", err
	}
	sections := doc["sections"].([]any)
	var used []string
	for _, insight := range input.Insights {
		index := slices.Index([]string{"S1", "S2", "S3", "S4", "S5"}, insight.Evidence)
		if index < 0 || index >= len(sections) || slices.Contains(used, insight.Evidence) || strings.TrimSpace(insight.Text) == "" || !qualitativeText.MatchString(insight.Text) || strings.ContainsAny(insight.Text, "零〇一二三四五六七八九十百千万亿兆两壹贰叁肆伍陆柒捌玖拾佰仟萬億兩元圆圓角厘块塊半") {
			return "", errorsx.InvalidArgument("报告补充只能引用有效且不重复的章节并提供定性建议")
		}
		used = append(used, insight.Evidence)
		section := sections[index].(map[string]any)
		section["blocks"] = append(section["blocks"].([]any), map[string]string{"type": "insight", "text": insight.Text})
	}
	var result []byte
	result, err = json.Marshal(doc)
	return string(result), err
}
