import {
  describeFile,
  emptyFilters,
  hunkStops,
  isViewed,
  matchingFiles,
  mountEffect,
  sessionKey,
  type DiffAnchor,
  type FileChange,
  type Filters,
  type Load,
  type ReviewProps,
  type ReviewSpot,
  type Viewed,
  useAnnotationTools,
  useChanges,
  useNoteCounts,
  useRunEffect,
  useSessionChoice,
  useSessionSwitch,
} from "@muxsy/sdk";
import { Effect, Schema } from "effect";
import {
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { noteElement } from "./notes.tsx";
import type { EdgeJump } from "./Patch.tsx";

const viewedEntries = Schema.fromJsonString(
  Schema.Array(Schema.Tuple([Schema.String, Schema.String])),
);

function readViewed(key: string) {
  return Effect.try(() => localStorage.getItem(key) ?? "[]").pipe(
    Effect.flatMap(Schema.decodeUnknownEffect(viewedEntries)),
    Effect.map((entries): Viewed => new Map(entries)),
    Effect.orElseSucceed((): Viewed => new Map()),
  );
}

function saveViewed(key: string, viewed: Viewed) {
  return Schema.encodeEffect(viewedEntries)([...viewed]).pipe(
    Effect.flatMap((data) => Effect.try(() => localStorage.setItem(key, data))),
    // The current review still tracks viewed files if browser storage is unavailable.
    Effect.ignore,
  );
}

function nextUnviewed(
  files: readonly FileChange[],
  current: number,
  viewed: Viewed,
): FileChange | undefined {
  for (let step = 1; step < files.length; step++) {
    const file = files[(current + step) % files.length];

    if (file && !isViewed(file, viewed)) {
      return file;
    }
  }

  return undefined;
}

function useReviewFiles(
  {
    session,
    pane,
    base,
    path,
  }: Pick<ReviewProps, "session" | "pane" | "base" | "path">,
  filters: Filters,
  viewed: Viewed,
  notes: ReadonlyMap<string, number>,
  {
    jump,
    spot,
    requested,
  }: {
    jump?: DiffAnchor;
    /** Where a guide is. No filter hides its file. */
    spot?: ReviewSpot;
    requested?: string;
  },
) {
  const kept = jump ? undefined : spot?.path;
  const wanted = jump?.path ?? kept ?? requested;
  const contains = filters.contains.trim();

  const search = useChanges({
    session,
    pane,
    contains,
    handle: base.review.handle,
    enabled: contains !== "",
  });

  const total = useMemo(
    () =>
      base.files
        .map(describeFile)
        .toSorted((left, right) => left.path.localeCompare(right.path)),
    [base.files],
  );

  const matching = search.kind === "ready" ? search.data.files : undefined;

  const found = useMemo(() => {
    if (!contains) {
      return total;
    }

    return (matching ?? [])
      .map(describeFile)
      .toSorted((left, right) => left.path.localeCompare(right.path));
  }, [contains, matching, total]);

  const matched = matchingFiles(found, filters, viewed, notes);

  const missed = matched.some((file) => file.path === kept)
    ? undefined
    : total.find((file) => file.path === kept);

  const files = missed
    ? [...matched, missed].toSorted((left, right) =>
        left.path.localeCompare(right.path),
      )
    : matched;

  const unavailable =
    path && wanted === path && !total.some((entry) => entry.path === path);

  const current = unavailable
    ? undefined
    : (files.find((file) => file.path === wanted) ?? files[0]);

  const skipped = found.filter((file) => file.deferred).length;

  const emptyNote = unavailable
    ? `${path} has no changes in this comparison.`
    : noFileNote(contains, search, total.length);

  const searchProblem = search.kind === "failed" ? search.problem : undefined;
  const unsearched = search.kind === "ready" ? search.data.unsearched : 0;

  return {
    total,
    files,
    current,
    skipped,
    emptyNote,
    searchProblem,
    unsearched,
  };
}

function noFileNote(contains: string, search: Load, count: number): string {
  if (contains && search.kind === "pending") {
    return "Searching changed files…";
  }

  if (contains && search.kind === "failed") {
    return `Content search failed: ${search.problem}`;
  }

  return count
    ? "No files match the filters."
    : "No changes in this comparison.";
}

function fileAtTop(stream: HTMLElement, current?: string) {
  const line = stream.getBoundingClientRect().top + 1;

  const articles = [...stream.querySelectorAll<HTMLElement>("[data-file]")];

  const top = (article?: HTMLElement) =>
    article?.getBoundingClientRect().top ?? 0;

  // The last files can be too short to reach the top, so at the end one that
  // was picked and is still wholly in view keeps its place.
  if (stream.scrollTop + stream.clientHeight >= stream.scrollHeight - 1) {
    const kept = articles.find((article) => article.dataset.file === current);

    return kept && top(kept) >= line - 2
      ? current
      : articles.at(-1)?.dataset.file;
  }

  return (articles.findLast((article) => top(article) <= line) ?? articles[0])
    ?.dataset.file;
}

/** The file at the top of the continuous stream, until another is picked. */
function useReadingFile(
  files: readonly FileChange[],
  currentPath: string | undefined,
  continuous: boolean,
) {
  const [scrolled, setScrolled] = useState<{ from?: string; path?: string }>(
    {},
  );

  const followed =
    continuous &&
    scrolled.from === currentPath &&
    files.some((file) => file.path === scrolled.path);

  const reading = followed ? scrolled.path : currentPath;

  return {
    reading,
    follow: (stream: HTMLElement) => {
      const path = fileAtTop(stream, reading);

      setScrolled((last) =>
        last.from === currentPath && last.path === path
          ? last
          : { from: currentPath, path },
      );
    },
    unfollow: () => setScrolled({}),
  };
}

function useReviewNavigation({
  files,
  currentPath,
  continuous,
  jump,
  spot,
  select,
  onPick,
}: {
  files: readonly FileChange[];
  currentPath?: string;
  continuous: boolean;
  jump?: DiffAnchor;
  spot?: ReviewSpot;
  select: (path: string) => void;
  onPick: () => void;
}) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const [edge, setEdge] = useState<EdgeJump & { path: string }>();
  const serial = useRef(0);
  const stream = useRef<HTMLDivElement>(null);
  const edgePath = edge?.path;
  const edgeSerial = edge?.serial;
  const [seen, setSeen] = useState(spot);

  if (seen !== spot) {
    setSeen(spot);

    const path = spot?.path;

    if (path) {
      setEdge(undefined);

      if (closed.has(path)) {
        toggleFile(path);
      }
    }
  }

  // Where the stream was put to show a note. Files that load above the note
  // move it, so it is shown again until the reader scrolls away from here.
  const held = useRef<number>(undefined);

  function reveal() {
    const region = stream.current;

    if (!continuous || !region || !currentPath) {
      return;
    }

    if (spot && !spot.path) {
      region.scrollTo({ top: 0 });
    } else if (edgePath !== currentPath && !jump) {
      const file = region.querySelector<HTMLElement>(
        `[data-file="${CSS.escape(currentPath)}"]`,
      );

      const note = spot?.note ? noteElement(file, spot.note) : undefined;

      (note ?? file)?.scrollIntoView({ block: note ? "center" : "start" });
    }

    if (held.current !== undefined) {
      held.current = region.scrollTop;
    }
  }

  const showCurrent = useEffectEvent(reveal);

  useLayoutEffect(() => {
    showCurrent();
  }, [continuous, currentPath, edgePath, edgeSerial, jump, spot]);

  useLayoutEffect(() => {
    held.current =
      continuous && spot?.path ? stream.current?.scrollTop : undefined;
  }, [continuous, spot]);

  function toggleFile(path: string) {
    setClosed((previous) => {
      const next = new Set(previous);

      if (!next.delete(path)) {
        next.add(path);
      }

      return next;
    });
  }

  function pick(path: string) {
    onPick();
    select(path);
    setEdge(undefined);

    if (closed.has(path)) {
      toggleFile(path);
    }

    if (continuous && path === currentPath) {
      stream.current
        ?.querySelector(`[data-file="${CSS.escape(path)}"]`)
        ?.scrollIntoView({ block: "start" });
    }
  }

  function moveHunk(path: string, direction: 1 | -1) {
    let index = files.findIndex((file) => file.path === path) + direction;

    while (index >= 0 && index < files.length) {
      const file = files[index];

      if (file && (file.deferred || hunkStops(file.hunks).length)) {
        pick(file.path);
        setEdge({
          path: file.path,
          edge: direction === 1 ? "first" : "last",
          serial: ++serial.current,
        });

        return;
      }

      index += direction;
    }
  }

  return {
    closed,
    fold: setClosed,
    edge,
    stream,
    pick,
    moveHunk,
    toggleFile,
    settle: () => {
      if (held.current !== undefined) {
        reveal();
      }
    },
    letGo: (region: HTMLElement) => {
      if (Math.abs(region.scrollTop - (held.current ?? 0)) > 2) {
        held.current = undefined;
      }
    },
  };
}

