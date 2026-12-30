import type { ReactNode } from "react";
import { HostPart } from "../../extensions/Mount.tsx";
import type { RowBodyProps } from "../../extensions/contracts.ts";
import { ReviewMarks } from "../ReviewMarks/ReviewMarks.tsx";
import styles from "./ListRow.module.css";

type Props = RowBodyProps & {
  failed?: boolean;
  onOpen?: () => void;
  fold?: ReactNode;
  /** What can be done to it, over the row's end. */
  actions?: ReactNode;
  children?: ReactNode;
};

function RowBody({
  icon,
  name,
  glyphs,
  after,
  age,
  detail,
  review,
}: RowBodyProps) {
  return (
    <>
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
    </>
  );
}

/** One session or agent in a list, the same in Inbox and Sessions. */
export function ListRow({
  failed,
  onOpen,
  actions,
  fold,
  children,
  ...model
}: Props) {
  const { href, selected } = model;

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
          <HostPart
            name={model.agent ? "muxsy.inbox/row" : "muxsy.sessions/row"}
            model={model}
            original={RowBody}
          />
        </a>
        {actions}
      </div>
      {children}
    </li>
  );
}
