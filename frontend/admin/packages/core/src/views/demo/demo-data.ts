/**
 * Demo 演示模块共享的静态 mock 数据与类型。
 *
 * 约定：
 * - 全部数据纯前端静态维护，不调用任何后端接口；真实项目中对应字段来自 RPC 返回结构。
 * - 记录内容本身是业务数据，展示用名称通过语言键生成，切换语言后同步更新。
 * - avatar 使用内联 SVG data URL，避免依赖外网图片服务，离线环境也能渲染图片列。
 */

import { t } from "@/locales";

/** Demo 通用状态值：与 base.v1 Status 枚举保持一致（1 启用 / 2 禁用），core 不反向依赖业务 RPC。 */
export const STATUS_ENABLE = 1;
/** 禁用状态值。 */
export const STATUS_DISABLE = 2;

/**
 * 用 canvas 生成 PNG base64 头像 data URL。
 * 图片列的 formatSrc 只放行 base64 位图（png/jpeg/webp 等），
 * 因此不能用 svg+xml 文本；canvas 生成可离线渲染且通过安全校验。
 */
function makeAvatar(background: string, text: string): string {
  const size = 80;
  const canvas = document.createElement("canvas");
  canvas.width = size;
  canvas.height = size;
  const ctx = canvas.getContext("2d");
  if (!ctx) return "";
  ctx.beginPath();
  if (typeof ctx.roundRect === "function") {
    ctx.roundRect(0, 0, size, size, 16);
  } else {
    ctx.rect(0, 0, size, size);
  }
  ctx.fillStyle = background;
  ctx.fill();
  ctx.fillStyle = "#ffffff";
  ctx.font = "30px sans-serif";
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  ctx.fillText(text, size / 2, size / 2 + 2);
  return canvas.toDataURL("image/png");
}

/** Demo 员工记录，左树右表页面的行数据结构。 */
export interface DemoEmployee {
  /** 员工ID。 */
  id: number;
  /** 姓名列表格首列。 */
  name: string;
  /** 所属部门ID，关联左侧部门树的 id。 */
  dept_id: number;
  /** 邮箱，演示普通文本列。 */
  email: string;
  /** 手机号。 */
  phone: string;
  /** 头像，演示 cellType: "image" 图片列。 */
  avatar: string;
  /** 薪资（单位：分），演示 cellType: "money" 金额列，金额列按分换算展示。 */
  salary: number;
  /** 状态，1 启用 / 0 停用，演示 cellType: "status" 状态开关列。 */
  status: number;
  /** 入职日期，演示日期区间搜索。 */
  entry_date: string;
}

/** Demo 项目记录，纯表格页面的行数据结构。 */
export interface DemoProject {
  /** 项目ID。 */
  id: number;
  /** 项目名称，演示 input 搜索 + tag 标签列。 */
  name: string;
  /** 项目等级，演示 tag: true + enum tagType 标签列。 */
  level: string;
  /** 负责人。 */
  owner: string;
  /** 状态，1 启用 / 0 停用。 */
  status: number;
  /** 预算金额（单位：分），演示 cellType: "money" 金额列，金额列按分换算展示。 */
  budget: number;
  /** 任务总数，放在多级表头“任务情况”下。 */
  task_total: number;
  /** 完成进度（0-100），演示 render 自定义渲染进度条列。 */
  progress: number;
  /** 所属城市（演示级联选择搜索），格式：省份/城市。 */
  region: string[];
  /** 创建时间，演示日期区间搜索。 */
  created_at: string;
}

/** Demo 目录节点，树形表格页面的行数据结构（children 内嵌子级行）。 */
export interface DemoCatalog {
  /** 节点ID。 */
  id: number;
  /** 目录名称，作为树形展开列。 */
  name: string;
  /** 编码。 */
  code: string;
  /** 负责人。 */
  owner: string;
  /** 状态，1 启用 / 0 停用。 */
  status: number;
  /** 文档数量。 */
  doc_count: number;
  /** 子级目录，树形表格通过 tree-props.children 识别。 */
  children?: DemoCatalog[];
}

