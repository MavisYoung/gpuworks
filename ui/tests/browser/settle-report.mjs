// Keeps how long the pages of a walk took to come to rest. A page that was still
// busy when its wait ran out is looked at anyway, so its findings, and the lack
// of them, are less certain: say so in the log at once (a run that is cancelled
// writes no report) and in the report. It does not fail the run.
export function settleReport(limitMs, log = console.log) {
  const unsettled = [];
  let waits = 0, slowest = { ms: 0 };
  return {
    // build: "head" or "base"; state: the state the waits led to.
    add(build, place, state, taken) {
      for (const { ms, reason, requests } of taken) {
        waits++;
        if (!reason) { if (ms > slowest.ms) slowest = { ms, build, ...place, state }; continue; }
        const one = { build, ...place, state, ms, reason, requests };
        unsettled.push(one);
        log(`! unsettled ${describe(one)}`);
      }
    },
    result: () => ({ limitMs, waits, slowest, unsettled }),
    summary: () => `${waits} waits, ${unsettled.length} ran out after ${limitMs} ms; the slowest page to come to rest took ${slowest.ms} ms${slowest.state ? ` (${where(slowest)})` : ""}`,
  };
}

const where = ({ build, theme, locale, width, state }) => `${build} ${theme} ${locale} ${width} ${state}`;
export const describe = (one) => `${where(one)}: ${one.reason}${one.requests.length ? ` ${one.requests.join(", ")}` : ""}, ${one.ms} ms`;
