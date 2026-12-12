// Timestamps in the API belong to the controller. Advance its last observation
// with a monotonic clock so changing the browser's wall clock cannot move a plot.
export class ControllerClock {
  private anchor?: { unixMs: number; observedMs: number };

  observe(header: string | null, observedMs = performance.now()) {
    const unixMs = Number(header);
    if (!Number.isSafeInteger(unixMs) || unixMs <= 0) return;
    this.anchor = { unixMs, observedMs };
  }

  now(observedMs = performance.now()) {
    if (!this.anchor) return undefined;
    const { unixMs, observedMs: start } = this.anchor;
    return Math.floor((unixMs + observedMs - start) / 1000);
  }
}

export const controllerClock = new ControllerClock();
export function controllerNow() {
  return controllerClock.now();
}
