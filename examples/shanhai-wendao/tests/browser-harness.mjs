// Shared deterministic browser-test primitives.
// Every simulated interval is split into RAF-sized frames so game update
// clamps and requestAnimationFrame scheduling are exercised consistently.
export async function advanceSimulation(page, milliseconds, frameMs = 16) {
  if (!Number.isFinite(milliseconds) || milliseconds < 0 ||
      !Number.isFinite(frameMs) || frameMs <= 0 || frameMs > 50) {
    throw new TypeError("simulation duration must be non-negative and frame size must be in (0, 50]");
  }
  let remaining = milliseconds;
  while (remaining > 0) {
    const step = Math.min(frameMs, remaining);
    await page.clock.runFor(step);
    remaining -= step;
  }
}

export async function waitForSnapshot(page, readSnapshot, predicate, {
  timeoutMs = 5000,
  frameMs = 16,
  description = "game state condition"
} = {}) {
  const deadline = Date.now() + timeoutMs;
  let state = await readSnapshot();
  while (!predicate(state) && Date.now() < deadline) {
    await advanceSimulation(page, frameMs, frameMs);
    state = await readSnapshot();
  }
  if (!predicate(state)) {
    throw new Error("timed out waiting for " + description + "; last snapshot=" + JSON.stringify(state));
  }
  return state;
}

export async function readGameSave(page) {
  const key = await page.evaluate(() => window.__GAME_TEST__?.saveKey);
  if (!key) throw new Error("game test contract did not expose its save key");
  const save = await page.evaluate(storageKey => {
    const raw = localStorage.getItem(storageKey);
    return raw ? JSON.parse(raw) : null;
  }, key);
  if (!save) throw new Error("game save missing at storage key " + key);
  return { key, save };
}

export async function writeGameSave(page, key, save) {
  await page.evaluate(({ storageKey, data }) => {
    localStorage.setItem(storageKey, JSON.stringify(data));
  }, { storageKey: key, data: save });
}
