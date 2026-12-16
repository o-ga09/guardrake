"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import { useDashboard, useSession, useTasks } from "@/lib/api/hooks";
import { statusLabels, taskHref, taskNumber } from "@/lib/format";
import { matches, setSearch, useSearch } from "@/lib/search";
import { sessions } from "@/lib/store";
import { signOut, userPicture } from "@/lib/auth";
import { authEnabled } from "@/lib/config";
import { Avatar } from "../ui/Avatar";
import { Button } from "../ui/Button";
import { cx } from "../ui/cx";
import { Icon, type IconName } from "../ui/Icon";
import { SessionTabs } from "./SessionTabs";

const nav: { href: string; label: string; icon: IconName }[] = [
  { href: "/", label: "ダッシュボード", icon: "grid" },
  { href: "/chat", label: "チャット", icon: "chat" },
  { href: "/triggers", label: "トリガー", icon: "bolt" },
  { href: "/artifacts", label: "Artifact", icon: "file" },
  { href: "/autofix", label: "PR 自動修正", icon: "refresh" },
  { href: "/sandbox", label: "サンドボックス設定", icon: "box" },
  { href: "/integrations", label: "連携", icon: "link" },
  { href: "/security", label: "セキュリティガード", icon: "shield" },
  { href: "/settings", label: "設定", icon: "gear" },
];

/** チャットの画面(新規、セッション)では「チャット」を選択中にする。 */
export function currentNav(pathname: string) {
  if (nav.some((n) => n.href === pathname)) return pathname;
  return pathname.startsWith("/chat/") ? "/chat" : pathname;
}

/** 検索語はチャット履歴の絞り込みに使う。チャット以外の画面では、Enter でチャットへ移る。 */
function Search({ label, chat }: { label: string; chat?: boolean }) {
  const router = useRouter();
  const q = useSearch();
  return (
    <form
      role="search"
      onSubmit={(e) => {
        e.preventDefault();
        if (!chat) router.push("/chat");
      }}
      className="flex h-control w-aside max-w-full items-center gap-2 rounded-md border border-border-control bg-surface-raised px-3 text-text-muted"
    >
      <Icon name="search" small />
      <input
        type="search"
        aria-label={label}
        placeholder={`${label}を検索…`}
        value={q}
        onChange={(e) => setSearch(e.target.value)}
        className="min-w-0 flex-1 bg-transparent text-body-sm text-text"
      />
    </form>
  );
}

/** チャット履歴。開いているセッションは、タブにあるので載せない。 */
function History({ current }: { current: string }) {
  const q = useSearch();
  const open = sessions.use();
  const tasks = useTasks({}).data?.items ?? [];
  const shown = tasks
    .filter((t) => t.id !== current && !open.includes(t.id) && matches(q, t.title, t.id, t.repo, t.note))
    .slice(0, 8);
  return (
    <div className="mt-3 flex flex-col gap-1 border-t border-border pt-3">
      <p className="px-3 text-caption text-text-muted">チャット履歴</p>
      {shown.length === 0 && <p className="px-3 text-body-sm text-text-muted">該当するチャットはありません。</p>}
      {shown.map((t) => (
        <Link key={t.id} href={taskHref(t.id)} className="flex min-h-nav flex-col justify-center rounded-md px-3 py-1 hover:bg-surface-raised">
          <span className="truncate text-body-sm">{t.title}</span>
          <span className="font-mono text-code-sm text-text-muted">
            {taskNumber(t.id)} ・ {statusLabels[t.status].label}
          </span>
        </Link>
      ))}
    </div>
  );
}

