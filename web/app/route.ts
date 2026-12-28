// The page's place lives in the URL's fragment, so a reload, a bookmark or
// the back button opens the same tab and selection, and the daemon serves one
// page for every route.
import { useAtomValue } from "@effect/atom-react";
import { Effect, Stream } from "effect";
import { AsyncResult, Atom } from "effect/reactivity";

import { href, routeOf, type Route, type View } from "./route-fragment.ts";

export {
  href,
  routeOf,
  sourceHref,
  type SourceTarget,
  type Route,
  type View,
} from "./route-fragment.ts";

// close leaves what is open in place of opening it, so back does not return to it.
export function close(view: View): void {
  location.replace(href(view));
}

const route = Atom.make(
  Stream.unwrap(
    Effect.sync(() =>
      Stream.fromEventListener(window, "hashchange").pipe(
        Stream.map(() => routeOf(location.hash)),
        Stream.prepend([routeOf(location.hash)]),
      ),
    ),
  ),
);

/** Reads the same fragment for all views without installing a listener per view. */
export function useRoute(): Route {
  return AsyncResult.getOrElse(useAtomValue(route), () =>
    routeOf(location.hash),
  );
}