/** 部门树节点，左侧 TreeFilter 静态数据结构。 */
export interface DemoDeptNode {
  /** 部门ID，字符串形式以匹配 TreeFilter 默认选中逻辑。 */
  id: string;
  /** 部门名称。 */
  name: string;
  /** 部门人数，展示在树节点右侧。 */
  count: number;
  /** 子部门。 */
  children?: DemoDeptNode[];
}

/** 详情抽屉单条字段：label 走 t() 文案，value 为记录内容。 */
export interface DemoDetailField {
  /** 字段名称。 */
  label: string;
  /** 字段值。 */
  value: string;
  /** 是否用 el-tag 展示。 */
  tag?: boolean;
  /** el-tag 展示类型（success/info/warning/danger）。 */
  tagType?: "success" | "info" | "warning" | "danger";
}

/** 详情抽屉信息分组，一组对应一个 el-descriptions 区块。 */
export interface DemoDetailSection {
  /** 分组标题。 */
  title: string;
  /** 分组内字段。 */
  fields: DemoDetailField[];
}

/** 详情抽屉入参模型，由各页面从行数据组装。 */
export interface DemoDetailModel {
  /** 抽屉标题。 */
  title: string;
  /** 基本信息分组。 */
  sections: DemoDetailSection[];
  /** 流程步骤，演示 el-steps。 */
  steps: { title: string; description: string }[];
  /** 操作时间线，演示 el-timeline。 */
  timeline: { title: string; timestamp: string; type: "primary" | "success" | "warning" | "danger" | "info" }[];
  /** 原始数据，演示 JSON 预览。 */
  raw: Record<string, unknown>;
}

interface DemoTreeNode {
  value?: string;
  labelKey: string;
  children?: DemoTreeNode[];
}

const demoDeptTreeSource = [
  {
    id: "1",
    labelKey: "core.demo.data.dept.engineering",
    count: 12,
    children: [
      { id: "11", labelKey: "core.demo.data.dept.frontend", count: 5 },
      { id: "12", labelKey: "core.demo.data.dept.backend", count: 7 }
    ]
  },
  {
    id: "2",
    labelKey: "core.demo.data.dept.product",
    count: 6,
    children: [
      { id: "21", labelKey: "core.demo.data.dept.product_design", count: 3 },
      { id: "22", labelKey: "core.demo.data.dept.user_experience", count: 3 }
    ]
  },
  { id: "3", labelKey: "core.demo.data.dept.operations", count: 4 }
];

/** 获取当前语言的部门树静态数据。 */
export function getDemoDeptTree(): DemoDeptNode[] {
  return demoDeptTreeSource.map(dept => ({
    id: dept.id,
    name: t(dept.labelKey),
    count: dept.count,
    children: dept.children?.map(child => ({ id: child.id, name: t(child.labelKey), count: child.count }))
  }));
}

