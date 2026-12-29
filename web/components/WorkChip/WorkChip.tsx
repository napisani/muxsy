import { useId, useState } from "react";
import {
  LOCAL_HOST,
  type Agent,
  type LineReview,
  type Session,
} from "../../api/contracts.ts";
import { viewHref, type SourceTarget } from "../../app/route-fragment.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { useWorkOnOpen } from "../../hooks/useWorkOnOpen.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { AgentState } from "../../model/present.ts";
import { behindBase, onlyHere, shortWork } from "../../model/work.ts";
import { useAnnotationDrafts } from "../Annotations/draftContext.ts";
import { ReviewMarks } from "../ReviewMarks/ReviewMarks.tsx";
import styles from "./WorkChip.module.css";

type Props = {
  session: Session;
  agent?: Agent;
  address?: string;
  source?: SourceTarget;
};

/** Where a session's work stands: its review, and what only its checkout has. Choosing it spells that out. */
export function WorkChip({ session, agent, address, source }: Props) {
  useWorkOnOpen(session);
  const id = useId();
  const { review, work } = session.metadata;
  const { ahead, edits } = shortWork(work);

  const only = review || ahead || edits ? undefined : behindBase(work);

  if (!review && !ahead && !edits && !only) {
    return null;
  }

  return (
    <>
      <button
        type="button"
        className={styles.chip}
        popoverTarget={id}
        title="Review and work on this machine"
      >
        <span className="visually-hidden">Work: </span>
        {review ? <ReviewMarks review={review} stacked={false} /> : null}
        {ahead ? <span>{ahead}</span> : null}
        {edits ? (
          <span className={review ? styles.edits : undefined}>{edits}</span>
        ) : null}
        {only ? <span>{only} behind</span> : null}
      </button>
      <div
        id={id}
        popover="auto"
        role="group"
        aria-label="Review and work"
        className={styles.panel}
      >
        <WorkPanel
          session={session}
          agent={agent}
          address={address}
          source={source}
        />
      </div>
    </>
  );
}

function WorkPanel({ session, agent, address, source }: Props) {
  const { line, review, work } = session.metadata;
  const { list } = useDaemon();

  const canAsk =
    agent !== undefined &&
    address !== undefined &&
    agent.state !== AgentState.exited &&
    hostCapabilities(list, session.host)?.agent_send !== false;

  return (
    <>
      {line ? (
        <h3>
          {line}
          {work?.base && work.base !== line ? ` → ${work.base}` : null}
        </h3>
      ) : null}
      <CheckoutFacts session={session} />
      {review ? (
        <ReviewFacts
          review={review}
          asks={canAsk ? { address, kind: agent.kind } : undefined}
        />
      ) : null}
      <div className={styles.links}>
        {source ? (
          <a
            href={viewHref("muxsy.changes", source)}
            onClick={(event) =>
              event.currentTarget
                .closest<HTMLElement>("[popover]")
                ?.hidePopover()
            }
          >
            Review changes
          </a>
        ) : null}
        {review?.url ? (
          <a href={review.url} target="_blank" rel="noreferrer">
            Open {review.noun ?? "review"} <span aria-hidden="true">↗</span>
          </a>
        ) : null}
      </div>
    </>
  );
}

function CheckoutFacts({ session }: { session: Session }) {
  const { work } = session.metadata;
  const held = onlyHere(work);
  const behind = behindBase(work);

  return held.length > 0 || behind ? (
    <dl>
      {held.length > 0 ? (
        <div>
          <dt>
            {session.host === LOCAL_HOST
              ? "On this machine"
              : `On ${session.host}`}
          </dt>
          {held.map((fact) => (
            <dd key={fact}>{fact}</dd>
          ))}
        </div>
      ) : null}
      {behind ? (
        <div>
          <dt>Behind {work?.base}</dt>
          <dd>{behind}</dd>
        </div>
      ) : null}
    </dl>
  ) : null;
}

type Asks = { address: string; kind: string };

const checkText = new Map([
  ["passing", "Checks passing"],
  ["pending", "Checks running"],
  ["failing", "Checks failing"],
]);

const verdictText = new Map([
  ["approved", "Approved"],
  ["changes-requested", "Changes requested"],
  ["needed", "Needs a review"],
]);

function ReviewFacts({ review, asks }: { review: LineReview; asks?: Asks }) {
  const { failing = [], comments = 0, stack } = review;
  const named = [review.noun, review.label].filter(Boolean).join(" ");
  const place = review.url ? `${named} (${review.url})` : named;
  const verdict = verdictText.get(review.verdict ?? "");
  const checks = checkText.get(review.checks ?? "");

  return (
    <section>
      <p className={styles.review}>
        <strong>{review.label}</strong> {review.title}
        <span className={styles.state}>{review.state ?? "open"}</span>
      </p>
      {checks ? (
        <div className={styles.fact}>
          <span>
            {failing.length > 0
              ? `Failing: ${failing.slice(0, 3).join(", ")}${failing.length > 3 ? ` and ${failing.length - 3} more` : ""}`
              : checks}
          </span>
          {asks && review.checks === "failing" ? (
            <Ask
              {...asks}
              label={`Ask ${asks.kind} to fix`}
              text={`Checks fail on ${place}. Find out which and why, and fix them.`}
            />
          ) : null}
        </div>
      ) : null}
      {verdict ? <p className={styles.fact}>{verdict}</p> : null}
      {comments > 0 ? (
        <div className={styles.fact}>
          <span>
            {comments} open {comments === 1 ? "comment" : "comments"}
          </span>
          {asks ? (
            <Ask
              {...asks}
              label={`Ask ${asks.kind} to address`}
              text={`${comments === 1 ? "A review comment is" : `${comments} review comments are`} open on ${place}. Read ${comments === 1 ? "it" : "them"} and make the changes asked for. Tell me about any you disagree with.`}
            />
          ) : null}
        </div>
      ) : null}
      {stack ? (
        <p className={styles.fact}>
          <span>
            {stack.position} of {stack.total} in its stack
          </span>
          <span className={styles.stack}>
            <StackLink link={stack.below} name="Below" />
            <StackLink link={stack.above} name="Above" />
          </span>
        </p>
      ) : null}
    </section>
  );
}

function StackLink({
  link,
  name,
}: {
  link?: { label: string; url?: string };
  name: string;
}) {
  return link?.url ? (
    <a href={link.url} target="_blank" rel="noreferrer">
      {name} {link.label}
    </a>
  ) : null;
}

/** Queues a request with the session's agent, once. */
function Ask({ address, label, text }: Asks & { label: string; text: string }) {
  const { post } = useAnnotationDrafts();
  const [said, setSaid] = useState("");
  const [asked, setAsked] = useState(false);

  return (
    <>
      <button
        type="button"
        disabled={asked}
        onClick={() => {
          setAsked(true);
          setSaid("Sending…");
          post(address, text, { via: "Review" }, (problem) => {
            setSaid(
              problem
                ? `Could not confirm the request: ${problem}. Check the agent before asking again.`
                : "Asked",
            );
          });
        }}
      >
        {label}
      </button>
      <span role="status" className={styles.said}>
        {said}
      </span>
    </>
  );
}
