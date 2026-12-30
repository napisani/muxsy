import { Effect } from "effect";
import { useEffect, useState, type FormEvent } from "react";
import { inNativeApp, tellNativeApp } from "../../app/native.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import styles from "./PairPage.module.css";

export function PairPage() {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const [code, setCode] = useState("");
  const [pairing, setPairing] = useState(false);

  const problem =
    connection.state === "unpaired" ? connection.problem : undefined;

  // The app can pair with its own computer, so it is not asked for a code.
  const neverPaired = connection.state === "unpaired" && !problem;

  useEffect(() => {
    if (neverPaired) {
      tellNativeApp({ type: "home", reason: "unpaired" });
    }
  }, [neverPaired]);

  const run = useRunEffect();

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPairing(true);
    run(
      store
        .pairWith(code)
        .pipe(Effect.ensuring(Effect.sync(() => setPairing(false)))),
    );
  }

  return (
    <main className={styles.page}>
      <h1 className={styles.word} translate="no">
        muxsy
      </h1>
      <p className={styles.lead}>
        Pair this browser with the daemon to see your sessions and agents.
      </p>
      <p className={styles.how}>
        On the host, run <code>muxsy web</code> and open the link it prints, or
        enter its code here.
      </p>
      <form className={styles.form} onSubmit={submit}>
        <label className={styles.label} htmlFor="pair-code">
          Pairing code
        </label>
        <input
          id="pair-code"
          className={styles.input}
          name="code"
          autoComplete="one-time-code"
          autoCapitalize="none"
          spellCheck={false}
          required
          value={code}
          onChange={(event) => setCode(event.currentTarget.value)}
          aria-describedby={problem ? "pair-problem" : undefined}
        />
        {problem ? (
          <p id="pair-problem" className={styles.problem} role="alert">
            {problem}
          </p>
        ) : null}
        <button
          className={styles.button}
          type="submit"
          disabled={pairing || code.trim() === ""}
        >
          {pairing ? "Pairing…" : "Pair this browser"}
        </button>
        {inNativeApp() ? (
          <button
            className={styles.other}
            type="button"
            onClick={() => tellNativeApp({ type: "home", reason: "revoked" })}
          >
            Choose a host
          </button>
        ) : null}
      </form>
    </main>
  );
}
