import { TargetActions } from "../extensions/Mount.tsx";
import { useRegistry } from "../extensions/registry.ts";
import { viewHref, type SourceTarget } from "../app/route-fragment.ts";

export function SourceLinks({ source, className }: { source?: SourceTarget; className?: string }) {
  const { views } = useRegistry();

  if (!source) {
    return null;
  }

  return <>
    {[...views].map(([id, view]) => <a key={id} className={className} href={viewHref(id, source)}>{view.title}</a>)}
    <TargetActions target={source} />
  </>;
}
