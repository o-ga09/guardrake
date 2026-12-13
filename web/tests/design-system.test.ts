// 画面の規約: Tailwind は components/ だけ。値は token.css(= design/tokens.json)だけ。
// @vitest-environment node
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import tokens from "../design/tokens.json";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (file: string) => readFileSync(join(root, file), "utf8");
const sources = (dir: string) =>
  (readdirSync(join(root, dir), { recursive: true }) as string[])
    .filter((f) => /\.(tsx?|css)$/.test(f))
    .map((f) => join(dir, f));

const css = read("app/token.css");
const block = (selector: string) => {
  const start = css.indexOf(`${selector} {`);
  return css.slice(start, css.indexOf("\n}", start));
};
const value = (scope: string, name: string) => scope.match(new RegExp(`\\s--${name}: ([^;]+);`))?.[1];

describe("token.css は design/tokens.json と一致する", () => {
  const themes = { dark: block(":root"), light: block(':root[data-theme="light"]') };

  it.each(["dark", "light"] as const)("%s の色と影", (theme) => {
    for (const token of tokens.color.tokens) {
      expect(value(themes[theme], token.name), token.name).toBe(token.value[theme]);
    }
    for (const token of tokens.shadow.tokens) {
      const name = token.name.replace("shadow", "elevation");
      expect(value(themes[theme], name), name).toBe(token.value[theme]);
    }
  });

  it("余白、角、文字", () => {
    const theme = block("@theme static");
    for (const t of tokens.spacing.tokens) {
      expect(value(theme, t.name.replace("space", "spacing")), t.name).toBe(t.value);
    }
    for (const t of tokens.radius.tokens) expect(value(theme, t.name), t.name).toBe(t.value);
    for (const style of tokens.type.groups.flatMap((g) => g.styles)) {
      expect(value(theme, `text-${style.name}`), style.name).toBe(style.fontSize);
      expect(value(theme, `text-${style.name}--line-height`), style.name).toBe(style.lineHeight);
      expect(value(theme, `text-${style.name}--font-weight`), style.name).toBe(String(style.fontWeight));
    }
  });

  it("Tailwind の既定値を無効にしている", () => {
    for (const namespace of ["color", "spacing", "text", "radius", "shadow"]) {
      expect(css).toContain(`--${namespace}-*: initial;`);
    }
  });
});

describe("画面の規約", () => {
  it("画面のコンポーネントに className と style を書かない", () => {
    for (const file of [...sources("app"), ...sources("screens")].filter((f) => f.endsWith(".tsx"))) {
      expect(read(file), file).not.toMatch(/\b(className|style)\s*=/);
    }
  });

  it("色を直書きしない", () => {
    for (const file of [...sources("components"), ...sources("screens")]) {
      expect(read(file), file).not.toMatch(/#[0-9a-fA-F]{6}\b|#[0-9a-fA-F]{3}\b(?![0-9])|rgba?\(|hsla?\(/);
    }
  });

  it("寸法を任意の値で指定しない", () => {
    for (const file of sources("components")) {
      expect(read(file), file).not.toMatch(/-\[[0-9.]+(px|rem|em)\]/);
    }
  });
});
