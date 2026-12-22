export class ReplySlots<A> {
  #nextId = 1;
  #pending = new Map<number, A>();

  nextId(): number {
    return this.#nextId++;
  }

  wait(id: number, reply: A): void {
    this.#pending.set(id, reply);
  }

  take(id: number | null | undefined): A | undefined {
    if (id === null || id === undefined) {
      return undefined;
    }

    const reply = this.#pending.get(id);

    this.#pending.delete(id);

    return reply;
  }
}
