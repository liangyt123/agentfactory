export const EDITOR_INTERACTION_TRANSITIONS = Object.freeze({
  idle: Object.freeze({ BEGIN_PAINT: "painting", SELECT_OBJECT: "selecting", BEGIN_SAVE: "saving", BEGIN_PREVIEW: "preview" }),
  painting: Object.freeze({ END_POINTER: "idle", CANCEL: "idle" }),
  selecting: Object.freeze({ END_POINTER: "idle", CANCEL: "idle" }),
  saving: Object.freeze({ SAVE_SUCCESS: "idle", SAVE_FAILURE: "idle" }),
  preview: Object.freeze({ EXIT_PREVIEW: "idle" })
});

export const EDITOR_FLOW_TRANSITIONS = Object.freeze({
  map: Object.freeze({ OPEN_COLLISION: "collision" }),
  collision: Object.freeze({ OPEN_MAP: "map" })
});

export const GAME_FLOW_TRANSITIONS = Object.freeze({
  title: Object.freeze({ START: "exploration" }),
  exploration: Object.freeze({ OPEN_DIALOG: "dialogue", START_COMBAT: "combat", PAUSE: "paused", DEFEAT: "dead", COMPLETE: "completed" }),
  combat: Object.freeze({ WIN: "exploration", FLEE: "exploration", DEFEAT: "exploration" }),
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

export function deriveEnemyLifecycle({ alive = true, dormant = false, windup = 0, recovery = 0, cooldown = 0, moving = false } = {}) {
  if (!alive) return "dead";
  if (dormant) return "dormant";
  if (windup > 0) return "windup";
  if (recovery > 0) return "recovery";
  if (cooldown > 0) return "cooldown";
  return moving ? "chasing" : "idle";
}

export function deriveCultivationLifecycle({ realm, maxRealm, xp, requiredXp, atRitualSite = false, resourcesAvailable = false } = {}) {
  if (![realm, maxRealm, xp, requiredXp].every(Number.isFinite) || realm < 0 || maxRealm < 0 || realm > maxRealm || xp < 0 || requiredXp < 0) {
    return "invalid";
  }
  if (realm === maxRealm) return "mastered";
  if (xp < requiredXp) return "cultivating";
  if (!resourcesAvailable) return "awaiting_materials";
  if (!atRitualSite) return "awaiting_ritual_site";
  return "ready_to_breakthrough";
}
