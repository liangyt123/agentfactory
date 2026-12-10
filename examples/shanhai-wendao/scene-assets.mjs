const MANIFEST_URL = new URL("./assets/sprite-sheet-manifest.json", import.meta.url);

export async function loadSceneAssets() {
  const response = await fetch(MANIFEST_URL);
  if (!response.ok) throw new Error("Unable to load scene asset manifest: " + response.status);
  const manifest = await response.json();
  if (manifest.schema_version !== "agentfactory.sprite-sheet-manifest/v1" || !Array.isArray(manifest.objects)) {
    throw new Error("Unsupported scene asset manifest schema");
  }
  const objects = new Map();
  const images = new Map();
  for (const item of manifest.objects) {
    if (!item.id || !item.image || !item.anchor || !item.scale ||
        !Number.isFinite(item.anchor.x) || !Number.isFinite(item.anchor.y) ||
        !Number.isFinite(item.scale.x) || !Number.isFinite(item.scale.y) ||
        item.scale.x <= 0 || item.scale.y <= 0 || objects.has(item.id)) {
      throw new Error("Invalid or duplicate scene asset entry: " + (item.id || "<missing id>"));
    }
    const image = new Image();
    image.src = new URL("./assets/" + item.image, import.meta.url).href;
    await image.decode();
    objects.set(item.id, Object.freeze({...item}));
    images.set(item.id, image);
    if (item.opened_image) {
      const opened = new Image();
      opened.src = new URL("./assets/" + item.opened_image, import.meta.url).href;
      await opened.decode();
      images.set(item.id + ":opened", opened);
    }
  }
  for (const [id, sheetId, width, height, ax, ay] of [
    ["npc","xuanqing-npc",48,60,24,49], ["mist-fox","mist-fox",52,52,26,42],
    ["stone-wolf","stone-wolf",52,52,26,42]
  ]) {
    const sheet = manifest.sheets.find(item => item.id === sheetId);
    const image = new Image();
    image.src = new URL("./assets/" + sheet.image, import.meta.url).href;
    await image.decode();
    objects.set(id, {...sheet, sheet: true, scale: {x:width,y:height}, anchor: {x:ax,y:ay}});
    images.set(id,image);
  }
  const appearance = (id, policy) => {
    const item = objects.get(id);
    return { display_anchor: policy?.display_anchor ?? {x:item.anchor.x/item.scale.x,y:item.anchor.y/item.scale.y},
      shadow: policy?.shadow ?? item.shadow };
  };
  return Object.freeze({
    appearance,
    manifest,
    objects,
    images,
    draw(ctx, id, x, y, scale = 1, state = "default", policy, frame = 0) {
      const item = objects.get(id);
      const image = images.get(state === "opened" ? id + ":opened" : id);
      const { display_anchor: anchor, shadow } = appearance(id, policy);
      const width = item.scale.x * scale, height = item.scale.y * scale;
      if (shadow?.enabled) {
        ctx.save();
        ctx.globalAlpha = shadow.opacity;
        ctx.filter = shadow.blur ? "blur(" + shadow.blur * scale + "px)" : "none";
        ctx.fillStyle = "#10251f";
        ctx.beginPath();
        ctx.ellipse(x + shadow.offset.x * scale, y + shadow.offset.y * scale,
          width * shadow.scale.x / 2, height * shadow.scale.y / 2, 0, 0, Math.PI * 2);
        ctx.fill();
        ctx.restore();
      }
      const left = x - anchor.x * width, top = y - anchor.y * height;
      if (item.sheet) ctx.drawImage(image, (frame%4)*64, Math.floor(frame/4)*64, 64, 64, left, top, width, height);
      else ctx.drawImage(image, left, top, width, height);
    },
    depthY(id, y, scale = 1, policy) {
      return y + objects.get(id).scale.y * (1 - appearance(id, policy).display_anchor.y) * scale;
    },
    src(id, state = "default") {
      const item = objects.get(id);
      if (!item) return null;
      return state === "opened" ? item.opened_image || null : item.image;
    }
  });
}
