package backend

import (
	"testing"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	modelconfig "github.com/liujitcn/kratos-kit/ai/model"
)

// TestStructuredModelsDefaultRunner 验证配置刷新只影响后续任务，不改变进行中任务的模型。
func TestStructuredModelsDefaultRunner(t *testing.T) {
	models := NewStructuredModels()
	if models.DefaultRunner().Enabled() {
		t.Fatal("空注册表不应启用模型")
	}
	values := []model.ProviderModel{
		{ProviderName: "供应商", Config: &modelconfig.ModelConfig{Provider: modelconfig.ProviderOllama, ModelName: "first", BaseURL: "http://localhost:11434/v1"}},
		{ProviderName: "供应商", Config: &modelconfig.ModelConfig{Provider: modelconfig.ProviderOllama, ModelName: "second", BaseURL: "http://localhost:11434/v1"}},
	}
	models.registry.Replace(values)
	runner := models.DefaultRunner()
	models.registry.Replace(values[1:])
	if runner.Model() != "first" || models.DefaultRunner().Model() != "second" {
		t.Fatal("任务应保留开始时选取的模型名")
	}
	models.registry.Replace(nil)
	if models.DefaultRunner().Enabled() || !runner.Enabled() {
		t.Fatal("清空注册表只应禁用后续任务")
	}
}
