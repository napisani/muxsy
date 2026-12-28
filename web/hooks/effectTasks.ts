import { Effect, Exit, FiberSet, Scope } from "effect";
import { useEffect, useRef } from "react";

/** Runs work for one React effect and releases it before a replacement can publish. */
export function mountEffect(effect: Effect.Effect<void>) {
  const fiber = Effect.runFork(effect);

  return () => fiber.interruptUnsafe();
}

/** Runs user actions in a scope owned by the mounted view. */
export function useRunEffect() {
  const run = useRef<((effect: Effect.Effect<void>) => void) | undefined>(
    undefined,
  );

  useEffect(() => {
    const scope = Scope.makeUnsafe();

    run.current = Effect.runSync(
      Scope.provide(FiberSet.makeRuntime<never, void, never>(), scope),
    );

    return () => {
      run.current = undefined;
      Effect.runFork(Scope.close(scope, Exit.void));
    };
  }, []);

  return (effect: Effect.Effect<void>) => {
    run.current?.(effect);
  };
}
