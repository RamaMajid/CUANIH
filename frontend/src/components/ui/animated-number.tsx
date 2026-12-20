"use client";

import { useEffect, useRef, useState } from "react";

interface AnimatedNumberProps {
  value: number | string;
  prefix?: string;
  suffix?: string;
  decimals?: number;
  durationMs?: number;
  className?: string;
}

function formatNumericValue(num: number, decimals: number): string {
  return num.toLocaleString("en-US", {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
}

export function AnimatedNumber({
  value,
  prefix = "",
  suffix = "",
  decimals = 0,
  durationMs = 620,
  className,
}: AnimatedNumberProps) {
  const numericTarget = typeof value === "number" ? value : Number(value);
  const isValidNumber = Number.isFinite(numericTarget);

  const [displayValue, setDisplayValue] = useState<number>(isValidNumber ? numericTarget : 0);
  const previousRef = useRef<number>(0);
  const hasMountedRef = useRef(false);

  useEffect(() => {
    if (!isValidNumber) {
      return;
    }

    const prefersReduced =
      typeof window !== "undefined" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    if (prefersReduced || durationMs <= 0) {
      previousRef.current = numericTarget;
      hasMountedRef.current = true;
      const id = window.requestAnimationFrame(() => setDisplayValue(numericTarget));
      return () => window.cancelAnimationFrame(id);
    }

    const from = hasMountedRef.current ? previousRef.current : 0;
    hasMountedRef.current = true;

    if (from === numericTarget) {
      const id = window.requestAnimationFrame(() => setDisplayValue(numericTarget));
      return () => window.cancelAnimationFrame(id);
    }

    let rafId = 0;
    let startTime = 0;

    const step = (now: number) => {
      if (!startTime) {
        startTime = now;
      }
      const elapsed = now - startTime;
      const progress = Math.min(elapsed / durationMs, 1);
      // Cubic ease-out for calm, snappy settlement
      const eased = 1 - Math.pow(1 - progress, 3);
      const current = from + (numericTarget - from) * eased;
      setDisplayValue(progress >= 1 ? numericTarget : current);

      if (progress < 1) {
        rafId = window.requestAnimationFrame(step);
      } else {
        previousRef.current = numericTarget;
      }
    };

    rafId = window.requestAnimationFrame(step);
    return () => {
      window.cancelAnimationFrame(rafId);
      previousRef.current = numericTarget;
    };
  }, [numericTarget, isValidNumber, durationMs]);

  if (!isValidNumber) {
    return <span className={className}>{`${prefix}${String(value)}${suffix}`}</span>;
  }

  const finalFormatted = `${prefix}${formatNumericValue(numericTarget, decimals)}${suffix}`;
  const liveFormatted = `${prefix}${formatNumericValue(displayValue, decimals)}${suffix}`;

  return (
    <span className={className} aria-label={finalFormatted}>
      <span aria-hidden="true">{liveFormatted}</span>
    </span>
  );
}

