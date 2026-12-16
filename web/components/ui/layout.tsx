import type { ReactNode } from "react";
import { cx } from "./cx";

type Gap = 1 | 2 | 3 | 4 | 6 | 8;
const gaps: Record<Gap, string> = { 1: "gap-1", 2: "gap-2", 3: "gap-3", 4: "gap-4", 6: "gap-6", 8: "gap-8" };

/** 縦に並べる。 */
export function Stack({ gap = 4, children }: { gap?: Gap; children: ReactNode }) {
  return <div className={cx("flex min-w-0 flex-col", gaps[gap])}>{children}</div>;
}

/** 横に並べ、足りなければ折り返す。 */
export function Row({
  gap = 3,
  between,
  bottom,
  children,
}: {
  gap?: Gap;
  between?: boolean;
  /** ラベル付きの入力欄とボタンの下端を揃える。 */
  bottom?: boolean;
  children: ReactNode;
}) {
  return (
    <div className={cx("flex min-w-0 flex-wrap", bottom ? "items-end" : "items-center", gaps[gap], between && "justify-between")}>
      {children}
    </div>
  );
}

const grids = {
  /** 指標カード */
  stats: "grid-cols-[repeat(auto-fit,minmax(var(--container-stat),1fr))]",
  /** 同じ幅のカードやフォーム項目 */
  columns: "grid-cols-[repeat(auto-fit,minmax(min(var(--container-column),100%),1fr))]",
};

export function Grid({ kind, children }: { kind: keyof typeof grids; children: ReactNode }) {
  return <div className={cx("grid items-start gap-4", grids[kind])}>{children}</div>;
}

/** 左 2/3 と右 1/3。幅が足りなければ折り返す。 */
export function Split({ main, side }: { main: ReactNode; side: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start gap-4">
      <div className="flex min-w-0 grow-2 basis-main flex-col gap-4">{main}</div>
      <div className="flex min-w-0 grow basis-column flex-col gap-4">{side}</div>
    </div>
  );
}

/** 見出しと入力欄を、画面の中央に縦横とも寄せて置く。 */
export function Center({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-1 flex-col items-center justify-center gap-6 pb-16">
      <div className="text-center">
        <h2 className="text-title-xl">{title}</h2>
        {description && <p className="mt-2 text-body text-text-muted">{description}</p>}
      </div>
      {children}
    </div>
  );
}
