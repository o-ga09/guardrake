import type { ReactNode } from "react";

/** html と body。フォントの CSS 変数を載せる。 */
export function Document({ fonts, children }: { fonts: string[]; children: ReactNode }) {
  return (
    // テーマは描画前にブラウザで決めるので、サーバーの属性と食い違う。
    <html lang="ja" className={fonts.join(" ")} suppressHydrationWarning>
      <body>{children}</body>
    </html>
  );
}
