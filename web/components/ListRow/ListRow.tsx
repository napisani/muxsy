import type { ReactNode } from "react";
import type { PullRequest } from "../../api/contracts.ts";
import { PrMarks } from "../PrMarks/PrMarks.tsx";
import styles from "./ListRow.module.css";

type Props = {
  href: string;
  selected: boolean;
  failed?: boolean;
  onOpen?: () => void;
  /** The state, in the lamp column. */
  icon: ReactNode;
  glyphs: ReactNode;
  name: string;
  /** Marks after the name, such as a pin. */
  after?: ReactNode;
  pr?: PullRequest;
  age?: string;
  detail?: string;
  /** Shows or hides the rows under this one. */
  fold?: ReactNode;
  children?: ReactNode;
};

/** One session or agent in a list, the same in Inbox and Sessions. */
export function ListRow({
  href,
  selected,
  failed,
  onOpen,
  icon,
  glyphs,
  name,
  after,
  pr,
  age,
  detail,
  fold,
  children,
}: Props) {
  return (
    <li className={styles.row} data-selected={selected} data-failed={failed}>
      <div className={styles.head}>
        {fold}
        <a
          className={styles.link}
          href={href}
          aria-current={selected ? "true" : undefined}
          onClick={onOpen}
        >
          {icon}
          <span className={styles.name}>
            {glyphs}
            <span title={name}>{name}</span>
            {after}
          </span>
          <span className={styles.trailing}>
            {pr?.found && pr.number ? <PrMarks pr={pr} /> : null}
            {age}
          </span>
          {detail ? (
            <span className={styles.detail} title={detail}>
              {detail}
            </span>
          ) : null}
        </a>
      </div>
      {children}
    </li>
  );
}
