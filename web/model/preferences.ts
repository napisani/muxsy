import { Effect, Option, Schema } from "effect";

export const SortOrder = {
  recency: "recency",
  branch: "branch",
  review: "review",
} as const;

export type SortOrder = (typeof SortOrder)[keyof typeof SortOrder];

function preference<S extends Schema.Constraint>(schema: S) {
  return Schema.optional(schema).pipe(
    Schema.catchDecoding(() => Effect.succeed(Option.some(undefined))),
  );
}

const panel = preference(Schema.Literals(["text", "terminal"]));

export const uiConfigSchema = Schema.Struct({
  sort: preference(Schema.Literals(Object.values(SortOrder))),
  category: preference(Schema.String),
  view: panel,
  inbox_view: panel,
});

export function configuredPreferences(
  remembered: Readonly<Record<string, string>>,
  config: typeof uiConfigSchema.Type,
) {
  const settings = { ...remembered };

  // An inbox grouped before inbox_group was kept stays grouped by category.
  if (settings.inbox_group_by_category === "on") {
    settings.inbox_group ??= "category";
  }

  for (const [key, value] of Object.entries(config)) {
    if (value !== undefined) {
      settings[key] = value;
    }
  }

  return settings;
}