const demoEmployeesSource: Array<Omit<DemoEmployee, "name" | "avatar"> & { nameKey: string; avatarText: string; avatarColor: string }> = [
  { id: 1, nameKey: "core.demo.data.person.chenmo", avatarText: "CM", avatarColor: "#409eff", dept_id: 11, email: "chenmo@demo.com", phone: "13800000001", salary: 1800000, status: STATUS_ENABLE, entry_date: "2023-03-15" },
  { id: 2, nameKey: "core.demo.data.person.linwan", avatarText: "LW", avatarColor: "#67c23a", dept_id: 11, email: "linwan@demo.com", phone: "13800000002", salary: 1650000, status: STATUS_ENABLE, entry_date: "2023-07-01" },
  { id: 3, nameKey: "core.demo.data.person.suci", avatarText: "SC", avatarColor: "#e6a23c", dept_id: 12, email: "suci@demo.com", phone: "13800000003", salary: 2100000, status: STATUS_ENABLE, entry_date: "2022-11-20" },
  { id: 4, nameKey: "core.demo.data.person.guyan", avatarText: "GY", avatarColor: "#f56c6c", dept_id: 12, email: "guyan@demo.com", phone: "13800000004", salary: 1950000, status: STATUS_DISABLE, entry_date: "2021-06-08" },
  { id: 5, nameKey: "core.demo.data.person.shenzhou", avatarText: "SZ", avatarColor: "#909399", dept_id: 21, email: "shenzhou@demo.com", phone: "13800000005", salary: 1500000, status: STATUS_ENABLE, entry_date: "2024-01-10" },
  { id: 6, nameKey: "core.demo.data.person.yezhen", avatarText: "YZ", avatarColor: "#409eff", dept_id: 21, email: "yezhen@demo.com", phone: "13800000006", salary: 1580000, status: STATUS_ENABLE, entry_date: "2024-04-22" },
  { id: 7, nameKey: "core.demo.data.person.jiangli", avatarText: "JL", avatarColor: "#67c23a", dept_id: 22, email: "jiangli@demo.com", phone: "13800000007", salary: 1420000, status: STATUS_DISABLE, entry_date: "2024-09-01" },
  { id: 8, nameKey: "core.demo.data.person.wenxu", avatarText: "WX", avatarColor: "#e6a23c", dept_id: 3, email: "wenxu@demo.com", phone: "13800000008", salary: 1280000, status: STATUS_ENABLE, entry_date: "2025-02-14" },
  { id: 9, nameKey: "core.demo.data.person.bailu", avatarText: "BL", avatarColor: "#f56c6c", dept_id: 3, email: "bailu@demo.com", phone: "13800000009", salary: 1350000, status: STATUS_ENABLE, entry_date: "2025-03-30" },
  { id: 10, nameKey: "core.demo.data.person.zhuyu", avatarText: "ZY", avatarColor: "#909399", dept_id: 11, email: "zhuyu@demo.com", phone: "13800000010", salary: 1720000, status: STATUS_ENABLE, entry_date: "2023-12-05" }
];

/** 获取当前语言的员工静态数据。 */
export function getDemoEmployees(): DemoEmployee[] {
  return demoEmployeesSource.map(({ nameKey, avatarText, avatarColor, ...row }) => ({
    ...row,
    name: t(nameKey),
    avatar: makeAvatar(avatarColor, avatarText)
  }));
}

/** 项目等级枚举选项：同时用于标签列展示与搜索下拉、表单单选。 */
export const demoLevelOptions = [
  { label: "S", value: "S", tagType: "danger" },
  { label: "A", value: "A", tagType: "warning" },
  { label: "B", value: "B", tagType: "primary" },
  { label: "C", value: "C", tagType: "info" }
];

const demoRegionTreeSource: DemoTreeNode[] = [
  {
    value: "zhejiang",
    labelKey: "core.demo.data.region.zhejiang",
    children: [
      { value: "hangzhou", labelKey: "core.demo.data.region.hangzhou" },
      { value: "ningbo", labelKey: "core.demo.data.region.ningbo" }
    ]
  },
  {
    value: "guangdong",
    labelKey: "core.demo.data.region.guangdong",
    children: [
      { value: "shenzhen", labelKey: "core.demo.data.region.shenzhen" },
      { value: "guangzhou", labelKey: "core.demo.data.region.guangzhou" }
    ]
  },
  {
    value: "sichuan",
    labelKey: "core.demo.data.region.sichuan",
    children: [{ value: "chengdu", labelKey: "core.demo.data.region.chengdu" }]
  }
];

/** 获取当前语言的城市级联静态数据。 */
export function getDemoRegionTree() {
  return demoRegionTreeSource.map(province => ({
    value: province.value as string,
    label: t(province.labelKey),
    children: province.children?.map(city => ({ value: city.value as string, label: t(city.labelKey) }))
  }));
}

