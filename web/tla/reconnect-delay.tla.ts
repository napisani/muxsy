import { FIRST_RETRY_MS, nextRetryDelay } from "../api/reconnect-policy.ts";

let delay = FIRST_RETRY_MS;
let failures = 0;

export function failed() {
  delay = nextRetryDelay(delay);
  failures = Math.min(failures + 1, 5);
}

export function reconnected() {
  delay = FIRST_RETRY_MS;
  failures = 0;
}

export function RetryDelayIncreasesUntilTheCapAndThenResets(): boolean {
  return delay === [1000, 2000, 4000, 8000, 15000, 15000][failures];
}
