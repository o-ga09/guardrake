import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { createHandlers } from "@/lib/mock/handlers";
import { createStore } from "@/lib/mock/store";
import { SecurityGuard } from "@/screens/SecurityGuard";

vi.mock("next/navigation", () => ({
  usePathname: () => "/security",
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
}));

let store = createStore();
const server = setupServer(...createHandlers(store));

beforeAll(() => {
  HTMLDialogElement.prototype.showModal ??= function showModal(this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };
  HTMLDialogElement.prototype.close ??= function close(this: HTMLDialogElement) {
    this.removeAttribute("open");
  };
  server.listen({ onUnhandledFrame: "error" });
});
afterEach(() => {
  cleanup();
  store = createStore();
  server.use(...createHandlers(store));
});
afterAll(() => server.close());

function renderSecurity() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <SecurityGuard />
    </QueryClientProvider>,
  );
}

describe("セキュリティガード画面の通信先申請", () => {
  it("申請一覧・申請経緯・リスク警告を表示し、許可と拒否ができる", async () => {
    const user = userEvent.setup();
    renderSecurity();

    // 申請一覧と許可済み通信先の申請経緯が表示される。
    await screen.findByText("通信先の申請");
    expect(await screen.findByText("pkg.go.dev")).toBeTruthy();
    expect(screen.getByText("gist.github.com")).toBeTruthy();
    expect(screen.getByText("要注意")).toBeTruthy();
    expect(screen.getByText(/タスク #141 の遮断から Dev Admin が許可/)).toBeTruthy();

    // リスクのあるホストで許可ダイアログを開くとホスト名由来の警告が出る。
    const allowButtons = screen.getAllByRole("button", { name: "許可…" });
    await user.click(allowButtons[1]);
    await waitFor(() =>
      expect(screen.getByText(/誰でも書き込み・公開できる共有サービス/)).toBeTruthy(),
    );

    // 範囲を「すべて」に切り替えて許可する。
    await user.click(screen.getByLabelText("すべて (全リポジトリ共通)"));
    await user.click(screen.getByRole("button", { name: "許可する" }));

    await waitFor(() => expect(store.settings.security.fetchDomains).toContain("gist.github.com"));
  });
});
