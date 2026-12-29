// One drawn icon set, a 24-unit grid at one stroke weight.
import type { ReactNode } from "react";
import styles from "./Icon.module.css";

const paths = {
  pi: <path d="M3 7h18M9 7c0 7-1 11-4 13M16 7v10q0 3 4 2" />,
  claude: <path d="M12 2v20M2 12h20M5 5l14 14M5 19 19 5M8 3l8 18M3 16l18-8" />,
  codex: <path d="m9 6-6 6 6 6m6-12 6 6-6 6" />,
  devin: (
    <>
      <rect x="3" y="6" width="18" height="14" rx="5" />
      <path d="M9 11v3m6-3v3m-3-8V3" />
    </>
  ),
  cloud: <path d="M7 18a5 5 0 1 1 0-10 6 6 0 0 1 11 2 4 4 0 0 1 0 8z" />,
  inbox: (
    <>
      <path d="M3 13h5l1.5 3h5L16 13h5" />
      <path d="M5 5h14l2 8v6H3v-6z" />
    </>
  ),
  sessions: (
    <>
      <path d="M8 6h13M8 12h13M8 18h13" />
      <circle cx="4" cy="6" r="1" />
      <circle cx="4" cy="12" r="1" />
      <circle cx="4" cy="18" r="1" />
    </>
  ),
  automations: <path d="M13 3 5 14h6l-1 7 8-11h-6z" />,
  settings: (
    <>
      <path d="m10 3 .5-1h3l.5 2 2 .9 2-.8 2 2-1 2 .9 2 2.1.5v3l-2.1.5-.9 2 1 2-2 2-2-.9-2 .8-.5 2h-3l-.5-2-2-.8-2 .9-2-2 1-2-.9-2-2.1-.5v-3l2.1-.5.9-2-1-2 2-2 2 .8L10 4z" />
      <circle cx="12" cy="12" r="3.5" />
    </>
  ),
  sidebar: (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2.5" />
      <path d="M9.5 4v16" />
    </>
  ),
  alongside: (
    <>
      <path d="M2.5 4.5h12.5v11H9l-4 4v-4H2.5z" />
      <path d="M20 3.5v17" />
    </>
  ),
  plus: <path d="M12 5v14M5 12h14" />,
  filter: <path d="M3.5 5h17l-6.5 8v6l-4-2v-4z" />,
  search: (
    <>
      <circle cx="11" cy="11" r="6" />
      <path d="m20 20-4.5-4.5" />
    </>
  ),
  refresh: <path d="M20 10a8 8 0 1 0-.8 6M20 4v6h-6" />,
  sort: <path d="M7 4v16m0 0-3-3m3 3 3-3M17 20V4m0 0-3 3m3-3 3 3" />,
  chevron: <path d="m9 6 6 6-6 6" />,
  up: <path d="m6 15 6-6 6 6" />,
  close: <path d="M6 6l12 12M18 6 6 18" />,
  code: <path d="m8 6-6 6 6 6m8-12 6 6-6 6m-2-14-4 16" />,
  document: <path d="M5 3h10l4 4v14H5zm10 0v5h4M8 12h8m-8 4h8" />,
  flask: (
    <path d="M8 3h8m-6 0v7l-6 9a1.4 1.4 0 0 0 1 2h14a1.4 1.4 0 0 0 1-2l-6-9V3M7 15h10" />
  ),
  sliders: (
    <path d="M3 6h5m4 0h9M8 4v4M3 12h10m4 0h4m-8-2v4M3 18h5m4 0h9m-13-2v4" />
  ),
  pin: <path d="M8 4h8l-1 7 3 3v1H6v-1l3-3zM12 15v6" />,
  message: <path d="M4 4h16v12H9l-5 4zM8 9h8m-8 3h5" />,
  // A reviewer's comment asking for edits, and work nobody has looked at.
  changesRequested: <path d="M4 4h16v12H9l-5 4zM12 6.5v4m-2-2h4M10 13h4" />,
  reviewRequired: (
    <>
      <path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" />
      <circle cx="12" cy="12" r="2.8" />
    </>
  ),
  // A computer: work that is on this one alone.
  onlyHere: (
    <>
      <rect x="4.5" y="5" width="15" height="10.5" rx="1.5" />
      <path d="M2.5 19h19" />
    </>
  ),
  approval: (
    <>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 7v6m0 3v.5" />
    </>
  ),
  pause: <path d="M9 6v12m6-12v12" />,
  stop: <rect x="6" y="6" width="12" height="12" rx="1" />,
  unknown: <path d="M8 9a4 4 0 1 1 6 3.5c-2 1-2 1.5-2 2.5m0 3v.5" />,
  check: <path d="m5 12 4 4L19 6" />,
  ciPassing: (
    <>
      <circle cx="12" cy="12" r="8.5" />
      <path d="m8.5 12.2 2.4 2.4 4.6-5" />
    </>
  ),
  ciFailing: (
    <>
      <circle cx="12" cy="12" r="8.5" />
      <path d="m9.2 9.2 5.6 5.6m0-5.6-5.6 5.6" />
    </>
  ),
  ciPending: <circle cx="12" cy="12" r="8.5" strokeDasharray="3 2.6" />,
} satisfies Record<string, ReactNode>;

export type IconName = keyof typeof paths;

export function Icon({
  name,
  size = "md",
  label,
}: {
  name: IconName;
  size?: "sm" | "md";
  label?: string;
}) {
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
