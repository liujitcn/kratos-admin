import { ref } from "vue";

/** 管理端运行时多租户开关，供公共组件读取而不依赖配置加载实现。 */
export const multiTenantEnabled = ref(true);
