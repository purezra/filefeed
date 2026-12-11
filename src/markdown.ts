import DOMPurify from "dompurify";
import { marked } from "marked";

// 会话正文来自各 Agent 的本地记录，属于不可信内容：先按 GFM 渲染，
// 再用 DOMPurify 只保留阅读需要的标签，图片、样式与脚本一律丢弃。

const allowedTags = [
  "p", "br", "hr", "strong", "em", "del", "code", "pre", "blockquote",
  "ul", "ol", "li", "h1", "h2", "h3", "h4", "h5", "h6",
  "a", "table", "thead", "tbody", "tr", "th", "td",
];

const allowedAttrs = ["href", "title", "class"];

export function renderMarkdown(text: string): DocumentFragment {
  const fragment = document.createDocumentFragment();
  if (!text.trim()) return fragment;
  const html = marked.parse(text, { async: false, breaks: true, gfm: true }) as string;
  const container = document.createElement("div");
  container.innerHTML = DOMPurify.sanitize(html, {
    ALLOWED_TAGS: allowedTags,
    ALLOWED_ATTR: allowedAttrs,
    ALLOW_DATA_ATTR: false,
  });
  for (const link of container.querySelectorAll("a")) {
    const href = link.getAttribute("href") ?? "";
    if (!/^(https?:|mailto:)/i.test(href)) {
      link.replaceWith(document.createTextNode(link.textContent ?? ""));
      continue;
    }
    link.target = "_blank";
    link.rel = "noreferrer noopener";
  }
  // 代码块保留语言名，交给 CSS 显示在右上角。
  for (const code of container.querySelectorAll("pre > code")) {
    const language = [...code.classList].find((name) => name.startsWith("language-"));
    if (language) (code.parentElement as HTMLElement).dataset.lang = language.slice("language-".length);
  }
  while (container.firstChild) fragment.append(container.firstChild);
  return fragment;
}
