import { memo } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import styles from "./Passage.module.css";

/** What an agent said, drawn from its Markdown. id names it to TextAnnotation. */
export const Passage = memo(function Passage({
  id,
  text,
}: {
  id: string;
  text: string;
}) {
  return (
    <div data-passage={id} className={styles.passage}>
      <Markdown remarkPlugins={[remarkGfm]}>{text}</Markdown>
    </div>
  );
});
