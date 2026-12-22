export class SettingWrites<Token, Gate> {
  #keys = new Map<string, { gate: Gate; latest: Token }>();

  reserve(key: string, request: Token, gateForKey: () => Gate): Gate {
    const entry = this.#keys.get(key);
    const gate = entry === undefined ? gateForKey() : entry.gate;

    this.#keys.set(key, { gate, latest: request });

    return gate;
  }

  isLatest(key: string, request: Token): boolean {
    return this.#keys.get(key)?.latest === request;
  }
}
