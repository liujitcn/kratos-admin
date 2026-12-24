import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { stripTypeScriptTypes } from "node:module";
import { join } from "node:path";
import test from "node:test";
import type { AiStreamEvent } from "../src/views/ai/chat/types.js";

test("终态立即释放发送状态，旧流结束不能覆盖审批后的新流", async () => {
  const source = await readFile(join(process.cwd(), "src/components/ai/useAiChatStream.ts"), "utf8");
  const body = stripTypeScriptTypes(source.replace(/^import[\s\S]*?;\n/gm, "").replace("export function", "function"));
  const handlers: Array<(event: AiStreamEvent) => void> = [];
  const release: Array<() => void> = [];
  const sending: boolean[] = [];
  const create = new Function(
    "onBeforeUnmount", "defAiMessageService", "readAiEventStream", "normalizeMessageList", "completeStreamingActivities",
    "replacePendingMessages", `${body}; return useAiChatStream;`
  )(
    () => undefined,
    { StreamAiMessage: async () => ({ body: {} }) },
    async (_body: unknown, handler: (event: AiStreamEvent) => void) => {
      handlers.push(handler);
      await new Promise<void>(resolve => release.push(resolve));
    },
    () => [],
    (messages: unknown) => messages,
    (messages: unknown) => messages
  );
  const chat = create({ messages: { value: { "1": [] } }, setSessionSending: (_id: string, value: boolean) => sending.push(value) });
  const payload = { text: "test", attachments: [] };
  const request = { providerID: 1, modelName: "test", knowledgeBaseIDs: [] };
  const first = chat.run("1", payload, request);
  await Promise.resolve();
  handlers[0]({ event: "approval_required", payload: { session_id: "1", message_id: "2", messages: [] } });
  assert.deepEqual(sending, [], "审批卡片出现时保留原流任务，等待同一流的后续事件");
  const next = chat.run("1", payload, request);
  await Promise.resolve();
  release[0]();
  await first;
  assert.deepEqual(sending, [], "旧流 finally 不能结束新请求");
  handlers[0]({ event: "finish", payload: { session_id: "1", message_id: "2", messages: [] } });
  assert.deepEqual(sending, [], "旧流的晚到事件必须忽略");
  handlers[1]({ event: "finish", payload: { session_id: "1", message_id: "3", messages: [] } });
  assert.deepEqual(sending, [false]);
  release[1]();
  await next;
});

test("审批要求后同一条流仍可接收最终消息", async () => {
  const source = await readFile(join(process.cwd(), "src/components/ai/useAiChatStream.ts"), "utf8");
  const body = stripTypeScriptTypes(source.replace(/^import[\s\S]*?;\n/gm, "").replace("export function", "function"));
  const handlers: Array<(event: AiStreamEvent) => void> = [];
  const release: Array<() => void> = [];
  const sending: boolean[] = [];
  const create = new Function(
    "onBeforeUnmount", "defAiMessageService", "readAiEventStream", "normalizeMessageList", "completeStreamingActivities",
    "replacePendingMessages", `${body}; return useAiChatStream;`
  )(
    () => undefined,
    { StreamAiMessage: async () => ({ body: {} }) },
    async (_body: unknown, handler: (event: AiStreamEvent) => void) => {
      handlers.push(handler);
      await new Promise<void>(resolve => release.push(resolve));
    },
    () => [],
    (messages: unknown) => messages,
    (messages: unknown) => messages
  );
  const chat = create({ messages: { value: { "1": [] } }, setSessionSending: (_id: string, value: boolean) => sending.push(value) });
  const run = chat.run("1", { text: "test", attachments: [] }, { providerID: 1, modelName: "test", knowledgeBaseIDs: [] });
  await Promise.resolve();
  handlers[0]({ event: "approval_required", payload: { session_id: "1", message_id: "2", messages: [] } });
  assert.deepEqual(sending, [], "审批等待期间保留当前流任务，避免其被 abort");
  handlers[0]({ event: "finish", payload: { session_id: "1", message_id: "2", messages: [] } });
  assert.deepEqual(sending, [false], "同一条流完成后才释放发送状态");
  release[0]();
  await run;
});

