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
  // Discover the persisted record from storage data, not from a production
  // test hook. This keeps the runtime test API strictly observational.
  const record = await page.evaluate(() => {
    const candidates = Object.keys(localStorage)
      .filter(key => key.startsWith("shanhai-wendao-save-"))
      .map(key => {
        try { return { key, save: JSON.parse(localStorage.getItem(key)) }; }
        catch { return null; }
      })
      .filter(entry => entry?.save && Number.isInteger(entry.save.version));
    candidates.sort((a, b) => b.save.version - a.save.version);
    return candidates[0] || null;
  });
  if (!record) throw new Error("no valid versioned game save found in localStorage");
  return record;
}

export async function writeGameSave(page, key, save) {
  await page.evaluate(({ storageKey, data }) => {
    localStorage.setItem(storageKey, JSON.stringify(data));
  }, { storageKey: key, data: save });
}
