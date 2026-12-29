import type {
  ChangedFile,
  Comparison,
  SessionChanges,
} from "../api/contracts.ts";

const checkout: ChangedFile[] = [
  {
    path: "src/checkout/CheckoutForm.tsx",
    status: "modified",
    patch: `@@ -42,21 +42,23 @@ function CheckoutForm() {
   const checkout = useCheckout();
   const address = checkout.address;
   const savedFocus = useRef<HTMLElement | null>(null);
   const location = useLocation();
   const title = "Checkout";
   const editor = useAddressEditor();
   const restoreFocus = () => {
     const target = savedFocus.current;
-    target?.focus();
+    const fallback = document.querySelector<HTMLButtonElement>("[data-checkout-primary]");
+    const next = target?.isConnected ? target : fallback;
+    next?.focus({ preventScroll: true });
   };
   function closeEditor() {
     editor.close();
     restoreFocus();
   }
   return (
     <form>
       <h1>{title}</h1>
       <AddressEditor onClose={closeEditor} />
       <button data-checkout-primary>Checkout</button>
     </form>
   );
`,
  },
  {
    path: "src/checkout/CheckoutForm.test.tsx",
    status: "modified",
    patch: `@@ -69,2 +69,6 @@ describe("checkout keyboard behavior", () => {
   const user = userEvent.setup();
+  it("restores focus when the original button is gone", async () => {
+    const page = await openCheckout(user);
+    expect(page.primaryButton).toHaveFocus();
+  });
 });
`,
  },
  {
    path: "docs/checkout/accessibility.md",
    status: "modified",
    patch: `@@ -15,2 +15,3 @@
 ## Address editor
 Close the editor with Escape.
+Focus returns to the checkout button if its original target is gone.
`,
  },
  {
    path: "config/checkout/keyboard.json",
    status: "untracked",
    patch: `@@ -0,0 +1,2 @@
+{ "restoreFocus": true,
+  "escapeClosesEditor": true }
`,
  },
  {
    path: "src/checkout/legacyFocus.ts",
    status: "deleted",
    patch: `@@ -1,3 +0,0 @@
-export function legacyFocus() {
-  document.querySelector(".checkout")?.focus();
-}
`,
  },
];

export const previewFiles = new Map<string, string>();

for (const file of checkout) {
  if (file.status === "deleted") {
    continue;
  }

  const lines = fixtureContext(file)
    .patch.split("\n")
    .filter((line) => /^[ +]/.test(line));

  previewFiles.set(file.path, lines.map((line) => line.slice(1)).join("\n"));
}

previewFiles.set(
  "src/checkout/useCheckout.ts",
  "export function useCheckout() {\n  return useStore(CheckoutContext);\n}\n",
);

function fixtureContext(file: ChangedFile): ChangedFile {
  const hunk = /^@@ -(\d+),(\d+) \+\d+,(\d+) @@[^\n]*\n/.exec(file.patch);

  if (file.status !== "modified" || !hunk) {
    return file;
  }

  const comment = file.path.endsWith(".md")
    ? "<!-- Checkout notes -->"
    : "// Checkout example";

  const before = Number(hunk[1]) - 1;
  const after = 40;

  return {
    ...file,
    patch:
      `@@ -1,${before + Number(hunk[2]) + after} +1,${before + Number(hunk[3]) + after} @@\n` +
      ` ${comment}\n`.repeat(before) +
      file.patch.slice(hunk[0].length) +
      ` ${comment}\n`.repeat(after),
  };
}

export function previewChanges(
  {
    session,
    comparison,
    handle,
    path,
    full_context,
  }: {
    session: string;
    comparison?: Comparison;
    handle?: Comparison;
    path?: string;
    full_context?: boolean;
  },
  pattern: RegExp | undefined,
): SessionChanges {
  const mode = handle ?? comparison ?? "worktree";

  const published = {
    id: "17",
    label: "#17",
    noun: "pull request",
    repository: "demo/storefront",
    head_repository: "demo/storefront",
    base_line: "checkout-base",
    head_line: "checkout",
    base: "d1ef542a",
    head: "3c14ab49",
  };

  const review: SessionChanges["review"] = {
    handle: mode,
    key: mode,
    comparison: mode,
    before: "129a3c76",
    live: mode !== "published",
    published: mode === "worktree" ? undefined : published,
    after: mode === "published" ? published.head : undefined,
  };

  const files =
    session === "s-checkout"
      ? checkout.filter(
          (file) =>
            (!path || file.path === path) &&
            (review.live || file.status !== "untracked"),
        )
      : [];

  if (full_context) {
    return {
      review,
      root: "/demo/storefront",
      files: files.map(fixtureContext),
      unsearched: 0,
      full_context,
    };
  }

  if (!pattern) {
    return { review, root: "/demo/storefront", files, unsearched: 0 };
  }

  return {
    review,
    root: "/demo/storefront",
    files: files.filter(
      (file) =>
        file.status !== "deleted" &&
        pattern.test(
          file.patch
            .split("\n")
            .filter((line) => line.startsWith("+") || line.startsWith(" "))
            .map((line) => line.slice(1))
            .join("\n"),
        ),
    ),
    unsearched: 0,
  };
}
