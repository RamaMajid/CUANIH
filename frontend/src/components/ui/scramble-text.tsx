"use client";

import { useEffect, useState } from "react";

interface ScrambleTextProps {
  text: string;
  durationMs?: number;
  className?: string;
}

const SCRAMBLE_GLYPHS = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";

export function ScrambleText({ text, durationMs = 420, className }: ScrambleTextProps) {
  const [displayed, setDisplayed] = useState(text);

  useEffect(() => {
    const prefersReduced =
      typeof window !== "undefined" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    if (prefersReduced || durationMs <= 0 || text.length === 0) {
      const id = window.requestAnimationFrame(() => setDisplayed(text));
      return () => window.cancelAnimationFrame(id);
    }

    let rafId = 0;
    let startTime = 0;

    const frame = (now: number) => {
      if (!startTime) {
        startTime = now;
      }
      const progress = Math.min((now - startTime) / durationMs, 1);
      const settledCount = Math.floor(progress * text.length);

      let next = "";
      for (let i = 0; i < text.length; i += 1) {
        const ch = text[i];
        if (ch === " " || i < settledCount || progress >= 1) {
          next += ch;
        } else {
          // Deterministic fast glyph cycling avoids Math.random hydration/jitter quirks
          const glyphIndex = (i * 11 + Math.floor(now / 36)) % SCRAMBLE_GLYPHS.length;
          next += SCRAMBLE_GLYPHS[glyphIndex];
        }
      }

      setDisplayed(next);

      if (progress < 1) {
        rafId = window.requestAnimationFrame(frame);
      } else {
        setDisplayed(text);
      }
    };

    rafId = window.requestAnimationFrame(frame);
    return () => {
      window.cancelAnimationFrame(rafId);
    };
  }, [text, durationMs]);

  return (
    <span className={className} aria-label={text}>
      <span aria-hidden="true">{displayed}</span>
    </span>
  );
}

