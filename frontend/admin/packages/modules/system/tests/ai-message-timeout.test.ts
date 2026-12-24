import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { stripTypeScriptTypes } from "node:module";
import test from "node:test";

test("管理端重新生成和审批执行使用独立于普通请求的有限超时", async () => {
  const source = await readFile("src/api/base/v1/ai_message.ts", "utf8");
  const body = stripTypeScriptTypes(source.replace(/^import[\s\S]*?;\n/gm, "").replace(/^export /gm, ""));
  const results: { url: string; method: string; timeout?: number }[] = [];
  const service = new Function("service", `${body}; return defAiMessageService;`)((config: (typeof results)[number]) => {
    results.push(config);
    return Promise.resolve({});
  });
  const request = { session_id: "1", message_id: "2" };
  await service.UpdateAiMessage({ ...request, content: "编辑后的问题" });
  await service.RetryAiUserMessage(request);
  await service.RegenerateAiMessage(request);
  await service.DecideAiToolApproval({ ...request, approval_id: "test", approved: true });
  await service.ListAiMessageEvent(request);
  await service.DeleteAiMessage(request);

  for (const { method, url, timeout } of results.slice(0, 4)) {
    assert.equal(timeout, 1_800_000, `${method} ${url} 应使用 AI 回复专用的 30 分钟上限`);
  }
  assert.deepEqual(results.slice(4).map(({ timeout }) => timeout), [undefined, undefined], "补读和删除仍使用普通请求超时");
});
