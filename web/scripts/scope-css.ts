import type { Plugin } from "vite";

// Scopes the plug's stylesheet to its root element, so it never restyles Care. Ported from
// care-pi's old care_pi_onboarding_fe (scripts/postcss-scope-plugin.ts at main f2c8902):
//   1. :root, :host, html and body become the container itself, so the tokens land on it;
//   2. every other selector is prefixed with the container;
//   3. @keyframes and friends are left alone (their "selectors" are offsets).
// It runs on the built CSS, after Vite has bundled it.

const OPAQUE = new Set(["keyframes", "-webkit-keyframes", "property", "font-face", "counter-style"]);
const ROOT_LIKE = /^(?::root|:host(?:\([^)]*\))?|html|body)$/;

function scopeSelector(container: string, selector: string): string {
  const parts = selector.split(",").map((part) => {
    const s = part.trim();
    if (!s) return s;
    if (ROOT_LIKE.test(s)) return container;
    if (s === container || s.startsWith(container + " ")) return s;
    const compound = s.match(/^(?::root|html|body)(\S+)$/);
    if (compound) return container + compound[1];
    const rest = s.match(/^(?:html|body)\s+(.+)$/);
    if (rest) return `${container} ${rest[1]}`;
    return `${container} ${s}`;
  });
  return [...new Set(parts.filter(Boolean))].join(", ");
}

export function scopeCss(container: string): Plugin {
  return {
    name: "care-seed-scope-css",
    enforce: "post",
    async generateBundle(_options, bundle) {
      const postcss = (await import("postcss")).default;
      const plugin = {
        postcssPlugin: "care-seed-scope",
        Once(root: import("postcss").Root) {
          root.walkRules((rule) => {
            for (let p = rule.parent; p; p = p.parent as typeof p) {
              if (p.type === "atrule" && OPAQUE.has((p as import("postcss").AtRule).name.toLowerCase())) return;
            }
            rule.selector = scopeSelector(container, rule.selector);
          });
        },
      };
      for (const [name, asset] of Object.entries(bundle)) {
        if (!name.endsWith(".css") || asset.type !== "asset") continue;
        const out = await postcss([plugin]).process(String(asset.source), { from: name });
        asset.source = out.css;
      }
    },
  };
}
