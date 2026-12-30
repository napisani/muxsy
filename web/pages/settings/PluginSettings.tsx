import { Schema } from "effect";
import type { Report } from "../../extensions/loader.ts";
import styles from "./SettingsPage.module.css";

const record = Schema.is(Schema.JsonObject);
const string = Schema.is(Schema.String);

function quote(value: string) {
  // Lua reads decimal byte escapes, not JSON's Unicode escapes.
  return (
    '"' +
    Array.from(value, (c) => {
      const code = c.charCodeAt(0);

      return code < 32 || c === '"' || c === "\\"
        ? "\\" + code.toString().padStart(3, "0")
        : c;
    }).join("") +
    '"'
  );
}

function literal(value: Schema.Json): string {
  if (string(value)) {
    return quote(value);
  }

  if (record(value)) {
    return (
      "{ " +
      Object.entries(value)
        .map(([key, item]) => "[" + quote(key) + "] = " + literal(item))
        .join(", ") +
      " }"
    );
  }

  if (Array.isArray(value)) {
    return value.length
      ? "{ " + value.map(literal).join(", ") + " }"
      : "empty_array()";
  }

  return value === null ? "nil" : String(value);
}

function settingsExample(
  id: string,
  settings: Schema.JsonObject,
  required: readonly Schema.Json[],
) {
  // Keep defaults implicit, just as they were when plugin.configure validated the table.
  const lines = Object.entries(settings).map(
    ([key, value]) => "    [" + quote(key) + "] = " + literal(value) + ",",
  );

  for (const key of required) {
    if (string(key) && !Object.hasOwn(settings, key)) {
      lines.push("    -- [" + quote(key) + "] required");
    }
  }

  return [
    "[" + quote(id) + "] = {",
    "  settings = {",
    ...lines,
    "  },",
    "},",
  ].join("\n");
}

export function PluginSettings({ plugin }: { plugin: Report }) {
  const backend = plugin.backend;
  const schema = backend?.settings_schema;
  const problem = backend?.needs || backend?.problem;

  if (!schema) {
    return problem ? <p role="status">{problem}</p> : null;
  }

  const settings = plugin.settings ?? {};
  const required = Array.isArray(schema.required) ? schema.required : [];
  const properties = record(schema.properties) ? schema.properties : {};
  const checked = !problem && backend.generation === plugin.active;

  return (
    <>
      {problem ? <p role="status">{problem}</p> : null}
      <details className={styles.schema}>
        <summary>Configure {plugin.id}</summary>
        {string(schema.description) ? <p>{schema.description}</p> : null}
        <dl>
          {Object.entries(properties).map(([key, field]) =>
            record(field) ? (
              <div key={key}>
                <dt>
                  <code>{key}</code>
                  {required.includes(key) ? " · required" : null}
                </dt>
                <dd>{string(field.description) ? field.description : null}</dd>
                <dd>
                  {Object.hasOwn(settings, key)
                    ? "Configured: " + JSON.stringify(settings[key])
                    : "Not set"}
                  {Object.hasOwn(field, "default")
                    ? " · Default: " + JSON.stringify(field.default)
                    : null}
                </dd>
              </div>
            ) : null,
          )}
        </dl>
        <p>
          {checked
            ? "The backend accepted these settings."
            : "Check these settings before use."}{" "}
          Merge the entry into <code>plugins</code> in <code>init.lua</code>.
          Keep your existing <code>secrets</code> and tool policy.
        </p>
        <pre>{settingsExample(plugin.id, settings, required)}</pre>
        <details>
          <summary>Full settings schema</summary>
          <pre>{JSON.stringify(schema, null, 2)}</pre>
        </details>
      </details>
    </>
  );
}
