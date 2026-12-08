import { z } from "zod";

export const SortOrder = { recency: "recency", branch: "branch", prNumber: "pr-number" } as const;
export type SortOrder = (typeof SortOrder)[keyof typeof SortOrder];

const panel = z.enum(["text", "terminal"]).optional().catch(undefined);
export const uiConfigSchema = z.object({
  sort: z.enum(SortOrder).optional().catch(undefined),
  category: z.string().optional().catch(undefined),
  view: panel,
  inbox_view: panel,
});

export function configuredPreferences(remembered: Record<string, string>, config: z.output<typeof uiConfigSchema>) {
  const settings = { ...remembered };
  for (const [key, value] of Object.entries(config)) {
    if (value !== undefined) {
      settings[key] = value;
    }
  }
  return settings;
}
