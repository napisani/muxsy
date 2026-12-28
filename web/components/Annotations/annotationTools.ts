import { createContext, use } from "react";
import type { Anchor } from "./annotation.ts";

export type Editor = {
  anchor: Anchor;
  body?: string;
  id?: number;
  selectRange?: (body: string) => void;
};

export type Tools = {
  enabled: boolean;
  jump?: Anchor;
  clearJump: () => void;
  open: (editor: Editor, returnFocus?: HTMLElement | null) => void;
};

export const ToolsContext = createContext<Tools | null>(null);

export function useAnnotationTools() {
  return use(ToolsContext);
}
