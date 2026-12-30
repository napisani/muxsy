import type { Plugin } from "../../extensions/contracts.ts";
import { PluginReporter } from "../../extensions/loader.ts";
import { useRegistry } from "../../extensions/registry.ts";
import { Option, Schema } from "effect";
import {
  use,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  useCallback,
} from "react";
import type { AgentSkill } from "../../api/contracts.ts";
import type { FieldIds } from "../Form/Field.tsx";
import { composingKey, submitOnEnter } from "../Form/submitOnEnter.ts";
import styles from "./PromptInput.module.css";
import { matchingSkills, useSkills, type SkillTarget } from "./useSkills.ts";

const completionSchema = Schema.Array(
  Schema.Struct({
    name: Schema.String,
    insert: Schema.String,
    description: Schema.optional(Schema.String),
  }),
);

const completions = Option.liftThrowable(
  (complete: NonNullable<Plugin["complete"]>, address: string, query: string) =>
    Schema.decodeUnknownSync(completionSchema)(
      complete({ address, query }),
    ).slice(0, 5),
);

function useReferences(
  plugins: readonly Plugin[],
  address: string | undefined,
  query: string | undefined,
) {
  const report = use(PluginReporter);
  const matches: AgentSkill[] = [];
  const failed: string[] = [];

  if (address && query !== undefined) {
    for (const { id, complete } of plugins) {
      if (!complete) {
        continue;
      }

      const results = completions(complete, address, query);

      if (Option.isSome(results)) {
        matches.push(...results.value);
      } else {
        failed.push(id);
      }
    }
  }

  // Exceptions can include the draft. Send only provider identities and a fixed diagnostic.
  const failures = failed.join(" ");

  const notify = useEffectEvent(() => {
    for (const id of failed) {
      report(id, "Completion provider threw or returned invalid references.");
    }
  });

  useEffect(() => {
    if (failures) {
      notify();
    }
  }, [failures]);

  return matches.slice(0, 5);
}

function skillToken(
  text: string,
  caret: number | undefined,
  mentions: boolean,
) {
  if (caret === undefined) {
    return undefined;
  }

  const match = /(?:^|\s)([/@])([a-zA-Z0-9_:-]{0,64})$/.exec(
    text.slice(0, caret),
  );

  const mention = match?.[1] === "@";

  if (mention && !mentions) {
    return undefined;
  }

  const query = match?.[2];

  if (query === undefined) {
    return undefined;
  }

  const rest = /^[a-zA-Z0-9_:-]*/.exec(text.slice(caret))?.[0] ?? "";
  const end = caret + rest.length;
  const next = text[end];

  if (next && "/.:".includes(next)) {
    return undefined;
  }

  return { mention, query, start: caret - query.length - 1, end };
}

function useCompletions(
  target: SkillTarget | undefined,
  value: string,
  caret: number | undefined,
  inactive: boolean,
) {
  const { plugins } = useRegistry();
  const address = target && "agent" in target ? target.agent : undefined;
  const mentions = Boolean(address && plugins.some((p) => p.complete));

  const token =
    target && !inactive ? skillToken(value, caret, mentions) : undefined;

  const { listing, clearFailure } = useSkills(
    target,
    token !== undefined && !token.mention,
  );

  const references = useReferences(
    plugins,
    address,
    token?.mention ? token.query : undefined,
  );

  const matches =
    token && !token.mention && listing?.state === "ready"
      ? matchingSkills(listing.skills, token.query)
      : references;

  const label = token?.mention ? "References" : "Skills";

  let note: string | undefined;

  if (token && !token.mention && matches.length === 0) {
    if (!listing) {
      note = "Loading skills…";
    } else if (listing.state === "unavailable") {
      note = "Skills unavailable";
    } else {
      note = "No matching skills";
    }
  }

  return { token, clearFailure, matches, label, note, mentions };
}

/** A prompt is new text for an agent: browsers and password managers have nothing to fill in. Spelling is still marked. */
const noSuggestions = {
  autoComplete: "off",
  autoCorrect: "off",
  writingsuggestions: "false",
  "data-1p-ignore": "true",
  "data-lpignore": "true",
};

