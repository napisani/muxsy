import {
  Fragment,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  type ReactNode,
  type RefObject,
} from "react";
import type { Agent, Turn } from "../../api/contracts.ts";
import { usePinnedScroll } from "../../hooks/usePinnedScroll.ts";
import { AgentState } from "../../model/present.ts";
import { TextAnnotation } from "../AgentPanel/TextAnnotation.tsx";
import { WaitingPane } from "../AgentPanel/WaitingPane.tsx";
import { JumpToLatest } from "../Screen/JumpToLatest.tsx";
import styles from "./Conversation.module.css";
import { TurnView } from "./TurnView.tsx";
import { useConversation } from "./useConversation.ts";
import { WorkingNote } from "./WorkingNote.tsx";

type Props = {
  agent: Agent;
  address: string;
  /** Whether what the agent said can be annotated for it. */
  annotates: boolean;
  /** The screen of an agent that waits on an answer. */
  waitingPane?: string;
  empty: ReactNode;
  /** What to show for a conversation that cannot be read. */
  instead: (problem: string) => ReactNode;
  /** What to draw under a turn, such as what the agent opened during it. */
  after?: AfterTurn;
};

/** A document goes at its opening call, or under the turn if the record lacks the call. */
export type AfterTurn = (
  turn: Turn,
  next: Turn | undefined,
  openings: ReadonlyMap<string, string>,
) => { steps: ReadonlyMap<number, ReactNode>; after: ReactNode };

/** What a person and an agent said to each other, with what the agent did in between folded away. */
export function Conversation(props: Props) {
  const { state, problem, failures, conversation, asking, readOlder } =
    useConversation(props.address, props.agent);

  if (state === "unavailable") {
    return props.instead(problem ?? "The conversation could not be read.");
  }

  return (
    <Messages
      {...props}
      turns={conversation.turns}
      older={conversation.older}
      asking={asking}
      onOlder={readOlder}
      // One failed read is soon made up for.
      behind={failures > 1 ? problem : undefined}
      empty={
        state === "loading" ? (
          <p className={styles.note}>Reading the conversation…</p>
        ) : (
          props.empty
        )
      }
    />
  );
}

function Messages({
  agent,
  address,
  annotates,
  waitingPane,
  empty,
  turns,
  older,
  asking,
  onOlder,
  behind,
  after,
}: Omit<Props, "instead"> & {
  turns: readonly Turn[];
  older?: string;
  asking: boolean;
  onOlder: () => void;
  /** Why the latest turns may be missing. */
  behind?: string;
}) {
  // Every change to them counts: a turn that ends grows by a row of its own.
  const content = useMemo(() => ({ turns, waitingPane }), [turns, waitingPane]);
  const last = turns.at(-1);

  const { ref, onScroll, away, toEnd, jumpTo } = usePinnedScroll<
    HTMLDivElement,
    typeof content
  >(content);

  useSteadyScroll(ref, turns[0]?.id);

  const openings = useMemo(() => {
    const recorded = new Map<string, string>();

    for (const turn of turns) {
      for (const step of turn.steps ?? []) {
        if (step.widget) {
          recorded.set(step.widget, turn.id);
        }
      }
    }

    return recorded;
  }, [turns]);

  const passages = useMemo(
    () => new Map(turns.map((turn) => [turn.id, turn.answer ?? ""])),
    [turns],
  );

  return (
    <section className={styles.conversation} aria-label="Conversation">
      <div
        ref={ref}
        onScroll={onScroll}
        // What a click unfolds moves the end without a scroll. Following it
        // still would take what was unfolded away.
        onClick={() => requestAnimationFrame(onScroll)}
        className={styles.messages}
        role="region"
        aria-label="Messages"
        tabIndex={0}
      >
        {older ? (
          <Older
            key={older}
            region={ref}
            disabled={asking}
            onReached={onOlder}
          />
        ) : null}
        {turns.length > 0
          ? turns.map((turn, index) => {
              const documents = after?.(turn, turns[index + 1], openings);

              return (
                <Fragment key={turn.id}>
                  <TurnView
                    turn={turn}
                    address={address}
                    documents={documents?.steps}
                  />
                  {documents?.after}
                </Fragment>
              );
            })
          : empty}
        {last && !last.running && agent.state === AgentState.working ? (
          <WorkingNote agent={agent} />
        ) : null}
        {behind ? (
          <p className={styles.note} role="status">
            Not up to date: {behind}
          </p>
        ) : null}
        <WaitingPane text={waitingPane} />
      </div>
      {away ? <JumpToLatest onJump={toEnd} /> : null}
      {annotates ? (
        <TextAnnotation
          address={address}
          passages={passages}
          region={ref}
          onJump={jumpTo}
        />
      ) : null}
    </section>
  );
}

/** Keeps what is being read in place when older turns arrive above it, which Safari does not do by itself. */
function useSteadyScroll(
  region: RefObject<HTMLElement | null>,
  first: string | undefined,
) {
  const was = useRef<{ id: string; top: number }>(undefined);

  useLayoutEffect(() => {
    const scroller = region.current;

    const topOf = (id: string) =>
      scroller?.querySelector<HTMLElement>(`[data-turn="${CSS.escape(id)}"]`)
        ?.offsetTop;

    const before = was.current;
    const now = before && before.id !== first ? topOf(before.id) : undefined;

    if (scroller && before && now !== undefined) {
      scroller.scrollBy({ top: now - before.top, behavior: "instant" });
    }

    was.current = first ? { id: first, top: topOf(first) ?? 0 } : undefined;
  });
}

/** Asks for older turns when it is scrolled to, or pressed after a read that failed. */
function Older({
  region,
  disabled,
  onReached,
}: {
  region: RefObject<HTMLElement | null>;
  disabled: boolean;
  onReached: () => void;
}) {
  const button = useRef<HTMLButtonElement>(null);
  const reached = useEffectEvent(onReached);

  useEffect(() => {
    const element = button.current;

    if (!element) {
      return;
    }

    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry?.isIntersecting) {
          reached();
        }
      },
      { root: region.current, rootMargin: "300px 0px 0px" },
    );

    observer.observe(element);

    return () => observer.disconnect();
  }, [region]);

  return (
    <button
      ref={button}
      type="button"
      className={styles.older}
      disabled={disabled}
      onClick={onReached}
    >
      {disabled ? "Reading older messages…" : "Older messages"}
    </button>
  );
}
