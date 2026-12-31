import assert from "node:assert/strict";
import test from "node:test";
import { createAdminAgreementConfirmation, requiresAdminAgreement } from "../src/utils/adminAgreement.js";

test("并发和晚到的业务请求共享一次成功确认", async () => {
  const controller = createAdminAgreementConfirmation();
  const revision = controller.revision;
  const first = controller.wait(revision);
  assert.equal(controller.wait(revision), first);
  controller.pending.value?.finish(true);
  assert.equal(await first, true);
  assert.equal(await controller.wait(revision), true);
  assert.equal(controller.pending.value, undefined);
});

test("取消不会重放已等待的请求，也不会为同一批晚到响应重开弹窗", async () => {
  const controller = createAdminAgreementConfirmation();
  const revision = controller.revision;
  const first = controller.wait(revision);
  const stale = controller.pending.value;
  stale?.finish(false);
  assert.equal(await first, false);
  assert.equal(await controller.wait(revision), false);
  const next = controller.wait(controller.revision);
  stale?.finish(true);
  assert.ok(controller.pending.value);
  controller.pending.value.finish(true);
  assert.equal(await next, true);
});

test("普通请求和下载响应使用相同的协议确认信号", async () => {
  const payload = { metadata: { agreement_confirmation_required: "true" } };
  assert.equal(await requiresAdminAgreement(payload), true);
  assert.equal(await requiresAdminAgreement(new Blob([JSON.stringify(payload)])), true);
  assert.equal(await requiresAdminAgreement(new Blob(["invalid json"])), false);
  assert.equal(await requiresAdminAgreement({ metadata: { password_change_required: "true" } }), false);
});
