import * as sdk from "./sdk.ts";
import * as react from "react";
import * as jsx from "react/jsx-runtime";
import * as effect from "effect";

Object.defineProperty(globalThis, "muxsySDK", {
  value: Object.freeze({ sdk, react, jsx, effect }),
});
