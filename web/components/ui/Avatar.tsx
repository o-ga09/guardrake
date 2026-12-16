"use client";

import { useState } from "react";

/** ユーザーのアイコン。画像があれば画像、無い(または読めない)ときは頭文字。 */
export function Avatar({ initials, src }: { initials: string; src?: string }) {
  const [failed, setFailed] = useState<string>();
  return (
    <span aria-hidden="true" className="grid size-control flex-none place-items-center overflow-hidden rounded-pill bg-violet-tint text-caption text-violet-text">
      {src && failed !== src ? (
        // 画像の取得元に参照元を知らせない。
        // eslint-disable-next-line @next/next/no-img-element
        <img src={src} alt="" referrerPolicy="no-referrer" onError={() => setFailed(src)} className="size-full object-cover" />
      ) : (
        initials
      )}
    </span>
  );
}
