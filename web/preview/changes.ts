import type { ChangedFile, SessionChanges } from "../api/contracts.ts";

const checkout: ChangedFile[] = [
  {
    path: "src/checkout/CheckoutForm.tsx", status: "modified",
    patch: `@@ -42,10 +42,12 @@ function CheckoutForm() {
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
`,
  },
  {
    path: "src/checkout/CheckoutForm.test.tsx", status: "modified",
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
    path: "docs/checkout/accessibility.md", status: "modified",
    patch: `@@ -15,2 +15,3 @@
 ## Address editor
 Close the editor with Escape.
+Focus returns to the checkout button if its original target is gone.
`,
  },
  {
    path: "config/checkout/keyboard.json", status: "untracked",
    patch: `@@ -0,0 +1,2 @@
+{ "restoreFocus": true,
+  "escapeClosesEditor": true }
`,
  },
  {
    path: "src/checkout/legacyFocus.ts", status: "deleted",
    patch: `@@ -1,3 +0,0 @@
-export function legacyFocus() {
-  document.querySelector(".checkout")?.focus();
-}
`,
  },
];

function fixtureContext(file: ChangedFile): ChangedFile {
  const hunk = /^@@ -(\d+),(\d+) \+\d+,(\d+) @@[^\n]*\n/.exec(file.patch);
  if (file.status !== "modified" || !hunk) {
    return file;
  }
  const comment = file.path.endsWith(".md") ? "<!-- Checkout notes -->" : "// Checkout example";
  const before = Number(hunk[1]) - 1;
  const after = 40;
  return {
    ...file,
    patch: `@@ -1,${before + Number(hunk[2]) + after} +1,${before + Number(hunk[3]) + after} @@\n`
      + ` ${comment}\n`.repeat(before) + file.patch.slice(hunk[0].length) + ` ${comment}\n`.repeat(after),
  };
}

export function previewChanges({ session, contains, path, full_context }: {
  session: string; contains?: string; path?: string; full_context?: boolean;
}): SessionChanges {
  const files = session === "s-checkout" ? checkout.filter((file) => !path || file.path === path) : [];
  if (full_context) {
    return { root: "/demo/storefront", files: files.map(fixtureContext), unsearched: 0, full_context };
  }
  if (!contains) {
    return { root: "/demo/storefront", files, unsearched: 0 };
  }
  const pattern = new RegExp(contains, /[A-Z]/.test(contains) ? "" : "i");
  return {
    root: "/demo/storefront",
    files: files.filter((file) => file.status !== "deleted" && pattern.test(file.patch.split("\n").filter((line) => line.startsWith("+") || line.startsWith(" ")).map((line) => line.slice(1)).join("\n"))),
    unsearched: 0,
  };
}
