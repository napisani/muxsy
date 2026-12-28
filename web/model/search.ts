export function searchMatches(query: string, ...fields: string[]): boolean {
  const lower = query.trim().toLowerCase();

  return (
    lower === "" ||
    fields.some((field) => containsInOrder(field.toLowerCase(), lower))
  );
}

function containsInOrder(field: string, query: string): boolean {
  let from = 0;

  for (const char of query) {
    const index = field.indexOf(char, from);

    if (index === -1) {
      return false;
    }

    from = index + char.length;
  }

  return true;
}
