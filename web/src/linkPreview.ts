import { reactive } from "vue";
import { isExternalDocumentLink } from "./linkTarget";

// One preview state serves shared session viewers and any anchor the app-wide
// guard intercepts. Nothing may navigate the top-level document: browser tabs
// can go back, but a WebView2 window cannot.
export const linkPreview = reactive({ open: false, url: "" });

export function openLinkPreview(value: string): boolean {
  let url: URL;
  try {
    url = new URL(value, window.location.origin);
  } catch {
    return false;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return false;
  linkPreview.url = url.href;
  linkPreview.open = true;
  return true;
}

export function closeLinkPreview() {
  linkPreview.url = "";
}

// The Windows client runs in WebView2 with no tab or address bar. Wails injects
// its runtime into every document, so hand the URL to the system browser there.
export function openExternalLink(value: string) {
  const runtime = (window as unknown as {
    runtime?: { BrowserOpenURL?: (url: string) => void };
  }).runtime;
  if (runtime && typeof runtime.BrowserOpenURL === "function") {
    runtime.BrowserOpenURL(value);
    return;
  }
  window.open(value, "_blank", "noopener,noreferrer");
}

export function installExternalLinkGuard() {
  // Capture phase: run before vue-router and component handlers so an anchor
  // to another origin can never replace the application document.
  document.addEventListener(
    "click",
    (event) => {
      if (
        event.defaultPrevented || event.button !== 0 ||
        event.metaKey || event.ctrlKey || event.shiftKey || event.altKey
      ) return;
      const target = event.target;
      if (!(target instanceof Element)) return;
      const anchor = target.closest<HTMLAnchorElement>("a[href]");
      if (!anchor || anchor.hasAttribute("download")) return;
      const anchorTarget = (anchor.getAttribute("target") || "").toLowerCase();
      if (anchorTarget && anchorTarget !== "_self") return;
      const href = anchor.getAttribute("href") || "";
      if (!isExternalDocumentLink(href, window.location.href)) return;
      event.preventDefault();
      event.stopPropagation();
      openLinkPreview(href);
    },
    true,
  );
}
