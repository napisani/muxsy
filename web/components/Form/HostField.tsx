import { useId } from "react";
import { LOCAL_HOST, type SessionList } from "../../api/contracts.ts";
import { hostOffline } from "../../model/capabilities.ts";

export function HostField({
  list,
  hosts,
  host,
  select,
  busy,
  className,
  localLabel = LOCAL_HOST,
}: {
  list?: SessionList;
  hosts: string[];
  host: string;
  select: (host: string) => void;
  busy: boolean;
  className?: string;
  localLabel?: string;
}) {
  const id = useId();
  const offline = hostOffline(list, host);
  const options = hosts.includes(host) ? hosts : [host, ...hosts];

  return (
    <div className={className}>
      <label htmlFor={id}>Host</label>
      <select
        id={id}
        value={host}
        disabled={busy}
        aria-describedby={offline ? `${id}-problem` : undefined}
        onChange={(event) => select(event.target.value)}
      >
        {options.map((name) => (
          <option key={name} value={name}>
            {name === LOCAL_HOST ? localLabel : name}
            {hostOffline(list, name) ? " (offline)" : ""}
          </option>
        ))}
      </select>
      {offline ? (
        <p id={`${id}-problem`} role="status">
          {host} is offline. Reconnect it or choose another host.
        </p>
      ) : null}
    </div>
  );
}
