import type { TreeOptionResponse_Option } from "@liujitcn/kratos-admin-system/rpc/common/v1/common";

/** 分离联动树的回显值和提交值，避免回填半选父级时自动勾上未授权的兄弟节点。 */
export function roleMenuSelection(options: TreeOptionResponse_Option[], selected: number[]) {
  const menus = new Set(selected);
  const parents = new Set<number>();
  let independent = false;

  function visit(node: TreeOptionResponse_Option) {
    if (!node.children?.length) return;
    for (const child of node.children) visit(child);
    if (node.children.some(child => menus.has(child.value))) {
      parents.add(node.value);
      menus.add(node.value);
    } else if (menus.has(node.value)) {
      // 独立分配的父节点本身有权限，不能按联动模式展开为全部子权限。
      independent = true;
    }
  }
  for (const node of options) visit(node);
  return {
    independent,
    checked: independent ? selected : selected.filter(id => !parents.has(id)),
    menus: [...menus]
  };
}
