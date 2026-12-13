import type { NextConfig } from "next";
import { PHASE_DEVELOPMENT_SERVER } from "next/constants.js";

// 本番は静的ファイルだけを配信し、API はバックエンド(backend/api.go)が受ける。
// モックの route.mock.ts は、開発サーバーだけが読む。
export default function config(phase: string): NextConfig {
  return phase === PHASE_DEVELOPMENT_SERVER ? { pageExtensions: ["mock.ts", "tsx", "ts"], agentRules: false } : { output: "export", agentRules: false };
}
