package admin

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/query"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/authz/engine"
)

// compile 冻结当前源模型的执行定义，配置源始终保留项目和宿主连接边界。
func (c *BiSourceCase) compile(ctx context.Context, scope bi.Scope, spec bi.QuerySpec) (*dto.CardExecution, error) {
	var err error
	if c.registry.Has(spec.SourceCode) {
		if len(scope.ProjectIDs) > 0 {
			return nil, errorsx.PermissionDenied("BI 数据源未配置完整项目范围")
		}
		var descriptors []bi.SourceDescriptor
		descriptors, err = c.registry.List(ctx, scope)
		if err != nil {
			return nil, err
		}
		for _, descriptor := range descriptors {
			if descriptor.Code == spec.SourceCode {
				return query.AdapterExecution(descriptor, spec)
			}
		}
		return nil, errorsx.ResourceNotFound("BI 数据源不存在")
	}
	var item *models.BiSource
	var model dto.ConfiguredSourceSchema
	item, model, err = c.findEnabledSource(ctx, scope.TenantID, spec.SourceCode)
	if err != nil {
		return nil, err
	}
	if err = c.requireHostClientAccess(ctx, item.Host); err != nil {
		return nil, err
	}
	var driver string
	driver, err = c.driverForSource(item)
	if err != nil {
		return nil, err
	}
	return query.CompileScoped(driver, item.MaxRows, model, spec, scope.ProjectCount())
}

// driverForSource 使用当前连接的实际方言，宿主客户端不能由表单伪造驱动。
func (c *BiSourceCase) driverForSource(item *models.BiSource) (string, error) {
	if item.Host != "" {
		return item.Driver, nil
	}
	client := c.GormClients[item.SourceName]
	if client == nil {
		return "", errorsx.InvalidArgument("BI 数据源绑定的数据库客户端不存在")
	}
	return client.Driver(), nil
}

// checkExecution 在执行前后核对定义完整性和当前修订，不在每次取数时重新拼 SQL。
func (c *BiSourceCase) checkExecution(ctx context.Context, scope bi.Scope, spec bi.QuerySpec, execution *dto.CardExecution) error {
	if execution.Version != 1 || execution.QueryHash != query.SpecHash(spec) {
		return errorsx.Conflict("卡片执行定义已变化，请刷新")
	}
	copyExecution := *execution
	err := query.Seal(&copyExecution)
	if err != nil {
		return err
	}
	if copyExecution.Hash != execution.Hash {
		return errorsx.Conflict("卡片执行定义校验失败")
	}
	if execution.Kind == "adapter" {
		var current *dto.CardExecution
		current, err = c.compile(ctx, scope, spec)
		if err != nil {
			return err
		}
		if current.Hash != execution.Hash {
			return errorsx.Conflict("公共指标已更新，请重新发布或刷新")
		}
		return nil
	}
	if execution.Kind != "configured_sql" || execution.ProjectCount != scope.ProjectCount() || c.registry.Has(spec.SourceCode) {
		return errorsx.PermissionDenied("卡片执行范围无效")
	}
	var item *models.BiSource
	var model dto.ConfiguredSourceSchema
	item, model, err = c.findEnabledSource(ctx, scope.TenantID, spec.SourceCode)
	if err != nil {
		return err
	}
	if err = c.requireHostClientAccess(ctx, item.Host); err != nil {
		return err
	}
	var driver string
	driver, err = c.driverForSource(item)
	if err != nil {
		return err
	}
	if execution.ProjectCount > 0 && !model.SupportsProjectScope() {
		return errorsx.PermissionDenied("BI 数据源未配置完整项目范围")
	}
	if driver != execution.Driver || model.ModelRevision != execution.ModelRevision || len(execution.Metrics) != len(spec.Measures) {
		return errorsx.Conflict("公共指标或模型已更新，请重新发布或刷新")
	}
	for _, selected := range execution.Metrics {
		found := false
		for _, metric := range model.Measures {
			if metric.Code == selected.Code && metric.Revision == selected.Revision {
				found = true
				break
			}
		}
		if !found {
			return errorsx.Conflict("公共指标已更新，请重新发布或刷新")
		}
	}
	return nil
}

