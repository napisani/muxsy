import { Schema } from "effect";
import { isValidElement, memo, type ReactNode } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { FenceMount } from "../../extensions/Mount.tsx";
import styles from "./Passage.module.css";

const isText = Schema.is(Schema.String);

/** A fenced code block: a plugin may draw the ones in its language. */
function Fenced({ children }: { children?: ReactNode }) {
  const plain = <pre>{children}</pre>;

  if (
    isValidElement<{ className?: string; children?: ReactNode }>(children) &&
    isText(children.props.children)
  ) {
    const language = /language-([\w-]+)/.exec(
      children.props.className ?? "",
    )?.[1];

    if (language) {
      return (
        <FenceMount
          language={language}
          code={children.props.children.replace(/\n$/, "")}
          fallback={plain}
        />
      );
    }
  }

  return plain;
}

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
      <Markdown remarkPlugins={[remarkGfm]} components={{ pre: Fenced }}>
        {text}
      </Markdown>
    </div>
  );
});
