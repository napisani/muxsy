import type { ChangedFile } from "../../api/contracts.ts";
import { globsMatcher, parseGlobs } from "./pathGlob.ts";

export const fileKinds = ["Implementation", "Tests", "Docs", "Config"] as const;
export const changeKinds = ["Modified", "Added", "Deleted"] as const;

export type FileKind = (typeof fileKinds)[number];

export type ChangeKind = (typeof changeKinds)[number];

export type Line = {
  kind: "same" | "added" | "deleted" | "note";
  text: string;
  before?: number;
  after?: number;
};

export type Hunk = { heading: string; lines: Line[] };

export type FileChange = ChangedFile & {
  kind: FileKind;
  change: ChangeKind;
  hunks: Hunk[];
  adds: number;
  deletes: number;
  fingerprint: string;
};

const hunkHeader = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/;

const changesByStatus = {
  modified: "Modified",
  deleted: "Deleted",
  added: "Added",
  untracked: "Added",
} satisfies Record<ChangedFile["status"], ChangeKind>;

function hunksOf(patch: string): Hunk[] {
  const hunks: Hunk[] = [];
  let before = 0;
  let after = 0;
  let beforeEnd = 0;
  let afterEnd = 0;

  for (const row of patch.split("\n")) {
    const header = hunkHeader.exec(row);

    if (header) {
      before = Number(header[1]);
      after = Number(header[3]);
      beforeEnd = before + Number(header[2] ?? 1);
      afterEnd = after + Number(header[4] ?? 1);
      hunks.push({ heading: row, lines: [] });
      continue;
    }

    const hunk = hunks.at(-1);

    if (
      !hunk ||
      (before >= beforeEnd && after >= afterEnd && row[0] !== "\\")
    ) {
      continue;
    }

    switch (row[0]) {
      case " ":
        hunk.lines.push({
          kind: "same",
          before: before++,
          after: after++,
          text: row.slice(1),
        });
        break;
      case "+":
        hunk.lines.push({ kind: "added", after: after++, text: row.slice(1) });
        break;
      case "-":
        hunk.lines.push({
          kind: "deleted",
          before: before++,
          text: row.slice(1),
        });
        break;
      case "\\":
        hunk.lines.push({ kind: "note", text: row.slice(2) });
        break;
    }
  }

  return hunks;
}

export function fileKind(path: string): FileKind {
  const lower = path.toLowerCase();

  if (/(^|\/)(?:tests?|__tests__|testdata)\/|[._](test|spec)[._]/.test(lower)) {
    return "Tests";
  }

  if (/(^|\/)docs?\/|\.(md|mdx|rst|adoc)$/.test(lower)) {
    return "Docs";
  }

  if (
    /\.(ya?ml|toml|json|ini|lock)$|(^|\/)(?:\.\w*rc|makefile|dockerfile)$/.test(
      lower,
    )
  ) {
    return "Config";
  }

  return "Implementation";
}

export function describeFile(file: ChangedFile): FileChange {
  const hunks = hunksOf(file.patch);
  const lines = hunks.flatMap((hunk) => hunk.lines);
  const change = changesByStatus[file.status];
  let hash = 2166136261;

  for (const char of file.patch) {
    hash = Math.imul(hash ^ (char.codePointAt(0) ?? 0), 16777619);
  }

  return {
    ...file,
    hunks,
    change,
    kind: fileKind(file.path),
    adds: lines.filter((line) => line.kind === "added").length,
    deletes: lines.filter((line) => line.kind === "deleted").length,
    fingerprint: `${file.status}:${hash}`,
  };
}

export type Filters = {
  name: string;
  globs: string;
  contains: string;
  token: string;
  kinds: readonly FileKind[];
  changes: readonly ChangeKind[];
  hideViewed: boolean;
  withAnnotations: boolean;
};

export const emptyFilters: Filters = {
  name: "",
  globs: "",
  contains: "",
  token: "",
  kinds: fileKinds,
  changes: changeKinds,
  hideViewed: false,
  withAnnotations: false,
};

export type Viewed = ReadonlyMap<string, string>;

export function escapeRegex(text: string): string {
  return text.replace(/[\\^$.*+?()[\]{}|]/g, "\\$&");
}

export function isViewed(file: FileChange, viewed: Viewed): boolean {
  return !file.deferred && viewed.get(file.path) === file.fingerprint;
}

export function matchingFiles(
  files: readonly FileChange[],
  filters: Filters,
  viewed: Viewed,
  notes?: ReadonlyMap<string, number>,
): FileChange[] {
  const name = filters.name.trim().toLowerCase();
  const parsed = parseGlobs(filters.globs);

  if (!parsed.globs) {
    return [];
  }

  const inPaths = globsMatcher(parsed.globs);
  const token = filters.token.trim();

  const changed = token
    ? new RegExp(`(?:^|[^\\w$])${escapeRegex(token)}(?=$|[^\\w$])`)
    : undefined;

  return files.filter(
    (file) =>
      filters.kinds.includes(file.kind) &&
      filters.changes.includes(file.change) &&
      (file.path.toLowerCase().includes(name) ||
        file.previous_path?.toLowerCase().includes(name)) &&
      (inPaths(file.path) ||
        (file.previous_path && inPaths(file.previous_path))) &&
      (!changed ||
        file.hunks.some((hunk) =>
          hunk.lines.some(
            (line) =>
              (line.kind === "added" || line.kind === "deleted") &&
              changed.test(line.text),
          ),
        )) &&
      (!filters.hideViewed || !isViewed(file, viewed)) &&
      (!filters.withAnnotations || notes?.has(file.path)),
  );
}

export type Folder = {
  name: string;
  path: string;
  files: FileChange[];
  folders: Folder[];
};

export function fileTree(files: readonly FileChange[]): Folder {
  const root: Folder = { name: "", path: "", files: [], folders: [] };

  for (const file of files) {
    let at = root;

    for (const name of file.path.split("/").slice(0, -1)) {
      let child = at.folders.find((folder) => folder.name === name);

      if (!child) {
        child = {
          name,
          path: at.path ? `${at.path}/${name}` : name,
          folders: [],
          files: [],
        };
        at.folders.push(child);
      }

      at = child;
    }

    at.files.push(file);
  }

  return root;
}
