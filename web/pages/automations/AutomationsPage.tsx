import { useDeferredValue, useState } from "react";
import { close, href } from "../../app/route.ts";
import { ListFilter } from "../../components/ListFilter/ListFilter.tsx";
import { Split } from "../../components/Split/Split.tsx";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { useNow } from "../../hooks/useNow.ts";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import { AutomationDetail } from "./AutomationDetail/AutomationDetail.tsx";
import {
  hostGroups,
  lastText,
  matches,
  nextText,
  sourceLabel,
  stateLabel,
  trigger,
} from "./automations.ts";
import styles from "./AutomationsPage.module.css";
import { useAutomations } from "./useAutomations.ts";

// AutomationsPage is the picker's automations screen: every host's
// automations, where each stands, and the one open beside them.
export function AutomationsPage({ selected }: { selected?: string }) {
  const [listed, reload] = useAutomations();
  const now = useNow();
  const { self } = useDaemon();
  const wide = useMediaQuery(TABLET);
  const [query, setQuery] = useState("");
  const deferred = useDeferredValue(query);

  if (listed.state !== "ready") {
    return (
      <p className={styles.empty} role="status">
        {listed.state === "error"
          ? `Could not list the automations: ${listed.problem}`
          : "Reading the automations…"}
      </p>
    );
  }

  const rows = listed.automations.filter((automation) =>
    matches(automation, deferred, self),
  );

  const groups = hostGroups(rows, self);

  const asked = selected
    ? listed.automations.find((automation) => automation.address === selected)
    : undefined;

  const current = asked ?? (wide && !selected ? groups[0]?.rows[0] : undefined);
  const address = current?.address;
  let detail = null;

  if (current) {
    detail = (
      <AutomationDetail
        key={current.address}
        automation={current}
        now={now}
        onChanged={reload}
      />
    );
  } else if (selected || wide) {
    detail = (
      <p className={styles.empty}>
        {selected
          ? "That automation is gone."
          : "No automations yet. Add one with muxsy automation add, or in init.lua."}
      </p>
    );
  }

  const listing = (
    <>
      <FeedbackDetails
        automation={address}
        filtering={Boolean(deferred)}
        rows={rows.length}
      />
      <h1 className="visually-hidden">Automations</h1>
      <div className={styles.toolbar}>
        <ListFilter
          label="Search automations"
          placeholder="Search by name, host or trigger"
          query={query}
          onChange={setQuery}
        />
        <div className={styles.bar}>
          <p role="status">
            {rows.length} {rows.length === 1 ? "automation" : "automations"}
          </p>
          {rows.length > 0 ? <span>Source</span> : null}
        </div>
        {listed.warnings.length > 0 ? (
          <details className={styles.warning}>
            <summary>
              Could not ask{" "}
              {listed.warnings.length === 1
                ? "1 host"
                : `${listed.warnings.length} hosts`}
              ; their automations are missing
            </summary>
            {listed.warnings.map((warning) => (
              <p key={warning}>{warning}</p>
            ))}
          </details>
        ) : null}
      </div>
      {rows.length === 0 ? (
        <p className={styles.empty}>
          {deferred
            ? `No automation matches “${deferred}”.`
            : "No automations yet."}
        </p>
      ) : (
        groups.map(({ host, current: local, rows: jobs }) => (
          <section key={host}>
            <h2 className={styles.host}>
              {local ? <span>This host</span> : null}
              <strong>{host}</strong>
              <span>{jobs.length}</span>
            </h2>
            <ul className={styles.rows}>
              {jobs.map((automation) => (
                <li key={automation.address}>
                  <a
                    className={
                      automation.address === address && (wide || asked)
                        ? styles.selectedRow
                        : styles.row
                    }
                    href={href("automations", automation.address)}
                    aria-current={
                      automation.address === address ? "true" : undefined
                    }
                  >
                    <span className={styles.state}>
                      {stateLabel(automation)}
                    </span>
                    <span className={styles.name} title={automation.address}>
                      <span className="visually-hidden">{host}/</span>
                      {automation.name}
                    </span>
                    <span className={styles.source}>
                      <span className="visually-hidden">Source: </span>
                      {sourceLabel(automation.source)}
                    </span>
                    <span className={styles.age}>
                      {nextText(automation, now)}
                    </span>
                    <span className={styles.what}>
                      {[trigger(automation), lastText(automation.last_run, now)]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                  </a>
                </li>
              ))}
            </ul>
          </section>
        ))
      )}
    </>
  );

  return (
    <Split
      list={listing}
      listLabel="Automations list"
      detail={detail}
      label={address ?? "Automation"}
      compact={{ as: "sheet", onClose: () => close("automations") }}
    />
  );
}
