import {
  Component,
  type ComponentType,
  type ReactElement,
  type ReactNode,
  use,
} from "react";
import type { SourceTarget } from "../app/route-fragment.ts";
import type {
  AnswerProps,
  CardProps,
  ComposerProps,
  FenceProps,
  HostParts,
  PageProps,
  Parts,
  Plugin,
  Replacement,
  RowProps,
  SelectionProps,
  ViewProps,
} from "./contracts.ts";
import { PluginReporter } from "./loader.ts";
import { useRegistry } from "./registry.ts";

type BoundaryProps = {
  children: ReactNode;
  plugin: string;
  surface: string;
  fallback?: ReactNode;
  contribution: ReactElement["type"];
  /** Told what the contribution threw while rendering. */
  report?: (error: string) => void;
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

  componentDidCatch(error: Error) {
    this.props.report?.(error.stack ?? error.message);
  }

  render() {
    return this.state.failed ? (
      (this.props.fallback ?? <span role="status">Extension unavailable.</span>)
    ) : (
      <span
        style={{ display: "contents" }}
        data-muxsy-plugin={this.props.plugin}
        data-surface={this.props.surface}
      >
        {this.props.children}
      </span>
    );
  }
}

function Replace<P extends object>({
  owner,
  surface = "replacement",
  Original,
  override: Override,
  model,
}: {
  owner?: string;
  surface?: keyof Parts | "replacement";
  Original: ComponentType<P>;
  override?: Replacement<P>;
  model: P;
}) {
  const report = use(PluginReporter);
  const original = <Original {...model} />;

  return Override && owner ? (
    <Boundary
      plugin={owner}
      surface={surface}
      report={(error) => report(owner, error)}
      contribution={Override}
      fallback={original}
    >
      <Override {...model} Original={Original} />
    </Boundary>
  ) : (
    original
  );
}

export function ViewMount({ id, model }: { id: string; model: ViewProps }) {
  const { views, replacements, plugins } = useRegistry();
  const report = use(PluginReporter);
  const view = views.get(id);

  const unavailable = (
    <p role="status">
      View unavailable. <a href={model.back}>Back</a>
    </p>
  );

  return view ? (
    <Boundary
      key={id}
      plugin={id}
      surface="view"
      contribution={view.render}
      fallback={unavailable}
      report={(error) => report(id, error)}
    >
      <Replace
        owner={plugins.find((plugin) => plugin.replaceView?.id === id)?.id}
        Original={view.render}
        override={replacements.get(id)}
        model={model}
      />
    </Boundary>
  ) : (
    unavailable
  );
}

export function HostPart<K extends keyof HostParts>({
  name,
  model,
  original,
}: {
  name: K;
  model: Parts[K];
  original: ComponentType<Parts[K]>;
}) {
  const { plugins, replace } = useRegistry();

  return (
    <Replace<Parts[K]>
      Original={original}
      surface={name}
      model={model}
      override={replace[name]}
      owner={plugins.find((p) => p.replace?.[name])?.id}
    />
  );
}

export function PartMount<K extends keyof Parts>({
  name,
  model,
}: {
  name: K;
  model: Parts[K];
}) {
  const { parts, replace, plugins } = useRegistry();
  const Original = parts[name];

  return Original ? (
    <Replace<Parts[K]>
      Original={Original}
      surface={name}
      owner={plugins.find((p) => p.replace?.[name])?.id}
      override={replace[name]}
      model={model}
    />
  ) : null;
}

export function SelectionActions(model: SelectionProps) {
  return (
    <Contributions
      surface="selection"
      get={(plugin) => plugin.selection}
      model={model}
    />
  );
}

export function TargetActions({ target }: { target: SourceTarget }) {
  return (
    <Contributions
      surface="action"
      get={(plugin) => plugin.action}
      model={{ target, at: target.fromAgent ? "agent" : "session" }}
    />
  );
}

export function AnswerActions(model: AnswerProps) {
  return (
    <Contributions
      surface="answer"
      get={(plugin) => plugin.answer}
      model={model}
    />
  );
}

export function FenceMount({
  language,
  code,
  fallback,
}: FenceProps & { fallback: ReactNode }) {
  const fence = useRegistry().fences.get(language);
  const report = use(PluginReporter);

  if (!fence) {
    return fallback;
  }

  const Render = fence.render;

  return (
    <Boundary
      contribution={Render}
      fallback={fallback}
      plugin={fence.plugin}
      surface="fence"
      report={(error) => report(fence.plugin, error)}
    >
      <Render language={language} code={code} />
    </Boundary>
  );
}

/** A tool call, drawn by the plugin that claimed the tool, or `fallback`. */
export function CardMount({
  fallback,
  ...model
}: CardProps & { fallback: ReactNode }) {
  const card = useRegistry().cards.get(model.tool);
  const report = use(PluginReporter);

  if (!card) {
    return fallback;
  }

  const Render = card.render;

  return (
    <Boundary
      contribution={Render}
      fallback={fallback}
      plugin={card.plugin}
      surface="card"
      report={(error) => report(card.plugin, error)}
    >
      <Render {...model} />
    </Boundary>
  );
}

/** A plugin's own page, outside any Session. */
export function PageMount({ id, model }: { id: string; model: PageProps }) {
  const page = useRegistry().plugins.find((plugin) => plugin.id === id)?.page;
  const report = use(PluginReporter);

  const unavailable = (
    <p role="status">
      Page unavailable. <a href={model.back}>Back</a>
    </p>
  );

  if (!page) {
    return unavailable;
  }

  const Render = page.render;

  return (
    <Boundary
      key={id}
      contribution={Render}
      fallback={unavailable}
      plugin={id}
      surface="page"
      report={(error) => report(id, error)}
    >
      <Render {...model} />
    </Boundary>
  );
}

function Contributions<P extends object>({
  get,
  surface,
  model,
}: {
  surface: string;
  get: (plugin: Plugin) => ComponentType<P> | undefined;
  model: P;
}) {
  const { plugins } = useRegistry();
  const report = use(PluginReporter);

  return plugins.map((plugin) => {
    const Render = get(plugin);

    return Render ? (
      <Boundary
        key={plugin.id}
        plugin={plugin.id}
        surface={surface}
        contribution={Render}
        fallback={null}
        report={(error) => report(plugin.id, error)}
      >
        <Render {...model} />
      </Boundary>
    ) : null;
  });
}

export function RowMarks(model: RowProps) {
  return (
    <Contributions surface="row" get={(plugin) => plugin.row} model={model} />
  );
}

export function RowActions(model: RowProps) {
  return (
    <Contributions
      surface="rowAction"
      get={(plugin) => plugin.rowAction}
      model={model}
    />
  );
}

export function HomeTiles() {
  return (
    <Contributions surface="tile" get={(plugin) => plugin.tile} model={{}} />
  );
}

export function ComposerSuggestions(model: ComposerProps) {
  return (
    <Contributions
      surface="suggestions"
      get={(plugin) => plugin.suggestions}
      model={model}
    />
  );
}

export function ComposerControls(model: ComposerProps) {
  const menu = useRegistry().plugins.some((plugin) => plugin.composerMenu);

  return (
    <>
      {menu ? (
        <details>
          <summary>Insert</summary>
          <Contributions
            surface="composerMenu"
            get={(plugin) => plugin.composerMenu}
            model={model}
          />
        </details>
      ) : null}
      <Contributions
        surface="composer"
        get={(plugin) => plugin.composer}
        model={model}
      />
    </>
  );
}
