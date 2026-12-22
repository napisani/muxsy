// compareText orders two strings by their code units, as Go's < does.
export function compareText(a: string, b: string): number {
  return Number(a > b) - Number(a < b);
}
