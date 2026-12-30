import type { ReactNode } from "react";
import type { LineReview } from "../../api/contracts.ts";
import { ReviewMarks } from "../ReviewMarks/ReviewMarks.tsx";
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
  review?: LineReview;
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
  review,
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
          <span className={styles.age}>{age}</span>
          {detail || review ? (
            <span className={styles.under}>
              <span className={styles.detail} title={detail}>
                {detail}
              </span>
              {review ? <ReviewMarks review={review} /> : null}
            </span>
          ) : null}
        </a>
      </div>
      {children}
    </li>
  );
}
