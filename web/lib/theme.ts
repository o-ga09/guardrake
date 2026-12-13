export type Theme = "dark" | "light";

const key = "guardrake.theme";

/** 保存したテーマを描画前に反映する。 */
export const themeScript = `try{var t=localStorage.getItem("${key}");if(t==="light")document.documentElement.dataset.theme=t}catch(e){}`;

export function applyTheme(theme: Theme) {
  document.documentElement.dataset.theme = theme;
  localStorage.setItem(key, theme);
}
