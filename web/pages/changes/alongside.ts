/** Whether the agent's reply shows beside Changes and Files; one choice holds across both. */
export type SessionAlongside = { on: boolean; toggle: () => void };

/** The agent to show beside the page: only on a desktop-wide screen, once the person asked for it. */
export function alongsideAgent(shown: SessionAlongside, wide: boolean, agent?: string): string | undefined {
  return wide && shown.on ? agent : undefined;
}
