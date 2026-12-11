// One drawn icon set, a 24-unit grid at one stroke weight.
import type { ReactNode } from "react";
import styles from "./Icon.module.css";

const paths = {
  inbox: <><path d="M3 13h5l1.5 3h5L16 13h5" /><path d="M5 5h14l2 8v6H3v-6z" /></>,
  sessions: <><path d="M8 6h13M8 12h13M8 18h13" /><circle cx="4" cy="6" r="1" /><circle cx="4" cy="12" r="1" /><circle cx="4" cy="18" r="1" /></>,
  automations: <path d="M13 3 5 14h6l-1 7 8-11h-6z" />,
  search: <><circle cx="11" cy="11" r="6" /><path d="m20 20-4.5-4.5" /></>,
  sort: <path d="M7 4v16m0 0-3-3m3 3 3-3M17 20V4m0 0-3 3m3-3 3 3" />,
  chevron: <path d="m9 6 6 6-6 6" />,
  up: <path d="m6 15 6-6 6 6" />,
  close: <path d="M6 6l12 12M18 6 6 18" />,
  code: <path d="m8 6-6 6 6 6m8-12 6 6-6 6m-2-14-4 16" />,
  document: <path d="M5 3h10l4 4v14H5zm10 0v5h4M8 12h8m-8 4h8" />,
  flask: <path d="M8 3h8m-6 0v7l-6 9a1.4 1.4 0 0 0 1 2h14a1.4 1.4 0 0 0 1-2l-6-9V3M7 15h10" />,
  sliders: <path d="M3 6h5m4 0h9M8 4v4M3 12h10m4 0h4m-8-2v4M3 18h5m4 0h9m-13-2v4" />,
  check: <path d="m5 12 4 4L19 6" />,
  ciPassing: <><circle cx="12" cy="12" r="8.5" /><path d="m8.5 12.2 2.4 2.4 4.6-5" /></>,
  ciFailing: <><circle cx="12" cy="12" r="8.5" /><path d="m9.2 9.2 5.6 5.6m0-5.6-5.6 5.6" /></>,
  ciPending: <circle cx="12" cy="12" r="8.5" strokeDasharray="3 2.6" />,
} satisfies Record<string, ReactNode>;

export type IconName = keyof typeof paths;

export function Icon({ name, size = "md", label }: { name: IconName; size?: "sm" | "md"; label?: string }) {
  return (
    <svg
      className={size === "sm" ? styles.small : styles.icon}
      viewBox="0 0 24 24"
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    >
      {paths[name]}
    </svg>
  );
}
