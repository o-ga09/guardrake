import type { NextConfig } from "next";

// 静的ファイルだけを書き出し、API はバックエンド(backend/api.go)が受ける。
const config: NextConfig = {
  output: "export",
  // Next.js が AGENTS.md を書き足さないようにする。
  agentRules: false,
  experimental: { agentUpgrade: false },
};

export default config;
