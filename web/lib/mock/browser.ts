import { setupWorker } from "msw/browser";
import { createHandlers } from "./handlers";

let started: Promise<unknown> | undefined;

/** 開発サーバーの画面で、API への通信を横取りする。 */
export const startMocks = () =>
  (started ??= setupWorker(...createHandlers()).start({ onUnhandledFrame: "bypass" }));
