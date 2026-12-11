package automation

import (
	"slices"
	"testing"
	"time"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
)

// TestMonthlyPreview 验证月度计划的本地时区、短月、跨年及严格晚于基准时间。
func TestMonthlyPreview(t *testing.T) {
	schedule := &basev1.AiAutomationSchedule{Frequency: "monthly", MonthDay: 31, Time: "08:30", Timezone: "Asia/Shanghai"}
	after := time.Date(2026, 12, 31, 0, 30, 0, 0, time.UTC)
	got, err := Preview(schedule, after, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []time.Time{
		time.Date(2027, 1, 31, 0, 30, 0, 0, time.UTC),
		time.Date(2027, 2, 28, 0, 30, 0, 0, time.UTC),
		time.Date(2027, 3, 31, 0, 30, 0, 0, time.UTC),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("预期 %v，实际 %v", want, got)
	}
	schedule.MonthDay = 0
	if _, err = Preview(schedule, after, 1); err == nil {
		t.Fatal("月度计划必须指定有效日期")
	}
}
