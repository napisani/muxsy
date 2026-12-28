import { parseArgs } from "node:util";

const { values } = parseArgs({
  args: Bun.argv.slice(2),
  options: { check: { type: "boolean" } },
});

const lock = await Bun.file(new URL("../bun.lock", import.meta.url)).text();
const { packages: entries } = Bun.JSONC.parse(lock);
const packages = {};

for (const [key, [locator, registry, , hash]] of Object.entries(entries)) {
  const names = key.match(/(?:@[a-z0-9._-]+\/)?[a-z0-9][a-z0-9._-]*/g);
  const match = /^(.+)@(\d+\.\d+\.\d+(?:[-+][a-zA-Z0-9.+-]+)?)$/.exec(locator);

  if (
    !names ||
    names.join("/") !== key ||
    !match ||
    match[1] !== names.at(-1) ||
    registry !== "" ||
    !/^sha512-[a-zA-Z0-9+/]{86}==$/.test(hash)
  ) {
    throw new Error(`Unsupported Bun lock entry: ${key}`);
  }

  const [, name, version] = match;
  const leaf = name.split("/").at(-1);
  packages[names.join("/node_modules/")] = {
    url: `https://registry.npmjs.org/${name}/-/${leaf}-${version}.tgz`,
    hash,
  };
}

const lockHash = Bun.CryptoHasher.hash("sha256", lock, "hex");
const expected = `${JSON.stringify({ lockHash, packages }, null, 2)}\n`;
const manifest = Bun.file(new URL("../nix-deps.json", import.meta.url));

if (values.check) {
  if (!(await manifest.exists()) || (await manifest.text()) !== expected) {
    throw new Error("Nix dependency manifest is stale; run bun run nix:deps.");
  }
} else {
  await Bun.write(manifest, expected);
}
