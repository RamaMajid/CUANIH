import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "CUANIH | Operational Analytics & Decision Hub",
  description:
    "Commerce, Unified Analytics & Intelligence Hub: local-first multi-tenant business analytics, deterministic finance, and guarded AI decision support for UMKM.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en" data-theme="light">
      <body>{children}</body>
    </html>
  );
}
