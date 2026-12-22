import { fuzzy } from "../pages/changes/fileNavigation.ts";

type Query = "" | "Abc" | "aba" | "aa" | "ba";

type Path = "a/b/c" | "a/b/a" | "ba";

let path: Path = "a/b/c";
let query: Query = "";

export function filter(file: Path, text: Query) {
  path = file;
  query = text;
}

export function matchesOrderedSubsequence(): boolean {
  const matchingQueries: Record<Path, Query[]> = {
    "a/b/c": ["", "Abc"],
    "a/b/a": ["", "aba", "aa", "ba"],
    ba: ["", "ba"],
  };

  return fuzzy(path, query) === matchingQueries[path].includes(query);
}

export function ignoresCaseOnBothSides(): boolean {
  return fuzzy(path, query) === fuzzy(path.toUpperCase(), query.toUpperCase());
}
