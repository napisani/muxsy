// The filter's rules, as internal/ui/present/search.go keeps them: names match
// loosely, and the longer facts only when they contain the query.
import { LOCAL_HOST, type Session } from "../api/contracts.ts";

/** What a person calls the session by: its name, another host's and its review's ID. */
export function searchNames(session: Session): string[] {
  return [
    session.name,
    session.host === LOCAL_HOST ? "" : session.host,
    session.metadata.review?.id ?? "",
  ];
}

/** What is known about the session: its project, line, category, labels and review. */
export function searchFacts(session: Session): string[] {
  const { project, line, review } = session.metadata;

  return [
    ...labelFacts(session.labels),
    project ?? "",
    line ?? "",
    session.category ?? "",
    review?.title ?? "",
    review?.label ?? "",
  ];
}

export function labelFacts(
  labels: Readonly<Record<string, string>> | undefined,
): string[] {
  return Object.entries(labels ?? {}).map(([key, value]) => `${key}=${value}`);
}

export function factsMatch(query: string, facts: readonly string[]): boolean {
  const lower = query.trim().toLowerCase();

  return facts.some((fact) => fact.toLowerCase().includes(lower));
}

export function searchMatches(query: string, ...fields: string[]): boolean {
  const lower = query.trim().toLowerCase();

  return (
    lower === "" ||
    fields.some((field) => containsInOrder(field.toLowerCase(), lower))
  );
}

function containsInOrder(field: string, query: string): boolean {
  let from = 0;

  for (const char of query) {
    const index = field.indexOf(char, from);

    if (index === -1) {
      return false;
    }

    from = index + char.length;
  }

  return true;
}
