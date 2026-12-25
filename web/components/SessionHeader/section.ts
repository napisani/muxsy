import type { ReactNode } from "react";

/** A view of a session, such as Changes or a plugin's, open in place of its chat. */
export type OpenSection = { id: string; view: ReactNode };
