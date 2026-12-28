import { parseScreen } from "../model/screen.ts";

type Encoding = "semicolon" | "compact" | "with-space";

type Channel = "foreground" | "background";

let encoding: Encoding = "semicolon";
let channel: Channel = "foreground";
let bold = false;

export function format(form: Encoding, target: Channel, emphasize: boolean) {
  encoding = form;
  channel = target;
  bold = emphasize;
}

function sequence(): string {
  const property = channel === "foreground" ? "38" : "48";

  const params: Record<Encoding, string> = {
    semicolon: ";2;240;64;32",
    compact: ":2:240:64:32",
    "with-space": ":2::240:64:32",
  };

  return `\u001b[${bold ? "1;" : ""}${property}${params[encoding]}mX\u001b[0mY`;
}

export function colorsKeepTheirChannelsAndOtherAttributes(): boolean {
  const result = parseScreen(sequence())[0];
  const styled = result?.[0];
  const reset = result?.[1];
  const rgb = "rgb(240, 64, 32)";

  return (
    styled?.text === "X" &&
    (channel === "foreground"
      ? styled.style.fg === rgb
      : styled.style.bg === rgb) &&
    Boolean(styled.style.bold) === bold &&
    reset?.text === "Y" &&
    Object.keys(reset.style).length === 0
  );
}
