import type { NextConfig } from "next";

// 静的ファイルだけを書き出し、API はバックエンド(backend/api.go)が受ける。
const config: NextConfig = { output: "export", agentRules: false };

export default config;
