import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "CUANIH | Auth Validation",
  description: "Commerce, Unified Analytics & Intelligence Hub local authentication validation workspace.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en" data-theme="light">
      <body>{children}</body>
    </html>
  );
}
