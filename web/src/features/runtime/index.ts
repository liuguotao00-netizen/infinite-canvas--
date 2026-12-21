/** 前端运行时组合根出口：由 app 显式构造并安装，不再通过模块副作用注册。 */
export { createClientRuntime } from "./services/client-runtime";
export { bindAccountSession } from "./services/account-session";
