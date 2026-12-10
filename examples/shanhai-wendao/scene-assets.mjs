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
  return Object.freeze({
    manifest,
    objects,
    images,
    draw(ctx, id, x, y, scale = 1, state = "default") {
      const item = objects.get(id);
      const image = images.get(state === "opened" ? id + ":opened" : id);
      if (!item || !image) throw new Error("Unknown scene asset or state: " + id + "/" + state);
      const width = item.scale.x * scale, height = item.scale.y * scale;
      ctx.drawImage(image, x - item.anchor.x * scale, y - item.anchor.y * scale, width, height);
    },
    depthY(id, y, scale = 1) {\n      const item = objects.get(id);\n      if (!item) throw new Error("Unknown scene asset: " + id);\n      return y + (item.scale.y - item.anchor.y) * scale;\n    },\n    src(id, state = "default") {
      const item = objects.get(id);
      if (!item) return null;
      return state === "opened" ? item.opened_image || null : item.image;
    }
  });
}
