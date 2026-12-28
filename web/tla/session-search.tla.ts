import { searchMatches } from "../model/search.ts";

type Query = "" | " Ab " | "ba" | "bb" | "aba";

let query: Query = "";

export function filter(needle: Query) {
  query = needle;
}

export function SearchMatchesOneFieldInOrderIgnoringCase(): boolean {
  const expected = query === "" || query === " Ab ";

  return (
    searchMatches(query, "Alpha B", "More") === expected &&
    !searchMatches("ab", "a", "b")
  );
}
