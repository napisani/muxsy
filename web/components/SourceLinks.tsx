import { routeOf, sourceHref } from "../app/route.ts";

export function SourceLinks({ changes, className }: { changes?: string; className?: string }) {
  if (!changes) {
    return null;
  }

  return <>
    <a className={className} href={changes}>Changes</a>
    <a className={className} href={sourceHref("files", routeOf(changes))}>Files</a>
  </>;
}