// executeDefinition 使用保存的 SQL 和执行时绑定参数，候选模型预览不走当前版本校验。
func (c *BiSourceCase) executeDefinition(ctx context.Context, scope bi.Scope, spec bi.QuerySpec, execution *dto.CardExecution, days int32, now time.Time) (bi.QueryResult, error) {
	err := c.requireLiveScope(ctx, scope)
	if err != nil {
		return bi.QueryResult{}, err
	}
	if execution.Kind == "adapter" {
		if len(scope.ProjectIDs) > 0 {
			return bi.QueryResult{}, errorsx.PermissionDenied("BI 数据源未配置完整项目范围")
		}
		executionSpec := spec
		var descriptors []bi.SourceDescriptor
		descriptors, err = c.registry.List(ctx, scope)
		if err != nil {
			return bi.QueryResult{}, err
		}
		for _, descriptor := range descriptors {
			if descriptor.Code == spec.SourceCode {
				executionSpec = applyBiCardPeriod(spec, descriptor, days, now)
				break
			}
		}
		executionSpec.Limit = execution.Limit
		if executionSpec.TimeRange != nil {
			var start, end string
			start, end, err = executionTimeRange(executionSpec, 0, now, false)
			if err != nil {
				return bi.QueryResult{}, err
			}
			executionSpec.Filters = append(append([]bi.FilterSpec{}, executionSpec.Filters...), bi.FilterSpec{Field: executionSpec.TimeRange.Field, Operator: "between", Values: []string{start, end}})
			executionSpec.TimeRange = nil
		}
		var result bi.QueryResult
		result, err = c.registry.Execute(ctx, scope, executionSpec)
		if err != nil {
			return bi.QueryResult{}, err
		}
		if err = c.requireLiveScope(ctx, scope); err != nil {
			return bi.QueryResult{}, err
		}
		return result, nil
	}
	var item *models.BiSource
	item, _, err = c.findEnabledSource(ctx, scope.TenantID, spec.SourceCode)
	if err != nil {
		return bi.QueryResult{}, err
	}
	var database *configuredDatabase
	database, err = c.openSource(ctx, item)
	if err != nil {
		return bi.QueryResult{}, err
	}
	defer database.Close()
	var args []any
	args, err = bindExecutionParameters(execution, spec, scope, days, now)
	if err != nil {
		return bi.QueryResult{}, err
	}
	var result bi.QueryResult
	result, err = executeConfiguredDefinition(ctx, database, execution, args, execution.Limit)
	if err != nil {
		return bi.QueryResult{}, err
	}
	if err = c.requireLiveScope(ctx, scope); err != nil {
		return bi.QueryResult{}, err
	}
	return result, nil
}

// requireLiveScope 在执行前后按实际调用者的当前授权校验请求的数据范围。
func (c *BiSourceCase) requireLiveScope(ctx context.Context, scope bi.Scope) error {
	if c.projectScopeLoader == nil {
		return nil
	}
	authInfo, err := currentProjectAuth(ctx, c.BaseCase, c.projectScopeLoader)
	if err != nil {
		return err
	}
	if scope.TenantID != authInfo.TenantId {
		return errorsx.PermissionDenied("BI 执行项目范围不匹配")
	}
	if hasAllProjectsScope(authInfo) {
		return nil
	}
	if scope.ProjectID > 0 && len(scope.ProjectIDs) == 0 && projectAllowed(authInfo, scope.ProjectID) {
		return nil
	}
	if len(scope.ProjectIDs) > 0 && scope.ProjectID == 0 {
		allowed := allowedProjectIDs(authInfo)
		for _, id := range scope.ProjectIDs {
			if !slices.Contains(allowed, id) {
				return errorsx.PermissionDenied("BI 执行项目范围不匹配")
			}
		}
		return nil
	}
	return errorsx.PermissionDenied("BI 执行项目范围不匹配")
}

