import React from "react";
import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { dom } from "./helpers/dom.ts";

Object.defineProperty(globalThis, "localStorage", { value: dom.window.localStorage, configurable: true });
const { act, cleanup, render, screen } = await import("@testing-library/react");
const sdk = await import("../src/extensions/sdk.ts");
const { setColorPreference } = await import("../src/theme/colorMode.ts");
const { themeTokens } = await import("../src/theme/themeTokens.ts");

afterEach(() => { cleanup(); act(() => setColorPreference("light")); });

test("an overlay page that paints for itself redraws in the new mode's colours on a switch", () => {
  const painted: unknown[] = [];
  function OverlayChart() {
    const mode = sdk.useColorMode();
    sdk.useEffect(() => {
      painted.push(sdk.chartOption({ color: ["var(--chart-1)"], series: [] }, mode).color);
    }, [mode]);
    return <output>{mode}</output>;
  }
  render(<OverlayChart />);
  assert.equal(screen.getByRole("status").textContent, "light");
  act(() => setColorPreference("dark"));
  assert.equal(screen.getByRole("status").textContent, "dark");
  assert.deepEqual(painted, [[themeTokens.light["chart-1"]], [themeTokens.dark["chart-1"]]]);
});
