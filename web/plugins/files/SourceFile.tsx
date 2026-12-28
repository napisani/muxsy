import {
  Row,
  rowEvents,
  sourceHref,
  sourceStyles as styles,
  type FileAnchor,
  type FileReaderProps as Props,
  type Line,
  useAnnotationTools,
  useCodeMarkup,
  useLineSelection,
  useMediaQuery,
  useViewAvailable,
  useFile,
  type Checkout,
} from "@muxsy/sdk";
import { useLayoutEffect, useMemo, useRef, useState } from "react";

const pageSize = 2000;

function excerpt(lines: readonly Line[], start: number, end: number) {
  return lines
    .slice(start - 1, end)
    .map((line) => line.text)
    .join("\n");
}

function matchesSource(
  jump: FileAnchor,
  source: Checkout,
  fingerprint: string,
  lines: readonly Line[],
) {
  return (
    jump.checkout === source.checkout &&
    jump.fingerprint === fingerprint &&
    jump.end <= lines.length &&
    excerpt(lines, jump.start, jump.end) === jump.excerpt
  );
}

function highlightedLines(
  jump: FileAnchor | undefined,
  valid: boolean | undefined,
  line?: number,
) {
  if (jump && valid) {
    return { side: "after" as const, start: jump.start, end: jump.end };
  }

  return line && !jump
    ? { side: "after" as const, start: line, end: line }
    : undefined;
}

function SourceText({
  source,
  path,
  jump,
  target: destinationTarget,
  line: requestedLine,
  positions,
  text,
  fingerprint,
  wrap,
  annotating,
  showTools,
}: Props & {
  text: string;
  fingerprint: string;
  wrap: boolean;
  annotating: boolean;
  showTools: boolean;
}) {
  const scroll = useRef<HTMLDivElement>(null);
  const tools = useAnnotationTools();

  const lines = useMemo(
    (): Line[] =>
      text
        ? text
            .replace(/\r?\n$/, "")
            .split(/\r?\n/)
            .map((row, i) => ({
              text: row,
              kind: "same",
              after: i + 1,
            }))
        : [],
    [text],
  );

  const groups = useMemo(() => [{ lines }], [lines]);

  const { find, matches, matchIndex, markup, clearSearch } = useCodeMarkup(
    path,
    groups,
    showTools,
  );

  const valid = jump && matchesSource(jump, source, fingerprint, lines);
  const positionKey = source.checkout + ":" + path;
  const [page] = useState(() => positions.get(positionKey)?.page ?? 0);
  const [goTo, setGoTo] = useState<number>();
  const match = matches[matchIndex];
  const destination = match?.line.after ?? goTo ?? requestedLine;

  const target =
    destination && destination <= lines.length
      ? destination - 1
      : Math.min(page, Math.max(0, lines.length - 1));

  const start = Math.floor(target / pageSize) * pageSize;
  const end = Math.min(start + pageSize, lines.length);
  const selected = highlightedLines(jump, valid, destination);

  const { gutters, events, cancel, prompt } = useLineSelection({
    scroll,
    annotating,
    target: selected,
    canExtend: () => lines.length > 1,
    makeAnchor: (first, last): FileAnchor => {
      const from = Math.min(first.number, last.number);
      const to = Math.max(first.number, last.number);

      return {
        kind: "file",
        checkout: source.checkout,
        path,
        fingerprint,
        start: from,
        end: to,
        href: sourceHref("files", destinationTarget, path, from),
        excerpt: excerpt(lines, from, to),
      };
    },
  });

  useLayoutEffect(() => {
    const node = scroll.current;

    if (!node) {
      return;
    }

    const saved = positions.get(positionKey);
    node.scrollTop = saved?.page === start ? saved.top : 0;
  }, [positionKey, positions, start]);
  useLayoutEffect(() => {
    const selector = match
      ? `[data-match="${match.at}"]`
      : `[data-line="${destination}"]`;

    const point = scroll.current?.querySelector<HTMLElement>(selector);

    point?.scrollIntoView({ block: "center", inline: "nearest" });

    if (valid) {
      point?.focus({ preventScroll: true });
    }
  }, [destination, match, valid, jump]);

  function move(line: number) {
    tools?.clearJump();
    clearSearch();
    setGoTo(line);
  }

  return (
    <>
      {find}
      {showTools && lines.length ? (
        <form
          className={styles.diffTools}
          onSubmit={(event) => {
            event.preventDefault();
            move(Number(new FormData(event.currentTarget).get("line")));
          }}
        >
          <input
            name="line"
            type="number"
            min={1}
            max={lines.length}
            required
            aria-label="Line number"
            placeholder={`1–${lines.length}`}
          />
          <button type="submit">Go to line</button>
        </form>
      ) : null}
      {jump && !valid ? (
        <p role="status" className={styles.note}>
          This file changed. The original excerpt is in your draft.
        </p>
      ) : null}
      <div
        ref={scroll}
        tabIndex={0}
        role="region"
        aria-label="File contents"
        className={styles.patchScroll}
        data-selecting={gutters.enabled}
        {...rowEvents(events)}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            cancel();
          }
        }}
        onScroll={(event) =>
          positions.set(positionKey, {
            page: start,
            top: event.currentTarget.scrollTop,
          })
        }
      >
        {prompt}
        {!lines.length ? <p className={styles.note}>Empty file.</p> : null}
        <div className={styles.patchRows} data-wrap={wrap}>
          {lines.slice(start, end).map((line) => (
            <Row
              key={line.after}
              line={line}
              hunk={0}
              side="after"
              gutters={gutters}
              markup={markup}
            />
          ))}
        </div>
      </div>
      {lines.length > pageSize ? (
        <div className={styles.navigation}>
          <button
            type="button"
            disabled={!start || Boolean(match)}
            onClick={() => move(Math.max(1, start - pageSize + 1))}
          >
            Previous lines
          </button>
          <span>
            {start + 1}–{end} of {lines.length}
          </span>
          <button
            type="button"
            disabled={end === lines.length || Boolean(match)}
            onClick={() => move(end + 1)}
          >
            Next lines
          </button>
        </div>
      ) : null}
    </>
  );
}

