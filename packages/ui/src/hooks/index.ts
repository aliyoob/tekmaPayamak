'use client';

import { useCallback, useEffect, useState, useSyncExternalStore } from 'react';

/**
 * Seconds left until a deadline, ticking every second (OTP resend timers):
 * `const { left, restart } = useCountdown(challenge.resendInSeconds)`.
 */
export function useCountdown(seconds: number) {
  const [deadline, setDeadline] = useState(() => Date.now() + seconds * 1000);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (now >= deadline) return;
    const t = setInterval(() => setNow(Date.now()), 250);
    return () => clearInterval(t);
  }, [deadline, now]);
  const restart = useCallback(
    (s: number = seconds) => {
      const t = Date.now();
      setNow(t);
      setDeadline(t + s * 1000);
    },
    [seconds],
  );
  const left = Math.max(0, Math.ceil((deadline - now) / 1000));
  return { left, done: left === 0, restart };
}

/** Matches a media query on the client (false during SSR). */
export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (cb) => {
      const m = window.matchMedia(query);
      m.addEventListener('change', cb);
      return () => m.removeEventListener('change', cb);
    },
    () => window.matchMedia(query).matches,
    () => false,
  );
}

/** A value that settles `delayMs` after the last change (search boxes). */
export function useDebouncedValue<T>(value: T, delayMs = 300): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), delayMs);
    return () => clearTimeout(t);
  }, [value, delayMs]);
  return v;
}
