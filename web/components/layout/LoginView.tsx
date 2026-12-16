import { ErrorMessage } from "../ui/Feedback";
import { Icon } from "../ui/Icon";

/** ログイン画面。左にサービスの紹介、右にログインのパネル。 */
export function LoginView({ onSignIn, pending, error }: { onSignIn: () => void; pending?: boolean; error?: string }) {
  return (
    <div className="flex min-h-screen bg-bg">
      <section
        aria-label="サービス紹介"
        className="hidden min-w-0 flex-1 flex-col items-center justify-center gap-10 overflow-hidden bg-surface-sunken px-10 py-10 md:flex"
        style={{ backgroundImage: "radial-gradient(circle at 1px 1px, var(--border) 1px, transparent 0)", backgroundSize: "28px 28px" }}
      >
        <div className="flex max-w-hero flex-col items-center gap-3 text-center">
          <h2 className="text-title-xl text-balance" style={{ fontSize: 30, lineHeight: "42px" }}>
            さあ、作業をエージェントに任せましょう
          </h2>
          <p className="text-text-muted" style={{ fontSize: 15, lineHeight: "26px" }}>
            バグ修正・機能追加・テスト実行を、隔離されたサンドボックスでバックグラウンド実行します。Pull Request は承認後に作成されます。
          </p>
        </div>
        <Illustration />
      </section>

      <main className="flex w-full flex-col items-center border-l border-border bg-surface px-10 pt-10 pb-8 md:basis-panel md:flex-none">
        <div className="flex items-center gap-3">
          <span className="text-primary-text">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="size-8">
              <path d="M12 3l8 3v6c0 4.5-3.2 7.6-8 9-4.8-1.4-8-4.5-8-9V6z" />
              <path d="M9.5 10l2.5 2-2.5 2M13.5 14.5h2" />
            </svg>
          </span>
          <span className="text-title-md tracking-wide">AGENT SANDBOX</span>
        </div>

        <div className="flex w-full max-w-form flex-1 flex-col justify-center gap-6">
          <div className="flex flex-col gap-2 text-center">
            <h1 className="text-title-lg">ログイン</h1>
            <p className="text-body-sm text-text-muted">管理コンソールには Google アカウントでログインします。</p>
          </div>
          <button
            type="button"
            onClick={onSignIn}
            disabled={pending}
            className="inline-flex h-cta w-full items-center justify-center gap-3 rounded-pill border border-border-control bg-surface-sunken px-5 text-body-strong text-text enabled:hover:bg-surface-raised disabled:cursor-not-allowed disabled:opacity-45"
          >
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img src="/google-g.svg" alt="" width={20} height={20} />
            <span>{pending ? "移動しています…" : "Google でログイン"}</span>
          </button>
          {error && <ErrorMessage message={`ログインを始められませんでした。${error}`} />}
          <div className="flex items-start gap-2 rounded-md border border-border bg-surface-raised px-4 py-3 text-text-muted">
            <span className="pt-1">
              <Icon name="info" small />
            </span>
            <p className="text-caption font-normal">許可された組織のアカウントのみ利用できます。アクセスできない場合は管理者に招待を依頼してください。</p>
          </div>
        </div>

        <p className="text-caption text-text-muted">© Agent Sandbox</p>
      </main>
    </div>
  );
}

/** サンドボックスの中でエージェントがコードを実行するイメージ。 */
function Illustration() {
  return (
    <svg viewBox="0 0 520 340" role="img" aria-label="サンドボックス内でエージェントがコードを実行するイメージ" className="w-full max-w-hero">
      <ellipse cx="260" cy="170" rx="236" ry="118" fill="none" stroke="var(--border)" strokeWidth="1.5" strokeDasharray="3 7" />
      <circle cx="496" cy="170" r="7" fill="var(--primary)" />
      <circle cx="104" cy="92" r="5" fill="var(--violet-text)" />
      <circle cx="388" cy="272" r="5" fill="var(--success-text)" />
      <rect x="120" y="52" width="280" height="236" rx="16" fill="var(--surface)" stroke="var(--border-control)" strokeWidth="1.5" />
      <path d="M120 84h280" stroke="var(--border)" strokeWidth="1.5" />
      <circle cx="142" cy="68" r="5" fill="var(--danger-text)" />
      <circle cx="160" cy="68" r="5" fill="var(--warning-text)" />
      <circle cx="178" cy="68" r="5" fill="var(--success-text)" />
      <g fontFamily="JetBrains Mono, ui-monospace, monospace" fontSize="13">
        <text x="140" y="116" fill="var(--text-muted)">$ agent run --sandbox</text>
        <text x="140" y="142" fill="var(--primary-text)">▸ テストを書いています…</text>
        <text x="140" y="168" fill="var(--success-text)">✓ 12 passed</text>
        <text x="140" y="194" fill="var(--warning-text)">… 差分をレビュー待ち</text>
      </g>
      <rect x="140" y="214" width="150" height="8" rx="4" fill="var(--primary-tint)" />
      <rect x="140" y="214" width="96" height="8" rx="4" fill="var(--primary)" />
      <rect x="140" y="236" width="220" height="8" rx="4" fill="var(--surface-raised)" />
      <rect x="140" y="256" width="170" height="8" rx="4" fill="var(--surface-raised)" />
      <g transform="translate(332 224)">
        <circle cx="30" cy="30" r="36" fill="var(--primary-tint)" stroke="var(--primary)" strokeWidth="1.5" />
        <path d="M30 12l17 6.5v13c0 9.8-6.9 16.4-17 19.5-10.1-3.1-17-9.7-17-19.5v-13z" fill="none" stroke="var(--primary-text)" strokeWidth="3" strokeLinejoin="round" />
        <path d="M22 31l6 6 11-12" fill="none" stroke="var(--primary-text)" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
      </g>
    </svg>
  );
}
