import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Composer } from "@/components/ui/Composer";

afterEach(cleanup);

const setup = (onSend = vi.fn().mockResolvedValue(undefined)) => {
  render(<Composer chips={[]} onSend={onSend} />);
  return {
    onSend,
    input: screen.getByRole<HTMLTextAreaElement>("textbox", { name: "エージェントへの依頼" }),
    send: screen.getByRole<HTMLButtonElement>("button", { name: "送信" }),
  };
};

describe("入力欄", () => {
  it("空のときは送れない", async () => {
    const { onSend, input, send } = setup();
    expect(send.disabled).toBe(true);
    await userEvent.type(input, "   {Enter}");
    expect(send.disabled).toBe(true);
    expect(onSend).not.toHaveBeenCalled();
  });

  it("Enter で送り、Shift+Enter は改行する", async () => {
    const { onSend, input } = setup();
    await userEvent.type(input, "一行目{Shift>}{Enter}{/Shift}二行目{Enter}");
    await waitFor(() => expect(input.value).toBe(""));
    expect(onSend).toHaveBeenCalledExactlyOnceWith({ text: "一行目\n二行目", permission: "ask" });
  });

  it("日本語変換を確定する Enter では送らない", async () => {
    const { onSend, input } = setup();
    await userEvent.type(input, "へんかん");
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    fireEvent.keyDown(input, { key: "Enter", keyCode: 229 });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(onSend).not.toHaveBeenCalled();
  });

  it("送れなかったときは入力を残す", async () => {
    const { input } = setup(vi.fn().mockRejectedValue(new Error("失敗")));
    await userEvent.type(input, "依頼{Enter}");
    expect(input.value).toBe("依頼");
  });
});
