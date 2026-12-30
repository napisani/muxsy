import {
  describeFile,
  sourceStyles,
  useChanges,
  useChosenWidget,
  useWidgets,
  type ViewProps,
  type Widget,
} from "@muxsy/sdk";
import { Result, Schema } from "effect";
import { useMemo, useState, type ComponentType, type ReactNode } from "react";
import type { Review } from "./NotedLines.tsx";
import { AskAgain, AskForm } from "./AskForm.tsx";
import styles from "./shell.module.css";
import { Walkthrough } from "./walkthrough.ts";

export type BodyProps = {
  view: ViewProps;
  review: Review;
  /** Names this version of the walkthrough. */
  id: string;
  /** What the toolbar has whichever view shows: the walkthrough and a way to ask for another. */
  picker: ReactNode;
  refresh: ReactNode;
};

type ShellProps = {
  view: ViewProps;
  Body: ComponentType<BodyProps>;
};

const isWalkthrough = Schema.is(
  Schema.Struct({ kind: Schema.Literal("walkthrough") }),
);

const decode = Schema.decodeUnknownResult(Walkthrough, { errors: "all" });

function Message({ children }: { children: ReactNode }) {
  return (
    <p className={sourceStyles.note} role="status">
      {children}
    </p>
  );
}

function Opened({
  widget,
  tour,
  picker,
  view,
  Body,
}: ShellProps & { widget: Widget; tour: Walkthrough; picker: ReactNode }) {
  const { session, target } = view;
  const [revision, setRevision] = useState(0);

  const load = useChanges({
    session,
    pane: widget.pane,
    comparison: tour.comparison,
    revision,
  });

  const base = load.kind === "ready" ? load.data : undefined;

  const files = useMemo(
    () =>
      base?.files
        .map(describeFile)
        .toSorted((left, right) => left.path.localeCompare(right.path)),
    [base],
  );

  const refresh = (
    <button
      type="button"
      disabled={load.kind === "ready" && load.refreshing}
      onClick={() => setRevision(revision + 1)}
    >
      Refresh
    </button>
  );

  if (base && files) {
    const review = {
      tour,
      session,
      base,
      files,
      pane: widget.pane,
      target: { ...target, pane: widget.pane, comparison: tour.comparison },
    };

    return (
      <Body
        view={view}
        review={review}
        id={`${widget.id}:${widget.revision}`}
        picker={picker}
        refresh={refresh}
      />
    );
  }

  return (
    <div className={styles.empty}>
      <div className={sourceStyles.toolbar}>{picker}</div>
      <Message>
        {load.kind === "failed"
          ? `Could not read the changes: ${load.problem}`
          : "Reading changes…"}
      </Message>
      {load.kind === "failed" ? (
        <div className={sourceStyles.toolbar}>{refresh}</div>
      ) : null}
    </div>
  );
}

/** Finds the Session's walkthroughs, reads the changes they describe and lays out the parts both views share. */
export function Shell(props: ShellProps) {
  const { session } = props.view;
  const { items, problem } = useWidgets(session);

  const tours = useMemo(
    () => items?.filter(({ data }) => isWalkthrough(data)),
    [items],
  );

  const { current: widget, choose } = useChosenWidget(
    session,
    "walkthrough",
    tours,
  );

  const read = useMemo(() => widget && decode(widget.data), [widget]);

  if (!widget || !read) {
    return (
      <div className={styles.empty}>
        {problem || !tours ? (
          <Message>{problem || "Reading walkthroughs…"}</Message>
        ) : (
          <>
            <h2>No walkthrough yet</h2>
            <p>
              The agent in this pane explains its changes step by step. The
              walkthrough appears here when it is ready.
            </p>
            <AskForm target={props.view.target} />
          </>
        )}
      </div>
    );
  }

  const picker = (
    <div className={styles.heading}>
      {tours && tours.length > 1 ? (
        <select
          aria-label="Walkthrough"
          value={widget.id}
          onChange={(event) => choose(event.target.value)}
        >
          {tours.map(({ id, title }) => (
            <option key={id} value={id}>
              {title}
            </option>
          ))}
        </select>
      ) : null}
      {problem ? (
        <span className={sourceStyles.problem} role="status">
          Not updating: {problem}
        </span>
      ) : null}
      <AskAgain target={props.view.target} />
    </div>
  );

  if (Result.isFailure(read)) {
    return (
      <div className={styles.empty}>
        <div className={sourceStyles.toolbar}>{picker}</div>
        <h2>{widget.title} cannot be shown</h2>
        <p>Ask the agent to fix the data of widget {widget.id}:</p>
        <pre className={styles.problem}>{read.failure.message}</pre>
      </div>
    );
  }

  return (
    <Opened
      key={`${widget.id}:${widget.revision}`}
      {...props}
      widget={widget}
      tour={read.success}
      picker={picker}
    />
  );
}
