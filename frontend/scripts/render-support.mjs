// Registers the loader and gives tests a markup renderer. Import this first.
import { register } from "node:module";
register("./tsx-loader.mjs", import.meta.url);
const { createElement } = await import("react");
const { renderToStaticMarkup } = await import("react-dom/server");
export const html = (component, props) => renderToStaticMarkup(createElement(component, props));
const ENTITIES = { "&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": '"', "&#x27;": "'", "&#39;": "'" };
export const text = (markup) =>
  markup
    .replace(/<[^>]*>/g, " ")
    .replace(/&(amp|lt|gt|quot|#x27|#39);/g, (e) => ENTITIES[e])
    .replace(/\s+/g, " ")
    .trim();

// Screens keep the last copy of each case for the tab (page-cache, 4 Dec).
// Tests reuse case ids with different data, so each test starts empty.
const { beforeEach } = await import("node:test");
const { forget } = await import("../src/lib/page-cache.ts");
beforeEach(() => forget());