const demoOwnerGroupTreeSource: DemoTreeNode[] = [
  {
    value: "engineering",
    labelKey: "core.demo.data.team.engineering",
    children: [
      { value: "frontend", labelKey: "core.demo.data.team.frontend" },
      { value: "backend", labelKey: "core.demo.data.team.backend" }
    ]
  },
  {
    value: "product",
    labelKey: "core.demo.data.team.product",
    children: [
      { value: "design", labelKey: "core.demo.data.team.design" },
      { value: "research", labelKey: "core.demo.data.team.research" }
    ]
  },
  { value: "operations", labelKey: "core.demo.data.team.operations" }
];

/** 获取当前语言的团队树静态数据。 */
export function getDemoOwnerGroupTree() {
  return demoOwnerGroupTreeSource.map(team => ({
    value: team.value as string,
    label: t(team.labelKey),
    children: team.children?.map(child => ({ value: child.value as string, label: t(child.labelKey) }))
  }));
}

const demoProjectsSource: Array<Omit<DemoProject, "name" | "owner"> & { nameKey: string; ownerKey: string }> = [
  { id: 1, nameKey: "core.demo.data.project.stardust", ownerKey: "core.demo.data.person.chenmo", level: "S", status: STATUS_ENABLE, budget: 128000000, task_total: 46, progress: 82, region: ["zhejiang", "hangzhou"], created_at: "2025-01-06 09:30:00" },
  { id: 2, nameKey: "core.demo.data.project.firefly", ownerKey: "core.demo.data.person.suci", level: "A", status: STATUS_ENABLE, budget: 66000000, task_total: 32, progress: 64, region: ["guangdong", "shenzhen"], created_at: "2025-02-11 14:20:00" },
  { id: 3, nameKey: "core.demo.data.project.evergreen", ownerKey: "core.demo.data.person.guyan", level: "B", status: STATUS_DISABLE, budget: 42000000, task_total: 28, progress: 35, region: ["sichuan", "chengdu"], created_at: "2025-03-02 10:00:00" },
  { id: 4, nameKey: "core.demo.data.project.moments", ownerKey: "core.demo.data.person.linwan", level: "C", status: STATUS_ENABLE, budget: 15000000, task_total: 12, progress: 90, region: ["zhejiang", "ningbo"], created_at: "2025-04-18 16:45:00" },
  { id: 5, nameKey: "core.demo.data.project.polaris", ownerKey: "core.demo.data.person.shenzhou", level: "A", status: STATUS_ENABLE, budget: 73000000, task_total: 38, progress: 58, region: ["guangdong", "guangzhou"], created_at: "2025-05-09 11:15:00" },
  { id: 6, nameKey: "core.demo.data.project.baize", ownerKey: "core.demo.data.person.yezhen", level: "S", status: STATUS_ENABLE, budget: 156000000, task_total: 52, progress: 47, region: ["zhejiang", "hangzhou"], created_at: "2025-06-01 08:40:00" },
  { id: 7, nameKey: "core.demo.data.project.awakening", ownerKey: "core.demo.data.person.jiangli", level: "B", status: STATUS_DISABLE, budget: 38000000, task_total: 22, progress: 20, region: ["sichuan", "chengdu"], created_at: "2025-06-25 13:30:00" },
  { id: 8, nameKey: "core.demo.data.project.cloudstep", ownerKey: "core.demo.data.person.wenxu", level: "C", status: STATUS_ENABLE, budget: 21000000, task_total: 16, progress: 73, region: ["zhejiang", "hangzhou"], created_at: "2025-07-14 15:10:00" },
  { id: 9, nameKey: "core.demo.data.project.rainlog", ownerKey: "core.demo.data.person.bailu", level: "B", status: STATUS_ENABLE, budget: 34000000, task_total: 24, progress: 66, region: ["guangdong", "shenzhen"], created_at: "2025-08-03 09:55:00" },
  { id: 10, nameKey: "core.demo.data.project.release", ownerKey: "core.demo.data.person.zhuyu", level: "A", status: STATUS_ENABLE, budget: 89000000, task_total: 41, progress: 51, region: ["zhejiang", "ningbo"], created_at: "2025-08-20 10:25:00" },
  { id: 11, nameKey: "core.demo.data.project.backup", ownerKey: "core.demo.data.person.chenmo", level: "C", status: STATUS_DISABLE, budget: 12000000, task_total: 9, progress: 15, region: ["sichuan", "chengdu"], created_at: "2025-09-01 14:00:00" },
  { id: 12, nameKey: "core.demo.data.project.drive", ownerKey: "core.demo.data.person.suci", level: "B", status: STATUS_ENABLE, budget: 45000000, task_total: 27, progress: 88, region: ["guangdong", "guangzhou"], created_at: "2025-09-12 17:35:00" }
];

