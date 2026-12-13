import type { Metadata } from "next";
import { JetBrains_Mono, Noto_Sans_JP } from "next/font/google";
import Script from "next/script";
import type { ReactNode } from "react";
import { Document } from "@/components/layout/Document";
import { themeScript } from "@/lib/theme";
import "./globals.css";
import { Providers } from "./providers";

const noto = Noto_Sans_JP({ weight: ["400", "500", "700"], variable: "--font-noto", preload: false });
const jetbrains = JetBrains_Mono({ weight: ["400", "500"], variable: "--font-jetbrains", subsets: ["latin"] });

export const metadata: Metadata = {
  title: "AGENT SANDBOX",
  description: "コーディングエージェントを見守り、承認する管理画面",
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <Document fonts={[noto.variable, jetbrains.variable]}>
      <Script id="theme" strategy="beforeInteractive">
        {themeScript}
      </Script>
      <Providers>{children}</Providers>
    </Document>
  );
}
