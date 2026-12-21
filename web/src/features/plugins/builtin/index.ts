import { registerEaglePlugin } from "./eagle";
import { registerPromptOptimizerPlugin } from "./prompt-optimizer";
import { registerRunningHubPlugin } from "./workflows";

let registered = false;

/** 显式注册全部内置插件；幂等，可在应用入口重复调用。 */
export function registerBuiltinPlugins() {
    if (registered) return;
    registered = true;
    registerEaglePlugin();
    registerPromptOptimizerPlugin();
    registerRunningHubPlugin();
}