// requireModelPermission 在业务层检查公共模型管理权，覆盖所有传输及进程内调用。
func (c *BiSourceCase) requireModelPermission(ctx context.Context) error {
	authInfo, err := currentProjectAuth(ctx, c.BaseCase, c.projectScopeLoader)
	if err != nil {
		return err
	}
	if !hasAllProjectsScope(authInfo) || c.authorizer == nil {
		return errorsx.PermissionDenied("无权修改数据源公共指标")
	}
	tenant := engine.Tenant(authInfo.TenantCode)
	authzCtx := engine.ContextWithAuthClaims(ctx, &engine.AuthClaims{Tenant: &tenant})
	var allowed bool
	allowed, err = c.authorizer.IsAuthorized(authzCtx, engine.Subject(authInfo.RoleCode), engine.Action("PUT"), engine.Resource("/bi.admin.v1.BiSourceService/SaveBiSourceModel"), "")
	if err != nil {
		return errorsx.Internal("校验数据源模型权限失败").WithCause(err)
	}
	if !allowed {
		return errorsx.PermissionDenied("无权修改数据源公共指标")
	}
	return nil
}

// decodeExecution 读取当前闭合执行定义，不解释旧版本契约。
func decodeExecution(value string) (*dto.CardExecution, error) {
	var execution dto.CardExecution
	err := json.Unmarshal([]byte(value), &execution)
	if err != nil || execution.Version != 1 {
		return nil, errorsx.Conflict("卡片执行定义尚未生成，请重新问数保存")
	}
	return &execution, nil
}

// bindExecutionParameters 只从受信身份、保存的过滤配置和当前时间取得参数。
func bindExecutionParameters(execution *dto.CardExecution, spec bi.QuerySpec, scope bi.Scope, days int32, now time.Time) ([]any, error) {
	if execution.Kind == "configured_sql" && (execution.ProjectCount != scope.ProjectCount() || scope.ProjectID < 0 || scope.ProjectID > 0 && len(scope.ProjectIDs) > 0) {
		return nil, errorsx.PermissionDenied("BI 执行项目范围不匹配")
	}
	var err error
	if execution.ReportTimezone != "" {
		var location *time.Location
		location, err = time.LoadLocation(execution.ReportTimezone)
		if err != nil {
			return nil, errorsx.Conflict("BI 报表时区无效").WithCause(err)
		}
		now = now.In(location)
	}
	var start, end string
	start, end, err = executionTimeRange(spec, days, now, execution.TimeRangeInstant)
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, len(execution.Parameters))
	for index, parameter := range execution.Parameters {
		if parameter.Position != index+1 {
			return nil, errorsx.Internal("执行参数顺序无效")
		}
		switch parameter.Kind {
		case "scope":
			switch parameter.Field {
			case "tenant_id":
				args = append(args, scope.TenantID)
			case "project_id":
				projectID := scope.ProjectID
				if len(scope.ProjectIDs) > 0 && parameter.ValueIndex >= 0 && parameter.ValueIndex < len(scope.ProjectIDs) {
					projectID = scope.ProjectIDs[parameter.ValueIndex]
				}
				if execution.ProjectCount <= 0 || parameter.ValueIndex < 0 || parameter.ValueIndex >= execution.ProjectCount || projectID <= 0 {
					return nil, errorsx.PermissionDenied("BI 执行项目范围无效")
				}
				args = append(args, projectID)
			default:
				return nil, errorsx.Internal("执行身份参数无效")
			}
		case "hierarchy_root":
			args = append(args, parameter.RootID)
		case "filter":
			if parameter.FilterIndex < 0 || parameter.FilterIndex >= len(spec.Filters) || parameter.ValueIndex < 0 || parameter.ValueIndex >= len(spec.Filters[parameter.FilterIndex].Values) {
				return nil, errorsx.Internal("执行过滤参数无效")
			}
			value := spec.Filters[parameter.FilterIndex].Values[parameter.ValueIndex]
			if parameter.Contains {
				value = "%" + value + "%"
			}
			args = append(args, value)
		case "time_enabled":
			value := 0
			if start != "" && end != "" {
				value = 1
			}
			args = append(args, value)
		case "time_start", "time_end":
			var value any
			if start != "" && end != "" {
				bound := start
				if parameter.Kind == "time_end" {
					bound = end
				}
				if execution.TimeRangeUnixMillis {
					var point time.Time
					point, err = time.Parse(time.DateTime+".999999", bound)
					if err != nil {
						return nil, err
					}
					millis := point.UnixMilli()
					// 左闭右开区间将非整毫秒的边界向上取整，闭区间结束向下取整。
					if (parameter.Kind == "time_start" || spec.TimeRange != nil && spec.TimeRange.EndExclusive) && point.Nanosecond()%int(time.Millisecond) != 0 {
						millis++
					}
					value = millis
				} else {
					if execution.TimeRangeInstant && execution.Driver == "postgres" {
						bound += "+00:00"
					}
					value = bound
				}
			}
			args = append(args, value)
		case "time_override":
			value := 0
			if days != 0 {
				value = 1
			}
			args = append(args, value)
		default:
			return nil, errorsx.Internal("执行参数来源无效")
		}
	}
	return args, nil
}

