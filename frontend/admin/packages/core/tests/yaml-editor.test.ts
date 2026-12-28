import assert from "node:assert/strict";
import test from "node:test";
import { EditorState } from "@codemirror/state";
import { trimYamlBlankLines } from "../src/components/YamlEditor/blankLines.js";

test("粘贴 YAML 时只去掉文档首尾空行，保留缩进、行末空格和中间空行", () => {
  const state = EditorState.create({ extensions: [trimYamlBlankLines] });
  const yaml = "  data: |\n    first\n\n    last  ";
  const pasted = state.update(state.replaceSelection(`\r\n \t\r\n${yaml}\r\n  \r\n`), { userEvent: "input.paste" });
  assert.equal(pasted.newDoc.toString(), yaml);
  assert.equal(pasted.newSelection.main.head, yaml.length);
});

test("在 YAML 正文中粘贴片段时保留分隔行", () => {
  const state = EditorState.create({ doc: "a: 1\nb: 2", selection: { anchor: 5 }, extensions: [trimYamlBlankLines] });
  const pasted = state.update(state.replaceSelection("\nc: 3\n\n"), { userEvent: "input.paste" });
  assert.equal(pasted.newDoc.toString(), "a: 1\n\nc: 3\n\nb: 2");
});

test("手动回车可继续输入，失焦后再去掉末尾空行", () => {
  const state = EditorState.create({ doc: "a: 1", extensions: [trimYamlBlankLines] });
  const typed = state.update({ changes: { from: 4, insert: "\n  " }, userEvent: "input.type" });
  assert.equal(typed.newDoc.toString(), "a: 1\n  ");
  assert.equal(typed.state.update({ userEvent: "yaml.trim" }).newDoc.toString(), "a: 1");
});

test("清理全空白和已无首尾空行的 YAML", () => {
  for (const doc of ["", "  ", "\t\n \n", "\na: 1", "a: 1\n", "a: 1"]) {
    const state = EditorState.create({ doc, extensions: [trimYamlBlankLines] });
    const cleaned = state.update({ userEvent: "yaml.trim" });
    assert.equal(cleaned.newDoc.toString(), doc.trim());
    assert.equal(cleaned.docChanged, doc !== doc.trim());
  }
});
