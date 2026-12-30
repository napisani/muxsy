/**
 * A file name a widget asked for, made safe to show and to save under: no
 * path, control or direction-changing characters, and at most 200 characters.
 */
export function cleanDownloadName(name: string) {
  const cleaned = Array.from(name)
    .filter((character) => !unsafe(character.codePointAt(0) ?? 0))
    .join("")
    .trim()
    .slice(-200);

  return cleaned === "" || /^\.+$/.test(cleaned) ? "download" : cleaned;
}

/** Whether a character is a path separator, a control or a direction override. */
function unsafe(code: number) {
  return (
    code < 0x20 ||
    code === 0x2f ||
    code === 0x5c ||
    code === 0x7f ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2066 && code <= 0x2069)
  );
}

/** A file's size as a person reads it. */
export function describeSize(bytes: number) {
  if (bytes < 1024) {
    return `${bytes} bytes`;
  }

  return bytes < 1024 * 1024
    ? `${Math.round(bytes / 1024)} KB`
    : `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
