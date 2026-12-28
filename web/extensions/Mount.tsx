import {
  Component,
  type ComponentType,
  type ReactElement,
  type ReactNode,
} from "react";
import type { SourceTarget } from "../app/route-fragment.ts";
import type {
  Parts,
  Replacement,
  SelectionProps,
  ViewProps,
} from "./contracts.ts";
import { useRegistry } from "./registry.ts";

type BoundaryProps = {
  children: ReactNode;
  fallback?: ReactNode;
  contribution: ReactElement["type"];
};

class Boundary extends Component<
  BoundaryProps,
  { failed: boolean; contribution: ReactElement["type"] }
> {
  state = { failed: false, contribution: this.props.contribution };

  static getDerivedStateFromProps(
    { contribution }: BoundaryProps,
    state: Boundary["state"],
  ) {
    return state.contribution === contribution
      ? null
      : { contribution, failed: false };
  }

  static getDerivedStateFromError() {
    return { failed: true };
  }

  render() {
    return this.state.failed
      ? (this.props.fallback ?? (
          <span role="status">Extension unavailable.</span>
        ))
      : this.props.children;
  }
}

function Replace<P extends object>({
  Original,
  override: Override,
  model,
}: {
  Original: ComponentType<P>;
  override?: Replacement<P>;
  model: P;
}) {
  const original = <Original {...model} />;

  return Override ? (
    <Boundary contribution={Override} fallback={original}>
      <Override {...model} Original={Original} />
    </Boundary>
  ) : (
    original
  );
}

export function ViewMount({ id, model }: { id: string; model: ViewProps }) {
  const { views, replacements } = useRegistry();
  const view = views.get(id);

  const unavailable = (
    <p role="status">
      View unavailable. <a href={model.back}>Back</a>
    </p>
  );

  return view ? (
    <Boundary key={id} contribution={view.render} fallback={unavailable}>
      <Replace
        Original={view.render}
        override={replacements.get(id)}
        model={model}
      />
    </Boundary>
  ) : (
    unavailable
  );
}

export function PartMount<K extends keyof Parts>({
  name,
  model,
}: {
  name: K;
  model: Parts[K];
}) {
  const { parts, replace } = useRegistry();
  const Original = parts[name];

  return Original ? (
    <Replace<Parts[K]>
      Original={Original}
      override={replace[name]}
      model={model}
    />
  ) : null;
}

export function SelectionActions(model: SelectionProps) {
  const { plugins } = useRegistry();

  return plugins.map(({ id, selection: Action }) =>
    Action ? (
      <Boundary key={id} contribution={Action}>
        <Action {...model} />
      </Boundary>
    ) : null,
  );
}

export function TargetActions({ target }: { target: SourceTarget }) {
  const { plugins } = useRegistry();

  return plugins.map(({ id, action: Action }) =>
    Action ? (
      <Boundary key={id} contribution={Action}>
        <Action target={target} at={target.fromAgent ? "agent" : "session"} />
      </Boundary>
    ) : null,
  );
}
