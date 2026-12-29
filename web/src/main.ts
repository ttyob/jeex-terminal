import { createApp } from "vue";
import { createPinia } from "pinia";
import ElementPlus from "element-plus";
import "element-plus/dist/index.css";
// Xterm styles ship with the lazy desktop/terminal module instead of the app shell.
import App from "./App.vue";
import router from "./router";
import { applyAccent, applyInterfaceTheme } from "./themePresets";
import "./styles.css";
import "./styles-refresh.css";
import "./styles-polish.css";
import "./styles-settings.css";
import "./styles-dialogs.css";
import "./styles-tools.css";
import "./styles-perf.css";
import "./styles-motion.css";
import "./styles-auth.css";
import "./styles-icons.css";
import "./styles-interactions.css";
import { installScrollIdle } from "./scrollIdle";
import { installExternalLinkGuard } from "./linkPreview";

try {
  applyInterfaceTheme(localStorage.getItem("velin-interface-theme") || "dark");
  const accent = localStorage.getItem("velin-accent-color");
  if (accent) applyAccent(accent);
} catch {}

installScrollIdle();
installExternalLinkGuard();

// WebView2 keeps compositor animations running even when the desktop window is
// minimized or covered. Pause decorative loops while the page is not visible.
const syncPageVisibility = () => {
  const hidden = document.visibilityState === "hidden";
  document.documentElement.classList.toggle("page-hidden", hidden);
  document.documentElement.classList.toggle(
    "window-inactive",
    !hidden && !document.hasFocus(),
  );
};
document.addEventListener("visibilitychange", syncPageVisibility);
window.addEventListener("blur", syncPageVisibility);
window.addEventListener("focus", syncPageVisibility);
syncPageVisibility();

createApp(App).use(createPinia()).use(router).use(ElementPlus).mount("#app");