function activeFilters(filters: Filters) {
  const { kinds, changes, ...other } = filters;

  const active = {
    ...other,
    kinds: kinds.length !== emptyFilters.kinds.length,
    changes: changes.length !== emptyFilters.changes.length,
  };

  return Object.entries(active)
    .filter(([, value]) => Boolean(value))
    .map(([key]) => key)
    .join(", ");
}

/** A review, whichever way it is read: which files show, which is being read, and what the reader does about them. */
export type ReviewReading = ReturnType<typeof useReview>;

/** The files marked viewed, remembered in this browser for one comparison. */
function useViewed(key: string) {
  const [viewed, setViewed] = useState<Viewed>(() => new Map());
  const run = useRunEffect();

  useLayoutEffect(
    () => mountEffect(readViewed(key).pipe(Effect.map(setViewed))),
    [key],
  );

  function toggle(file: FileChange) {
    const next = new Map(viewed);

    if (isViewed(file, viewed)) {
      next.delete(file.path);
    } else {
      next.set(file.path, file.fingerprint);
    }

    setViewed(next);
    run(saveViewed(key, next));
  }

  return [viewed, toggle] as const;
}

/** Whether the list of files is open. On a small screen it covers the diff, so it opens for one choice at a time. */
function useListOpen(session: string, compact: boolean, jumping: boolean) {
  const [beside, setBeside] = useSessionSwitch(session, "changes.files", true);
  const [over, setOver] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const open = compact ? !jumping && over : beside;

  return {
    open,
    set: compact ? setOver : setBeside,
    /** Uncovers the diff. */
    uncover: setOver,
    button,
  };
}

