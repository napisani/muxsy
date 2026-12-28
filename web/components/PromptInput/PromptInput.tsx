import { useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import type { AgentSkill } from "../../api/contracts.ts";
import type { FieldIds } from "../Form/Field.tsx";
import { composingKey, submitOnEnter } from "../Form/submitOnEnter.ts";
import styles from "./PromptInput.module.css";
import { matchingSkills, useSkills, type SkillTarget } from "./useSkills.ts";

function skillToken(text: string, caret: number | undefined) {
  if (caret === undefined) {
    return undefined;
  }

  const query = /(?:^|\s)\/([a-zA-Z0-9_-]{0,64})$/.exec(
    text.slice(0, caret),
  )?.[1];

  if (query === undefined) {
    return undefined;
  }

  const rest = /^[a-zA-Z0-9_-]*/.exec(text.slice(caret))?.[0] ?? "";
  const end = caret + rest.length;
  const next = text[end];

  if (next && "/.:".includes(next)) {
    return undefined;
  }

  return { query, start: caret - query.length - 1, end };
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
}: FieldIds & {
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
  const restoreCaret = useRef<number>(undefined);
  const activeOption = useRef<HTMLButtonElement>(null);
  const [caret, setCaret] = useState<number>();
  const [composing, setComposing] = useState(false);
  const [hidden, setHidden] = useState(false);
  const [selected, setSelected] = useState(0);

  const token =
    target && !hidden && !composing ? skillToken(value, caret) : undefined;

  const { listing, clearFailure } = useSkills(target, token !== undefined);

  const matches =
    token && listing?.state === "ready"
      ? matchingSkills(listing.skills, token.query)
      : [];

  const active = Math.min(selected, matches.length - 1);
  const listId = `${id}-skills`;
  let note: string | undefined;

  if (token && matches.length === 0) {
    if (!listing) {
      note = "Loading skills…";
    } else if (listing.state === "unavailable") {
      note = "Skills unavailable";
    } else {
      note = "No matching skills";
    }
  }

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
        ref={box}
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
          setCaret(element.selectionEnd);
          setSelected(0);
          setHidden(false);

          if (!skillToken(element.value, element.selectionEnd)) {
            clearFailure();
          }

          onChange(element.value);
        }}
        onKeyDown={keys}
      />
      {matches.length > 0 ? (
        <div className={styles.menu}>
          <p className={styles.note}>Skills · Tap or click · ↑ ↓ then Tab</p>
          <div
            id={listId}
            className={styles.options}
            role="listbox"
            aria-label="Skills"
          >
            {matches.map((skill, index) => (
              <button
                ref={index === active ? activeOption : undefined}
                id={`${listId}-${index}`}
                key={skill.insert}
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