export function SourceFile(props: Props) {
  const { source, path, revision, jump } = props;
  const changes = useViewAvailable("muxsy.changes");
  const tools = useAnnotationTools();
  const [lastJump, setLastJump] = useState(jump);

  if (jump && jump !== lastJump) {
    setLastJump(jump);
  }

  // Clearing the highlight must not unmount the reader and lose its navigation state.
  const file = useFile(source, path, revision, lastJump);
  const touch = useMediaQuery("(pointer: coarse), (width < 50rem)");
  const [selecting, setSelecting] = useState(false);
  const [find, setFind] = useState(false);
  const [wrap, setWrap] = useState(true);

  return (
    <div className={styles.reader}>
      <header className={styles.fileHead}>
        <h2 className={styles.path} title={path}>
          <bdi>{path}</bdi>
        </h2>
        {changes ? (
          <a
            href={sourceHref("changes", props.target, path)}
            className={styles.button}
          >
            Open in Changes
          </a>
        ) : null}
        <button
          type="button"
          aria-expanded={find}
          onClick={() => setFind(!find)}
        >
          Find
        </button>
        <button
          type="button"
          aria-pressed={wrap}
          onClick={() => setWrap(!wrap)}
        >
          Wrap
        </button>
        {touch && tools ? (
          <button
            type="button"
            disabled={!tools.enabled}
            aria-pressed={selecting}
            onClick={() => setSelecting(!selecting)}
          >
            Annotate
          </button>
        ) : null}
      </header>
      {!file ? (
        <p role="status" className={styles.note}>
          Reading file…
        </p>
      ) : null}
      {file && "problem" in file ? (
        <p role="status" className={styles.problem}>
          {file.problem}
          {jump ? " The original excerpt is in your draft." : ""}
        </p>
      ) : null}
      {file && "data" in file ? (
        <SourceText
          key={`${file.data.fingerprint}:${props.line ?? 0}`}
          {...props}
          {...file.data}
          wrap={wrap}
          annotating={!touch || selecting}
          showTools={find}
        />
      ) : null}
    </div>
  );
}
