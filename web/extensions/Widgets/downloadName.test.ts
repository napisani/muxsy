import { expect, it } from "bun:test";
import { cleanDownloadName, describeSize } from "./downloadName.ts";

it("keeps a file's name and extension and drops what could mislead or escape", () => {
  expect(cleanDownloadName("table.csv")).toBe("table.csv");
  expect(cleanDownloadName("../../etc/passwd")).toBe("....etcpasswd");
  expect(cleanDownloadName("invoice\u202Efdp.exe")).toBe("invoicefdp.exe");
  expect(cleanDownloadName("a\u0000b\nc.txt")).toBe("abc.txt");
  expect(cleanDownloadName(" .. ")).toBe("download");
  expect(cleanDownloadName("")).toBe("download");
  expect(cleanDownloadName("x".repeat(300) + ".csv")).toHaveLength(200);
  expect(cleanDownloadName("x".repeat(300) + ".csv").endsWith(".csv")).toBe(
    true,
  );
});

it("describes a size in the unit a person expects", () => {
  expect(describeSize(12)).toBe("12 bytes");
  expect(describeSize(2048)).toBe("2 KB");
  expect(describeSize(3 * 1024 * 1024)).toBe("3.0 MB");
});
