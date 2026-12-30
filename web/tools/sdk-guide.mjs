import ts from "typescript";

// Keep the declarations people write against, without inlining the implementation
// types of React, Effect or every schema in the protocol.
export function sdkGuide(entry) {
  const config = ts.readConfigFile("tsconfig.json", ts.sys.readFile);
  const { options } = ts.parseJsonConfigFileContent(config.config, ts.sys, ".");

  const program = ts.createProgram([entry], {
    ...options,
    noEmit: false,
    declaration: true,
    emitDeclarationOnly: true,
    module: ts.ModuleKind.System,
    outFile: "sdk.d.ts",
  });

  const checker = program.getTypeChecker();
  const sdk = program.getSourceFile(entry);
  const contracts = program.getSourceFile("extensions/contracts.ts");

  const declarations = ts.transpileDeclaration(contracts.text, {
    compilerOptions: options,
  }).outputText;

  const lines = [];

  for (const symbol of checker.getExportsOfModule(
    checker.getSymbolAtLocation(sdk),
  )) {
    const target =
      symbol.flags & ts.SymbolFlags.Alias
        ? checker.getAliasedSymbol(symbol)
        : symbol;

    const node = target.valueDeclaration ?? target.declarations?.[0];

    if (!node || node.getSourceFile() === contracts) {
      continue;
    }

    const name = symbol.getName();

    if (ts.isTypeAliasDeclaration(node)) {
      lines.push("export type " + name + " = " + node.type.getText() + ";");
      continue;
    }

    const type = checker.getTypeOfSymbolAtLocation(target, node);

    const signature = checker.typeToString(
      type,
      node,
      ts.TypeFormatFlags.UseAliasDefinedOutsideCurrentScope,
    );

    lines.push("export const " + name + ": " + signature + ";");
  }

  if (!declarations.includes("type Plugin =") || !lines.length) {
    throw new Error("Missing SDK declarations");
  }

  let types = "";

  const emitted = program.emit(undefined, (_, text) => {
    types = text;
  });

  if (emitted.emitSkipped || !types) {
    throw new Error("SDK declaration emit failed");
  }

  // System output keeps module boundaries. Namespace local imports so they
  // cannot shadow packages in the plugin author's project.
  const modules = new Set(
    Array.from(
      types.matchAll(/declare module "([^"]+)"/g),
      (match) => match[1],
    ),
  );

  types = types.replace(
    /(declare module |from |import\()"([^"]+)"/g,
    (whole, start, name) => {
      if (name === "extensions/sdk") {
        return start + '"@muxsy/sdk"';
      }

      if (name.endsWith(".module.css")) {
        return start + '"@muxsy/sdk/styles"';
      }

      return modules.has(name) ? start + '"@muxsy/sdk/' + name + '"' : whole;
    },
  );
  types +=
    '\ndeclare module "@muxsy/sdk/styles" { const styles: Record<string,string>; export default styles; }\n';

  const guide = [
    "# Plugin SDK declarations",
    "",
    "The contribution types and public exports of @muxsy/sdk in this build. Read plugins first for usage. This is a reference, not a standalone module: inferred types may be abbreviated and imports refer to the web source tree.",
    "",
    "## Contributions",
    "",
    "```ts",
    declarations,
    "```",
    "",
    "## Other exports",
    "",
    "```ts",
    ...lines.toSorted(),
    "```",
    "",
  ].join("\n");

  return { guide, types };
}