// executionTimeRange 使用报表日历计算边界，实际时刻在绑定前才转换为 UTC。
func executionTimeRange(spec bi.QuerySpec, days int32, now time.Time, instant bool) (string, string, error) {
	const preciseLayout = time.DateTime + ".999999"
	format := func(value time.Time) string {
		if instant {
			value = value.UTC()
		}
		return value.Format(preciseLayout)
	}
	if days != 0 {
		if days != 7 && days != 30 {
			return "", "", errorsx.InvalidArgument("仅支持卡片配置、近7日或近30日")
		}
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		end := today.AddDate(0, 0, 1)
		if spec.TimeRange == nil || !spec.TimeRange.EndExclusive {
			end = end.Add(-time.Microsecond)
		}
		return format(today.AddDate(0, 0, 1-int(days))), format(end), nil
	}
	if spec.TimeRange == nil {
		return "", "", nil
	}
	resolve := func(value string) (string, error) {
		value = strings.TrimSpace(value)
		point, relative, err := resolveRelativeTime(value, now)
		if err != nil {
			return "", err
		}
		if !instant && !spec.TimeRange.EndExclusive {
			if relative {
				return point.Format(time.DateTime), nil
			}
			return value, nil
		}
		if !relative {
			point, err = parseBICalendarTime(value, now.Location(), instant)
			if err != nil {
				return "", err
			}
		}
		return format(point), nil
	}
	start, err := resolve(spec.TimeRange.Start)
	if err != nil {
		return "", "", err
	}
	var end string
	end, err = resolve(spec.TimeRange.End)
	if err != nil {
		return "", "", err
	}
	// 归一化后的边界按 UTC 或无时区日历排序，保留数据库支持的微秒精度。
	if spec.TimeRange.EndExclusive && end <= start {
		return "", "", errorsx.InvalidArgument("BI 时间范围结束必须晚于开始")
	}
	return start, end, nil
}

// parseBICalendarTime 校验日历边界，实际时刻允许显式偏移以区分回拨时的同名时刻。
func parseBICalendarTime(value string, location *time.Location, instant bool) (time.Time, error) {
	if instant {
		for _, layout := range []string{time.RFC3339Nano, time.DateTime + "Z07:00"} {
			if parsed, err := time.Parse(layout, value); err == nil {
				return parsed, nil
			}
		}
	} else {
		location = time.UTC
	}
	for _, layout := range []string{time.DateOnly, time.DateTime, "2006-01-02T15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, value, location); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, errorsx.InvalidArgument("BI 时间范围请使用日期或日期时间")
}