test("断线保留正文并继续补读同一条消息，手动恢复不会重发请求", async () => {
  const source = await readFile(join(process.cwd(), "src/components/ai/useAiChatStream.ts"), "utf8");
  const body = stripTypeScriptTypes(source.replace(/^import[\s\S]*?;\n/gm, "").replace("export function", "function"));
  const message = { id: "2", role: "ai", key: "2:ai", content: "已收到的正文", progressState: "streaming", recovery: "" };
  const messages = { value: { "1": [message] } };
  const recoveryStates: string[] = [];
  let sent = 0;
  const create = new Function(
    "onBeforeUnmount", "defAiMessageService", "readAiEventStream", "readAiMessageEvents", "ensureStreamingMessage",
    "upsertStreamingActivity", "t", `${body}; return useAiChatStream;`
  )(
    () => undefined,
    { StreamAiMessage: async () => { sent++; return { body: {} }; } },
    async (_body: unknown, handler: (event: AiStreamEvent) => void) => {
      handler({ event: "activity", payload: { session_id: "1", message_id: "2" } });
      throw new Error("断流");
    },
    async () => {
      const item = messages.value["1"][0];
      assert.equal(item.content, "已收到的正文");
      recoveryStates.push(item.recovery);
      throw new Error("暂时无法补读");
    },
    (current: unknown) => current,
    (current: unknown) => current,
    (key: string) => key
  );
  const chat = create({ messages, setSessionSending: () => undefined });
  await chat.run("1", { text: "test", attachments: [] }, { providerID: 1, modelName: "test", knowledgeBaseIDs: [] });
  assert.equal(messages.value["1"][0].recovery, "disconnected");
  await chat.recover("1", "2");
  assert.deepEqual(recoveryStates, ["reconnecting", "reconnecting"]);
  assert.equal(sent, 1);
  assert.equal(messages.value["1"][0].recovery, "disconnected");
});

test("停止生成调用服务端停止接口，终态由服务端事件收敛", async () => {
  const source = await readFile(join(process.cwd(), "src/components/ai/useAiChatStream.ts"), "utf8");
  const body = stripTypeScriptTypes(source.replace(/^import[\s\S]*?;\n/gm, "").replace("export function", "function"));
  const handlers: Array<(event: AiStreamEvent) => void> = [];
  const release: Array<() => void> = [];
  const stopped: Array<{ session_id: string; message_id: string }> = [];
  const errors: Error[] = [];
  const create = new Function(
    "onBeforeUnmount", "defAiMessageService", "readAiEventStream", "normalizeMessageList", "completeStreamingActivities",
    "replacePendingMessages", `${body}; return useAiChatStream;`
  )(
    () => undefined,
    {
      StreamAiMessage: async () => ({ body: {} }),
      StopAiMessage: async (request: { session_id: string; message_id: string }) => {
        stopped.push(request);
        return { messages: [] };
      }
    },
    async (_body: unknown, handler: (event: AiStreamEvent) => void) => {
      handlers.push(handler);
      await new Promise<void>(resolve => release.push(resolve));
    },
    (list: Array<{ id: string; output_content?: { content?: string } }>) => (list ?? []).map(item => ({
      id: item.id,
      role: "ai",
      content: item.output_content?.content ?? ""
    })),
    (messages: unknown) => messages,
    (_current: unknown, next: unknown) => next
  );
  const messages = { value: { "1": [] as Array<{ id?: string; role?: string; content?: string }> } };
  const chat = create({
    messages,
    setSessionSending: () => undefined,
    onError: (error: Error) => errors.push(error)
  });
  const run = chat.run("1", { text: "test", attachments: [] }, { providerID: 1, modelName: "test", knowledgeBaseIDs: [] });
  await Promise.resolve();
  handlers[0]({ event: "activity", payload: { session_id: "1", message_id: "2" } });
  await chat.stop("1");
  assert.deepEqual(stopped, [{ session_id: "1", message_id: "2" }], "停止生成必须调用服务端停止接口");
  assert.equal(errors.length, 0);
  handlers[0]({
    event: "error",
    payload: {
      session_id: "1",
      message_id: "2",
      messages: [{ id: "2", role: "ai", output_content: { content: "本次生成已停止" } }] as never[]
    }
  });
  release[0]();
  await run;
  assert.equal(messages.value["1"].length, 1);
  assert.equal(messages.value["1"][0].content, "本次生成已停止");
});
