import assert from "node:assert/strict";
import { test } from "node:test";
import { BaseMenuType } from "../src/rpc/system/admin/v1/common.js";
import { resolveAiAssistantPath } from "../src/components/ai/assistant-entry.js";

const chat = { name: "AiChat", path: "/ai/chat", type: BaseMenuType.BASE_MENU_TYPE_MENU };
const bi = { name: "BiAssistant", path: "/ai/bi-assistant", type: BaseMenuType.BASE_MENU_TYPE_MENU };
const custom = { name: "CustomAssistant", path: "/custom/assistant", type: BaseMenuType.BASE_MENU_TYPE_MENU };

test("AI 助手按字典地址打开有权限的页面，支持新增页面", () => {
  const menus = [chat, bi, custom];
  assert.equal(resolveAiAssistantPath(menus, chat.path, true), chat.path);
  assert.equal(resolveAiAssistantPath(menus, bi.path, true), bi.path);
  assert.equal(resolveAiAssistantPath(menus, custom.path, false), custom.path);
});

test("配置为空、菜单无权限或智能问数不可用时回退到 AI 对话", () => {
  assert.equal(resolveAiAssistantPath([chat, bi], "", true), chat.path);
  assert.equal(resolveAiAssistantPath([chat], custom.path, true), chat.path);
  assert.equal(resolveAiAssistantPath([chat, bi], bi.path, false), chat.path);
  assert.equal(resolveAiAssistantPath([custom], chat.path, true), undefined);
});

test("外链、协议相对地址和目录不可作为 AI 助手入口", () => {
  const external = { ...custom, type: BaseMenuType.BASE_MENU_TYPE_EXT_LINK };
  const remote = { ...custom, path: "//example.com/assistant" };
  const folder = { ...custom, type: BaseMenuType.BASE_MENU_TYPE_FOLDER };
  assert.equal(resolveAiAssistantPath([chat, external], external.path, true), chat.path);
  assert.equal(resolveAiAssistantPath([chat, remote], remote.path, true), chat.path);
  assert.equal(resolveAiAssistantPath([chat, folder], folder.path, true), chat.path);
});
