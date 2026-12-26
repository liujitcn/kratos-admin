import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { runInNewContext } from "node:vm";
import ts from "typescript";
import * as vue from "vue";
import { compileScript, parse } from "vue/compiler-sfc";

/** 编译页面字段和表单组件，保留真实的 Vue 属性透传与事件绑定。 */
function loadComponent(filename: string, imports: Record<string, unknown>, inlineTemplate = true) {
  const { descriptor } = parse(readFileSync(filename, "utf8"), { filename });
  const script = compileScript(descriptor, { id: filename, inlineTemplate });
  const exports: Record<string, any> = {};
  const code = ts.transpileModule(script.content, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  });
  runInNewContext(code.outputText, { exports, require: (name: string) => imports[name] ?? {} });
  return exports.default;
}

for (const provider of ["oauth", "message"]) {
  test(`${provider} 表单直接显示标识，按需查看密钥且仅提交用户修改`, async context => {
    const calls: unknown[][] = [];
    let input!: Record<string, any>;
    let toggle!: () => Promise<void>;
    const components: Record<string, vue.Component> = {
      "el-input": vue.defineComponent({
        props: ["type", "modelValue"],
        render() {
          input = { ...this.$props, ...this.$attrs };
          return vue.h("div", this.$slots.suffix?.());
        }
      }),
      "el-icon": props => {
        toggle = props.onClick;
        return null;
      }
    };
    const imports = {
      vue: { ...vue, resolveComponent: (name: string) => components[name] ?? name },
      "@liujitcn/kratos-admin-core": { t: (key: string) => key },
      "@liujitcn/kratos-admin-core/auth": { useAuthButtons: () => ({}) },
      "@liujitcn/kratos-admin-core/tenant": { useTenantScope: () => ({}) },
      "@liujitcn/kratos-admin-system/components/i18n/dynamicI18n": { normalizeDynamicI18ns: () => [] },
      "@liujitcn/kratos-admin-system/rpc/common/v1/enum": { Status: {} },
      "@/utils/secretCrypto": {
        revealSecret: async (...args: unknown[]) => {
          calls.push(args);
          return "saved-fixture";
        }
      }
    };
    const page = loadComponent(`src/views/base/${provider}-provider/index.vue`, imports, false);
    const { dialog, formFields, formData } = page.setup({}, { expose: () => undefined });
    dialog.editing = true;
    Object.assign(formData, { id: 17, secret_configured: true });
    const dir = "../../core/src/components/ProForm/components/";
    const item = loadComponent(dir + "ProFormItem.vue", {
      ...imports,
      "@/components/ProForm/components/SecretInput.vue": {
        __esModule: true,
        default: loadComponent(dir + "SecretInput.vue", imports)
      }
    });
    const identifier = formFields.value.find(field => field.prop === "client_id");
    const secret = formFields.value.find(field => field.prop === "client_secret");
    const renderer = vue.createRenderer({
      patchProp: () => undefined,
      insert: () => undefined,
      remove: () => undefined,
      createElement: () => ({}),
      createText: () => ({}),
      createComment: () => ({}),
      setText: () => undefined,
      setElementText: () => undefined,
      parentNode: () => null,
      nextSibling: () => null
    });
    const app = renderer.createApp({ render: () => vue.h("div", [vue.h(item, { field: secret, model: formData })]) });
    app.mount({});
    context.after(() => app.unmount());

    assert.equal(identifier.component, "input");
    assert.equal(identifier.props.type ?? "text", "text");
    assert.equal(input.type, "password");
    assert.equal(calls.length, 0);

    await toggle();
    assert.deepEqual(calls, [[`base_${provider}_provider`, 17, "client_secret"]]);
    assert.equal(input.type, "text");
    assert.equal(input.modelValue, "saved-fixture");
    assert.equal(formData.client_secret, undefined);
    await toggle();
    assert.equal(input.type, "password");
    assert.ok(!input.modelValue);

    await toggle();
    formData.id = 18;
    await vue.nextTick();
    assert.equal(input.type, "password");
    assert.ok(!input.modelValue);

    input["onUpdate:modelValue"]("new-fixture");
    await vue.nextTick();
    await toggle();
    assert.equal(input.type, "text");
    await toggle();
    assert.equal(input.type, "password");
    assert.equal(formData.client_secret, "new-fixture");
    assert.equal(calls.length, 2);
  });
}
