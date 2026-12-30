import { lstatSync } from "node:fs";
import { cp, readdir, rm } from "node:fs/promises";
import { basename, relative, resolve, sep } from "node:path";
import { parseArgs } from "node:util";
import { sdkGuide } from "./sdk-guide.mjs";

const { values } = parseArgs({
  args: Bun.argv.slice(2),
  options: {
    mode: { type: "string", default: "production" },
    outDir: { type: "string" },
  },
});

if (values.mode !== "production" && values.mode !== "unbundled") {
  throw new Error(`Unsupported page build mode: ${values.mode}`);
}

const unbundled = values.mode === "unbundled";
const embedded = resolve("../internal/webui/dist");

const defaultOutdir = unbundled
  ? resolve("../internal/webui/unbundled")
  : embedded;

const outdir = resolve(values.outDir ?? defaultOutdir);
const project = relative(outdir, process.cwd());

if (project.split(sep)[0] !== "..") {
  throw new Error("The page output directory cannot contain the web source");
}

const existing = lstatSync(outdir, { throwIfNoEntry: false });

if (existing && !existing.isDirectory()) {
  throw new Error(
    "The page output must be a directory, not a file or a symlink",
  );
}

if (existing && outdir !== defaultOutdir) {
  const contents = await readdir(outdir);

  if (contents.length && !contents.includes("sdk-exports.json")) {
    throw new Error(
      "Choose an empty output directory or a previous Muxsy page build",
    );
  }
}

const fontFiles = [...new Bun.Glob("*.woff2").scanSync("styles/fonts")];

const fonts = await Promise.all(
  fontFiles.map(async (name) => {
    const content = await Bun.file(`styles/fonts/${name}`).bytes();
    const hash = new Bun.CryptoHasher("sha256").update(content).digest("hex");
    const path = `assets/${basename(name, ".woff2")}-${hash}.woff2`;

    return { name, path, content };
  }),
);

const sdk = "extensions/sdk.ts";
const assetName = "assets/[name]-[hash].[ext]";

const result = await Bun.build({
  entrypoints: ["index.html", sdk],
  root: ".",
  target: "browser",
  splitting: true,
  minify: true,
  publicPath: "/",
  naming: { entry: assetName, chunk: assetName, asset: assetName },
  metafile: true,
  define: {
    "process.env.NODE_ENV": JSON.stringify("production"),
  },
  external: ["*.woff2"],
  plugins: [
    {
      name: "muxsy-page",
      setup(build) {
        // The daemon's font policy permits same-origin files, not data URLs.
        build.onLoad({ filter: /\/styles\/theme\.css$/ }, async ({ path }) => {
          let contents = await Bun.file(path).text();

          for (const font of fonts) {
            contents = contents.replaceAll(
              `./fonts/${font.name}`,
              `/${font.path}`,
            );
          }

          return { contents, loader: "css" };
        });

        if (unbundled) {
          build.onLoad({ filter: /\/plugins\/bundled\.ts$/ }, () => ({
            contents: "export default []",
            loader: "ts",
          }));
          build.onLoad(
            { filter: /\/plugins\/(files|changes|walkthrough)\// },
            ({ path }) => {
              throw new Error(
                `The unbundled client cannot import a source plugin: ${path}`,
              );
            },
          );
        }
      },
    },
  ],
});

for (const log of result.logs) {
  process.stderr.write(`${log}\n`);
}

// An explicit ESM entry exposes the bundler's resolved runtime exports.
const sdkEntry = Object.entries(result.metafile?.outputs ?? {}).find(
  ([path, output]) => path.endsWith(".js") && output.entryPoint === sdk,
);

const names = sdkEntry?.[1].exports.toSorted();

if (!names?.length) {
  throw new Error("The build does not contain the plugin SDK");
}

const { guide, types } = sdkGuide(sdk);

await rm(outdir, { recursive: true, force: true });

await cp("public", outdir, { recursive: true });

await Promise.all(
  result.outputs.map((output) =>
    Bun.write(
      resolve(
        outdir,
        output.path.endsWith(".html") ? "index.html" : output.path,
      ),
      output,
    ),
  ),
);

await Promise.all(
  fonts.map((font) => Bun.write(resolve(outdir, font.path), font.content)),
);

await Bun.write(resolve(outdir, "sdk-exports.json"), JSON.stringify(names));

await Bun.write(resolve(outdir, "sdk.md"), guide);

await Bun.write(resolve(outdir, "sdk.d.ts"), types);

if (outdir === embedded) {
  await Bun.write(resolve(outdir, ".gitkeep"), "");
}