/** The annotation the reader followed to this comparison, or whether it belongs to another. */
function useJump(review: string) {
  const tools = useAnnotationTools();
  const followed = tools?.jump?.kind === "diff" ? tools.jump : undefined;
  const jump = followed?.reviewKey === review ? followed : undefined;

  return {
    jump,
    elsewhere: followed !== jump,
    clear: () => tools?.clearJump(),
  };
}

/**
 * Reads one comparison. A file comes to be read by the link that opened the
 * page, a pick, an annotation, a guide, a hunk past the end of the last file or
 * by scrolling to it; each ends what the one before had set.
 */
export function useReview({
  session,
  pane,
  agent,
  base,
  path,
  guide,
  compact,
}: Pick<
  ReviewProps,
  "session" | "pane" | "agent" | "base" | "path" | "guide"
> & {
  compact: boolean;
}) {
  const spot = guide?.spot;
  const own = sessionKey(session);
  const { jump, elsewhere, clear } = useJump(base.review.key);
  const [saved, setFilters] = useState<Filters>(emptyFilters);
  const filters = jump ? emptyFilters : saved;
  const [requested, setRequested] = useSessionChoice(own, "changes.file");

  const [continuous, setContinuous] = useSessionSwitch(
    own,
    "changes.continuous",
    false,
  );

  const [viewed, toggleViewed] = useViewed(
    `muxsy:changes:viewed:${session.host}:${base.review.key}`,
  );

  const list = useListOpen(own, compact, jump !== undefined);
  const { uncover } = list;
  const notes = useNoteCounts(agent, "diff", base.review.key);

  const [sent, setSent] = useState<{ path?: string; spot?: ReviewSpot }>({});

  if (sent.path !== path || sent.spot !== spot) {
    setSent({ path, spot });

    const linked = path !== undefined && path !== sent.path;

    if (linked) {
      setFilters(emptyFilters);
    }

    if (linked || (spot && spot !== sent.spot)) {
      uncover(false);
    }
  }

  useLayoutEffect(() => {
    if (path) {
      setRequested(path);
    }
  }, [path, setRequested]);

  const { current, ...found } = useReviewFiles(
    { session, pane, base, path },
    filters,
    viewed,
    notes,
    { jump, spot, requested },
  );

  const { files } = found;

  const { reading, follow, unfollow } = useReadingFile(
    files,
    current?.path,
    continuous,
  );

  const index = files.findIndex((file) => file.path === reading);

  const { closed, edge, stream, settle, letGo, ...moves } = useReviewNavigation(
    {
      files,
      currentPath: current?.path,
      continuous,
      jump,
      spot,
      select: setRequested,
      onPick: () => {
        unfollow();

        if (jump) {
          setFilters(emptyFilters);
        }

        clear();
        uncover(false);

        if (compact && list.open) {
          list.button.current?.focus();
        }

        guide?.onLeave();
      },
    },
  );

  const scrolled = (region: HTMLElement) => {
    letGo(region);
    follow(region);
  };

  return {
    ...found,
    ...moves,
    /** The file the reader was sent to, and the one now at the top of the stream. */
    current,
    reading,
    /** Of the file being read, from 1. */
    position: index + 1,
    unviewed: nextUnviewed(files, index, viewed),
    /** Whether the annotation followed here is about something this comparison has not got. */
    missing: elsewhere || (jump && jump.path !== current?.path) === true,
    filters,
    activeFilters: activeFilters(filters),
    filter: (next: Filters) => {
      clear();
      setFilters(next);
    },
    viewed,
    toggleViewed,
    notes,
    continuous,
    toggleContinuous: () => {
      // One file at a time opens on the one being read.
      if (continuous && reading) {
        setRequested(reading);

        if (reading !== current?.path) {
          guide?.onLeave();
        }
      }

      setContinuous(!continuous);
    },
    list: {
      open: list.open,
      button: list.button,
      toggle: () => {
        if (compact && jump) {
          setFilters(emptyFilters);
          setRequested(current?.path);
          clear();
        }

        list.set(!list.open);
      },
    },
    stream: {
      ref: stream,
      scrolled,
      /** One of its files changed height. */
      resized: (region: HTMLElement) => {
        settle();
        scrolled(region);
      },
    },
    /** Where in a file the reader was sent, and whether it is folded. */
    placeIn: ({ path }: FileChange) => ({
      jump: jump?.path === path ? jump : undefined,
      edge: edge?.path === path ? edge : undefined,
      spot: spot?.path === path ? spot : undefined,
      folded: closed.has(path) && jump?.path !== path,
    }),
  };
}
