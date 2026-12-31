import assert from "node:assert/strict";
import { test } from "node:test";
import type { TreeOptionResponse_Option } from "../src/rpc/common/v1/common.js";
import { roleMenuSelection } from "../src/views/base/role/menu-selection.js";

/** 构造包含页面和按钮的菜单树。 */
function node(value: number, ...children: TreeOptionResponse_Option[]): TreeOptionResponse_Option {
  return { value, label: String(value), children, disabled: false, has_children: children.length > 0 };
}

const options = [node(99000000, node(99010000), node(99100000, node(99100100, node(99100101), node(99100102))))];

test("联动勾选按钮补全半选祖先，编辑回显不扩大授权", () => {
  const { menus } = roleMenuSelection(options, [99100101]);
  assert.deepEqual(menus, [99100101, 99100100, 99100000, 99000000]);
  const edit = roleMenuSelection(options, menus);
  assert.deepEqual(edit.checked, [99100101]);
  assert.equal(edit.independent, false);
  assert.deepEqual(roleMenuSelection(options, edit.checked).menus, menus);
  assert.deepEqual(roleMenuSelection(options, []).menus, []);
});

test("单独授权父页面时保留精确选项，不给子按钮授权", () => {
  const ids = [99000000, 99100000, 99100100];
  const edit = roleMenuSelection(options, ids);
  assert.equal(edit.independent, true);
  assert.deepEqual(edit.checked, ids);
});
