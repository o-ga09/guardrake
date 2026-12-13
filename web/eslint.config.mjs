import { defineConfig, globalIgnores } from "eslint/config";
import next from "eslint-config-next/core-web-vitals";
import typescript from "eslint-config-next/typescript";

export default defineConfig([
  ...next,
  ...typescript,
  globalIgnores([".next/**", "out/**", "next-env.d.ts", "public/mockServiceWorker.js"]),
  {
    // 画面のコンポーネントは見た目を持たない。Tailwind は components/ にだけ書く。
    files: ["app/**/*.tsx", "screens/**/*.tsx"],
    rules: {
      "no-restricted-syntax": [
        "error",
        {
          selector: "JSXAttribute[name.name=/^(className|style)$/]",
          message: "画面のコンポーネントに className / style を書かないでください。components/ に部品を作ります。",
        },
      ],
    },
  },
]);