/** Edits a prompt and inserts a skill's native command without submitting it. */
export function PromptInput({
  id,
  describedBy,
  value,
  onChange,
  target,
  className,
  rows,
  placeholder,
  enterKeyHint,
  readOnly,
  inputRef,
  onRange,
}: FieldIds & {
  inputRef?: (node: HTMLTextAreaElement | null) => void;
  onRange?: (field: HTMLTextAreaElement) => void;
  value: string;
  onChange: (text: string) => void;
  target?: SkillTarget;
  className?: string;
  rows?: number;
  placeholder?: string;
  enterKeyHint?: "send";
  readOnly?: boolean;
}) {
  const box = useRef<HTMLTextAreaElement>(null);

  const bind = useCallback(
    (node: HTMLTextAreaElement | null) => {
      box.current = node;
      inputRef?.(node);
    },
    [inputRef],
  );

  const restoreCaret = useRef<number>(undefined);
  const activeOption = useRef<HTMLButtonElement>(null);
  const [caret, setCaret] = useState<number>();
  const [composing, setComposing] = useState(false);
  const [hidden, setHidden] = useState(false);
  const [selected, setSelected] = useState(0);

  const { token, clearFailure, matches, label, note, mentions } =
    useCompletions(target, value, caret, hidden || composing);

  const active = Math.min(selected, matches.length - 1);
  const listId = `${id}-skills`;

  useLayoutEffect(() => {
    const element = box.current;

    if (!element) {
      return;
    }

    if (restoreCaret.current !== undefined) {
      element.setSelectionRange(restoreCaret.current, restoreCaret.current);
      restoreCaret.current = undefined;
    }

    if (rows === 1) {
      element.style.height = "auto";
      element.style.height = `${element.scrollHeight}px`;
    }
  }, [value, caret, rows]);

  function readCaret(element: HTMLTextAreaElement) {
    onRange?.(element);

    const next =
      element.selectionStart === element.selectionEnd
        ? element.selectionStart
        : undefined;

    if (next !== caret) {
      setCaret(next);
      setSelected(0);
      setHidden(false);
    }
  }

  function insert(skill: AgentSkill) {
    if (!token) {
      return;
    }

    const tail = value.slice(token.end);
    const inserted = value.slice(0, token.start) + skill.insert;
    const separated = /^\s/.test(tail);
    const next = inserted + (separated ? "" : " ") + tail;
    const at = inserted.length + (tail.startsWith("\n") ? 0 : 1);
    box.current?.focus();
    restoreCaret.current = at;
    setCaret(at);
    setHidden(true);
    onChange(next);
  }

  function keys(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (composingKey(event) || composing) {
      return;
    }

    if (token && event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      setHidden(true);
      clearFailure();

      return;
    }

    if (active >= 0 && event.key === "Tab" && !event.shiftKey) {
      const skill = matches[active];

      if (skill) {
        event.preventDefault();
        insert(skill);

        return;
      }
    }

    if (active >= 0 && (event.key === "ArrowUp" || event.key === "ArrowDown")) {
      event.preventDefault();
      const step = event.key === "ArrowUp" ? -1 : 1;
      setSelected((active + step + matches.length) % matches.length);

      return;
    }

    submitOnEnter(event);
  }

  useLayoutEffect(() => {
    activeOption.current?.scrollIntoView?.({ block: "nearest" });
  }, [selected]);

  return (
    <div className={styles.editor}>
      <textarea
        {...noSuggestions}
        ref={bind}
        id={id}
        className={className}
        rows={rows}
        placeholder={placeholder}
        aria-describedby={describedBy}
        aria-autocomplete={target ? "list" : undefined}
        aria-controls={matches.length > 0 ? listId : undefined}
        aria-activedescendant={active >= 0 ? `${listId}-${active}` : undefined}
        value={value}
        readOnly={readOnly}
        enterKeyHint={enterKeyHint}
        onFocus={(event) => readCaret(event.currentTarget)}
        onSelect={(event) => readCaret(event.currentTarget)}
        onKeyUp={(event) => readCaret(event.currentTarget)}
        onClick={(event) => readCaret(event.currentTarget)}
        onBlur={() => {
          setCaret(undefined);
          clearFailure();
        }}
        onCompositionStart={() => setComposing(true)}
        onCompositionEnd={(event) => {
          setComposing(false);
          readCaret(event.currentTarget);
        }}
        onChange={(event) => {
          const element = event.currentTarget;
          onRange?.(element);
          setCaret(element.selectionEnd);
          setSelected(0);
          setHidden(false);

          if (!skillToken(element.value, element.selectionEnd, mentions)) {
            clearFailure();
          }

          onChange(element.value);
        }}
        onKeyDown={keys}
      />
      {matches.length > 0 ? (
        <div className={styles.menu}>
          <p className={styles.note}>{label} · Tap or click · ↑ ↓ then Tab</p>
          <div
            id={listId}
            className={styles.options}
            role="listbox"
            aria-label={label}
          >
            {matches.map((skill, index) => (
              <button
                ref={index === active ? activeOption : undefined}
                id={`${listId}-${index}`}
                key={index + ":" + skill.insert}
                type="button"
                role="option"
                aria-label={skill.name}
                aria-describedby={
                  skill.description ? `${listId}-desc-${index}` : undefined
                }
                aria-selected={index === active}
                tabIndex={-1}
                onMouseDown={(event) => {
                  // Cancel focus transfer without suppressing the touch click in WebKit.
                  event.preventDefault();
                }}
                onClick={() => insert(skill)}
              >
                <strong>{skill.name}</strong>
                {skill.description ? (
                  <span id={`${listId}-desc-${index}`}>
                    {skill.description}
                  </span>
                ) : null}
              </button>
            ))}
          </div>
        </div>
      ) : null}
      {note ? (
        <p className={styles.note} role="status">
          {note}
        </p>
      ) : null}
    </div>
  );
}
