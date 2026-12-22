import { href, routeOf, sourceHref } from "../app/route-fragment.ts";

type Address = "s1" | "peer/s1";

let address: Address = "s1";
let hasWindow = false;
let hasAgent = false;
let hasComparison = false;
let hasPath = false;

export function visit(
  selected: Address,
  window: boolean,
  agent: boolean,
  compared: boolean,
  source: boolean,
) {
  address = selected;
  hasWindow = window;
  hasAgent = agent;
  hasComparison = compared;
  hasPath = source;
}

export function positionalFieldsSurviveMissingEarlierFields(): boolean {
  const detail = hasWindow ? "%12" : undefined;
  const agent = hasAgent ? "peer/a1" : undefined;
  const route = routeOf(href("changes", address, detail, agent));

  return route.selected === address && route.window === detail &&
    route.fromAgent === agent;
}

export function sourceHrefEncodesEachPositionSeparately(): boolean {
  const window = hasWindow ? "%12" : undefined;
  const fromAgent = hasAgent ? "peer/a1" : undefined;
  const comparison = hasComparison ? "base/head" : undefined;
  const path = hasPath ? "src/a b.ts" : undefined;

  const route = routeOf(
    sourceHref(
      "files",
      { view: "changes", selected: address, window, fromAgent, comparison },
      path,
      7,
    ),
  );

  return route.selected === address && route.window === window &&
    route.fromAgent === fromAgent &&
    route.comparison === comparison && route.path === path &&
    route.line === (hasPath ? 7 : undefined);
}
