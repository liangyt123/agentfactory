export const GAME_FLOW_TRANSITIONS = Object.freeze({
  title: Object.freeze({ START: "exploration" }),
  exploration: Object.freeze({ OPEN_DIALOG: "dialogue", PAUSE: "paused", DEFEAT: "dead", COMPLETE: "completed" }),
  dialogue: Object.freeze({ CLOSE_DIALOG: "exploration" }),
  paused: Object.freeze({ RESUME: "exploration" }),
  dead: Object.freeze({ RESPAWN: "exploration" }),
  completed: Object.freeze({ RETURN_TO_TITLE: "title" })
});

export function transitionState(current, event, transitions, context) {
  const transition = transitions?.[current]?.[event];
  if (!transition) return { accepted: false, state: current, reason: "transition_not_allowed" };
  const target = typeof transition === "string" ? transition : transition.target;
  const guard = typeof transition === "string" ? null : transition.guard;
  if (guard && !guard(context)) return { accepted: false, state: current, reason: "guard_rejected" };
  return { accepted: true, state: target, reason: null };
}

export function normalizeMovementInput(dx, dy) {
  if (!Number.isFinite(dx) || !Number.isFinite(dy)) throw new TypeError("movement input must be finite");
  const length = Math.hypot(dx, dy);
  if (length === 0) return { dx: 0, dy: 0, moving: false, facing: null };
  const x = dx / length, y = dy / length;
  const sx = Math.sign(x), sy = Math.sign(y);
  const facing = sx && sy ? (sy < 0 ? "up" : "down") + "-" + (sx < 0 ? "left" : "right")
    : sx ? (sx < 0 ? "left" : "right") : (sy < 0 ? "up" : "down");
  return { dx: x, dy: y, moving: true, facing };
}

export function resolvePlayerMotionState({ alive = true, attacking = false, casting = false, displaced = false } = {}) {
  if (!alive) return "dead";
  if (attacking) return "attacking";
  if (casting) return "casting";
  return displaced ? "moving" : "idle";
}

export function shouldChaseEnemy({ alive = true, dormant = false, windingUp = false, distance, chaseRange = 235, minimumDistance = 30 } = {}) {
  if (!alive || dormant || windingUp || !Number.isFinite(distance)) return false;
  return distance < chaseRange && distance > minimumDistance;
}

export function isValidQuestLifecycle(state) {
  return ["locked", "available", "active", "ready", "completed"].includes(state);
}

export function deriveQuestLifecycle({ accepted, completed, objectivesComplete, unlocked = true }) {
  if (completed) return "completed";
  if (!unlocked) return "locked";
  if (!accepted) return "available";
  return objectivesComplete ? "ready" : "active";
}