/** 获取当前语言的项目静态数据。 */
export function getDemoProjects(): DemoProject[] {
  return demoProjectsSource.map(({ nameKey, ownerKey, ...row }) => ({
    ...row,
    name: t(nameKey),
    owner: t(ownerKey)
  }));
}

interface DemoCatalogSourceNode {
  id: number;
  nameKey: string;
  code: string;
  ownerKey: string;
  status: number;
  doc_count: number;
  children?: DemoCatalogSourceNode[];
}

const demoCatalogTreeSource: DemoCatalogSourceNode[] = [
  {
    id: 1,
    nameKey: "core.demo.data.catalog.product",
    code: "prod-doc",
    ownerKey: "core.demo.data.person.shenzhou",
    status: STATUS_ENABLE,
    doc_count: 32,
    children: [
      {
        id: 11,
        nameKey: "core.demo.data.catalog.requirements",
        code: "prod-doc-req",
        ownerKey: "core.demo.data.person.yezhen",
        status: STATUS_ENABLE,
        doc_count: 12,
        children: [
          { id: 111, nameKey: "core.demo.data.catalog.requirements_v3", code: "prod-doc-req-v3", ownerKey: "core.demo.data.person.yezhen", status: STATUS_ENABLE, doc_count: 8 },
          { id: 112, nameKey: "core.demo.data.catalog.archive", code: "prod-doc-req-arch", ownerKey: "core.demo.data.person.jiangli", status: STATUS_DISABLE, doc_count: 4 }
        ]
      },
      { id: 12, nameKey: "core.demo.data.catalog.design", code: "prod-doc-ui", ownerKey: "core.demo.data.person.zhuyu", status: STATUS_ENABLE, doc_count: 20 }
    ]
  },
  {
    id: 2,
    nameKey: "core.demo.data.catalog.technical",
    code: "tech-doc",
    ownerKey: "core.demo.data.person.chenmo",
    status: STATUS_ENABLE,
    doc_count: 58,
    children: [
      { id: 21, nameKey: "core.demo.data.catalog.architecture", code: "tech-doc-arch", ownerKey: "core.demo.data.person.suci", status: STATUS_ENABLE, doc_count: 15 },
      { id: 22, nameKey: "core.demo.data.catalog.api", code: "tech-doc-api", ownerKey: "core.demo.data.person.guyan", status: STATUS_ENABLE, doc_count: 36 },
      { id: 23, nameKey: "core.demo.data.catalog.operations", code: "tech-doc-ops", ownerKey: "core.demo.data.person.bailu", status: STATUS_DISABLE, doc_count: 7 }
    ]
  },
  { id: 3, nameKey: "core.demo.data.catalog.testing", code: "qa-doc", ownerKey: "core.demo.data.person.linwan", status: STATUS_ENABLE, doc_count: 21 },
  { id: 4, nameKey: "core.demo.data.catalog.deprecated", code: "deprecated", ownerKey: "core.demo.data.person.wenxu", status: STATUS_DISABLE, doc_count: 0 }
];

/** 获取当前语言的目录树静态数据。 */
export function getDemoCatalogTree(): DemoCatalog[] {
  const localize = (node: DemoCatalogSourceNode): DemoCatalog => ({
    id: node.id,
    name: t(node.nameKey),
    code: node.code,
    owner: t(node.ownerKey),
    status: node.status,
    doc_count: node.doc_count,
    children: node.children?.map(localize)
  });
  return demoCatalogTreeSource.map(localize);
}
