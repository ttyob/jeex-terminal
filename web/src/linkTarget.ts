// Pure link routing shared by the app-wide click guard and its unit test.
// Only another origin's web page can replace the application document; in-page
// anchors, relative paths and non-web schemes have their own handlers.
export function isExternalDocumentLink(href: string, base: string): boolean {
  try {
    const url = new URL(href, base);
    return (
      (url.protocol === "http:" || url.protocol === "https:") &&
      url.origin !== new URL(base).origin
    );
  } catch {
    return false;
  }
}
