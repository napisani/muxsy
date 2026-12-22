export const FIRST_RETRY_MS = 1000;

export function nextRetryDelay(previous: number): number {
  return Math.min(previous * 2, 15_000);
}