export function AppShell({
  title,
  description,
  chat,
  breadcrumb,
  footer,
  children,
}: {
  title: string;
  description?: string;
  /** チャット画面。表示中のタスク ID、新しいチャットなら "new"。タブとチャット履歴を出す。 */
  chat?: string;
  breadcrumb?: string;
  /** 本文の下端に固定する入力欄 */
  footer?: ReactNode;
  children: ReactNode;
}) {
  const pathname = usePathname();
  const current = currentNav(pathname);
  const { data: session } = useSession();
  const [picture, setPicture] = useState<string>();
  useEffect(() => {
    void userPicture().then(setPicture, () => undefined);
  }, []);
  const awaitingList = useDashboard().data?.awaiting ?? [];
  const awaiting = awaitingList.length;
  const firstAwaiting = awaitingList[0]?.id;

  return (
    <div className="flex min-h-screen flex-col md:h-screen">
      <header className="flex min-h-header flex-none flex-wrap items-center border-b border-border bg-surface">
        <div className="flex h-header w-sidebar flex-none items-center gap-3 border-r border-border px-5">
          <span className="text-primary-text">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="size-8">
              <path d="M12 3l8 3v6c0 4.5-3.2 7.6-8 9-4.8-1.4-8-4.5-8-9V6z" />
              <path d="M9.5 10l2.5 2-2.5 2M13.5 14.5h2" />
            </svg>
          </span>
          <p className="text-title-md tracking-wide">AGENT SANDBOX</p>
        </div>
        {chat ? (
          <div className="flex min-w-0 flex-1 basis-column flex-wrap items-center gap-3 px-8 py-2">
            <h1 className="text-title-md">{title}</h1>
            {description && (
              <>
                <span aria-hidden="true" className="text-text-muted">
                  ・
                </span>
                <span className="font-mono text-code font-bold">{description}</span>
              </>
            )}
          </div>
        ) : (
          <div className="min-w-0 flex-1 basis-column px-8 py-1">
            <h1 className="text-title-lg">{title}</h1>
            {description && <p className="text-body-sm text-text-muted">{description}</p>}
          </div>
        )}
        <div className="ml-auto flex flex-wrap items-center gap-4 px-6 py-2">
          <Search chat={!!chat} label={chat ? "チャット、リポジトリ、タスク" : "タスク、ログ、PR"} />
          <Link
            href={firstAwaiting ? taskHref(firstAwaiting) : "/chat"}
            aria-label={awaiting > 0 ? `承認待ちの通知 ${awaiting} 件を開く` : "承認待ちの通知を開く"}
            className="relative grid size-control place-items-center rounded-md hover:bg-surface-raised"
          >
            <Icon name="bell" />
            {awaiting > 0 && <span aria-hidden="true" className="absolute top-1 right-1 size-2 rounded-pill border-2 border-surface bg-primary box-content" />}
          </Link>
        </div>
      </header>

      {/* 広い画面では、サイドバーと本文がそれぞれスクロールする。 */}
      <div className="flex flex-1 flex-col items-stretch md:min-h-0 md:flex-row">
        <nav aria-label="メインメニュー" className="flex w-full flex-col gap-1 border-r border-border bg-surface p-4 md:w-sidebar md:flex-none md:overflow-y-auto">
          {nav.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              aria-current={current === item.href ? "page" : undefined}
              className={cx(
                "flex h-nav items-center gap-3 rounded-md px-3 text-body",
                current === item.href ? "bg-primary-tint text-primary-text" : "hover:bg-surface-raised",
              )}
            >
              <Icon name={item.icon} />
              <span className="truncate">{item.label}</span>
            </Link>
          ))}
          <div className="mt-3 border-t border-border pt-3">
            <p className="px-3 text-caption text-text-muted">接続リポジトリ</p>
            {session?.repositories.map((repo) => (
              <Link
                key={repo.name}
                href="/chat"
                onClick={() => setSearch(repo.name)}
                className="flex h-nav items-center gap-3 rounded-md px-3 font-mono text-code hover:bg-surface-raised"
              >
                <Icon name="branch" small />
                <span className="truncate">{repo.name}</span>
              </Link>
            ))}
          </div>
          {chat && <History current={chat} />}
          {session && (
            <div className="sticky bottom-0 mt-auto flex flex-col gap-3 border-t border-border bg-surface pt-3">
              <div className="flex items-center gap-3 px-3">
                <Avatar initials={session.user.initials} src={picture} />
                <span className="min-w-0">
                  <span className="block truncate text-body-strong">{session.user.name}</span>
                  <span className="block truncate text-caption text-text-muted">管理者 ・ {session.region}</span>
                </span>
              </div>
              {authEnabled && (
                <Button small variant="ghost" onClick={() => void signOut()}>
                  サインアウト
                </Button>
              )}
            </div>
          )}
        </nav>

        <div className="flex min-w-0 flex-1 flex-col md:min-h-0">
          {chat && <SessionTabs current={chat} />}
          <div className="flex flex-1 flex-col md:min-h-0 md:overflow-y-auto">
          <main className={cx("flex min-w-0 flex-1 flex-col gap-4", chat ? "mx-auto w-full max-w-chat px-8 py-6" : "p-6")}>
            {breadcrumb && (
              <nav aria-label="パンくず" className="flex gap-2 text-body text-text-muted">
                <Link href="/" className="hover:text-text">
                  ダッシュボード
                </Link>
                <span aria-hidden="true">/</span>
                <span aria-current="page">{breadcrumb}</span>
              </nav>
            )}
            {children}
          </main>
          {footer && (
            <div className="sticky bottom-0 border-t border-border bg-bg">
              <div className="mx-auto w-full max-w-chat px-8 py-4">{footer}</div>
            </div>
          )}
          </div>
        </div>
      </div>
    </div>
  );
}
