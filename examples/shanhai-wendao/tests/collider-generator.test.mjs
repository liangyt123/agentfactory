import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { PNG } from "pngjs";
import { buildAssetCollision, maskIntersectsCircle, runCli } from "../scripts/build-colliders.mjs";

function fixture(t, width, height) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "sprite-collider-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const png = new PNG({ width, height });
  for (let i = 0; i < width * height; i++) {
    png.data[i * 4] = 80;
    png.data[i * 4 + 1] = 120;
    png.data[i * 4 + 2] = 90;
    png.data[i * 4 + 3] = 0;
  }
  const set = (x, y, alpha = 255, rgb = [80, 120, 90]) => {
    const i = (y * width + x) * 4;
    png.data[i] = rgb[0]; png.data[i + 1] = rgb[1]; png.data[i + 2] = rgb[2]; png.data[i + 3] = alpha;
  };
  const save = name => {
    const file = path.join(dir, name);
    fs.writeFileSync(file, PNG.sync.write(png));
    return file;
  };
  return { dir, png, set, save };
}

function config(image, extra = {}) {
  return {
    id: "fixture",
    image,
    mask_source: "alpha",
    alpha_threshold: 128,
    min_component_area_px: 0,
    contour_simplify_px: 0,
    anchor: { x: 0, y: 0 },
    offset: { x: 0, y: 0 },
    collision_mode: "mask",
    ...extra
  };
}

test("alpha mask preserves transparent margins and a concave silhouette", t => {
  const f = fixture(t, 12, 10);
  // A U-shaped silhouette, deliberately separated from the image edges.
  for (let y = 1; y <= 7; y++) {
    for (let x of [2, 3, 8, 9]) f.set(x, y);
  }
  for (let y = 6; y <= 7; y++) for (let x = 2; x <= 9; x++) f.set(x, y);
  const result = buildAssetCollision(config("u.png", { anchor: { x: 5, y: 7 } }), f.save("u.png"));
  assert.equal(result.width, 12);
  assert.equal(result.height, 10);
  assert.equal(result.anchor.x, 5);
  assert.equal(result.occupied_pixels, 36);
  assert.equal(result.components.length, 1);
  assert.ok(result.contours.some(ring => ring.role === "outer"));
  assert.equal(Buffer.from(result.mask_bits, "base64").length, Math.ceil(120 / 8));
  assert.equal(result.contours[0].points.some(([x, y]) => x === 0 || y === 0), false, "transparent image padding must not become solid");
});

test("separate islands and enclosed holes remain separate in the exact mask", t => {
  const f = fixture(t, 12, 10);
  for (let y = 1; y <= 7; y++) for (let x = 1; x <= 7; x++) {
    if (!(x >= 3 && x <= 5 && y >= 3 && y <= 5)) f.set(x, y);
  }
  f.set(10, 1); // disconnected island
  const result = buildAssetCollision(config("islands.png"), f.save("islands.png"));
  assert.equal(result.components.length, 2);
  assert.ok(result.contours.some(ring => ring.role === "hole"), "the inner contour must be retained");
  assert.ok(result.contours.filter(ring => ring.role === "outer").length >= 2, "each disconnected component needs an outer contour");
  const bytes = Buffer.from(result.mask_bits, "base64");
  const occupied = (x, y) => (bytes[(y * result.width + x) >> 3] & (1 << (((y * result.width + x) & 7)))) !== 0;
  assert.equal(occupied(2, 2), true);
  assert.equal(occupied(4, 4), false, "a transparent hole must remain empty");
  assert.equal(occupied(10, 1), true, "a detached component must not be discarded");
});

test("noise filtering is explicit and does not erase components by default", t => {
  const f = fixture(t, 8, 8);
  for (let y = 2; y <= 4; y++) for (let x = 2; x <= 4; x++) f.set(x, y);
  f.set(6, 6);
  const file = f.save("noise.png");
  const preserve = buildAssetCollision(config("noise.png"), file);
  const filtered = buildAssetCollision(config("noise.png", { min_component_area_px: 2 }), file);
  assert.equal(preserve.components.length, 2);
  assert.equal(filtered.components.length, 1);
  assert.equal(preserve.occupied_pixels - filtered.occupied_pixels, 1);
});

test("alpha threshold and sprite-sheet frame are applied without changing source coordinates", t => {
  const f = fixture(t, 10, 8);
  f.set(3, 2, 127);
  f.set(4, 2, 128);
  f.set(7, 6, 255);
  const result = buildAssetCollision(config("sheet.png", {
    frame: { x: 2, y: 1, width: 4, height: 3 },
    anchor: { x: 1, y: 1 }
  }), f.save("sheet.png"));
  assert.equal(result.width, 4);
  assert.equal(result.height, 3);
  assert.equal(result.occupied_pixels, 1);
  assert.equal(result.components.length, 1);
  assert.equal(result.components[0].bounds.x, 2);
  assert.equal(result.components[0].bounds.y, 1);
});

test("opaque images require an explicit color key; color key honors its own tolerance", t => {
  const f = fixture(t, 5, 5);
  for (let y = 0; y < 5; y++) for (let x = 0; x < 5; x++) f.set(x, y, 255, [0, 255, 0]);
  f.set(2, 2, 255, [180, 40, 30]);
  const file = f.save("keyed.png");
  assert.throws(() => buildAssetCollision(config("keyed.png", { mask_source: "color_key" }), file), /color_key requires/);
  const result = buildAssetCollision(config("keyed.png", {
    mask_source: "color_key",
    color_key: { r: 0, g: 255, b: 0, tolerance: 30 }
  }), file);
  assert.equal(result.occupied_pixels, 1);
});

test("pixel-mask collision preserves holes, offsets and anchor placement", () => {
  const bytes = Buffer.from([0b00001001]); // 2x2: top-left and bottom-right
  const mask = {
    width: 2, height: 2, mask_bits: bytes.toString("base64"),
    anchor: { x: 1, y: 1 }, offset: { x: 2, y: -1 }, collision_mode: "mask"
  };
  const instance = { x: 100, y: 100, scale: 1 };
  assert.equal(maskIntersectsCircle(mask, instance, 101.5, 98.5, 0.1), true);
  assert.equal(maskIntersectsCircle(mask, instance, 102.5, 98.5, 0.1), false);
  assert.equal(maskIntersectsCircle(mask, instance, 102.5, 99.5, 0.1), true);
  assert.equal(maskIntersectsCircle(mask, instance, 101.5, 99.5, 0.1), false);
  assert.equal(maskIntersectsCircle({ ...mask, collision_mode: "none" }, instance, 100.5, 100.5, 1), false);
});

test("manifest refuses implicit per-asset tuning and emits a deterministic browser module", t => {
  const f = fixture(t, 4, 4);
  f.set(1, 1);
  const image = f.save("one.png");
  const manifest = {
    schema_version: 1,
    assets: [config("one.png")],
    instances: [{ id: "tree-01", asset_id: "fixture", x: 50, y: 60, scale: 1 }]
  };
  const manifestPath = path.join(f.dir, "collision-manifest.json");
  fs.writeFileSync(manifestPath, JSON.stringify(manifest));
  const outputPath = path.join(f.dir, "collision-data.js");
  const debugDir = path.join(f.dir, "debug");
  const result = runCli(["--manifest", manifestPath, "--out", outputPath, "--debug-dir", debugDir]);
  assert.equal(Object.keys(result.assets).length, 1);
  assert.ok(fs.existsSync(outputPath));
  assert.ok(fs.existsSync(path.join(debugDir, "fixture.collision.png")));
  const source = fs.readFileSync(outputPath, "utf8");
  assert.match(source, /ShGameCollisionData/);
  assert.equal(source, fs.readFileSync(outputPath, "utf8"), "generation must be deterministic");
  const missingTune = { ...config("one.png") };
  delete missingTune.anchor;
  assert.throws(() => buildAssetCollision(missingTune, image), /anchor must contain/);
});

test("no-collision policy is explicit and does not generate occupied pixels", t => {
  const f = fixture(t, 3, 3);
  for (let y = 0; y < 3; y++) for (let x = 0; x < 3; x++) f.set(x, y);
  const result = buildAssetCollision(config("nonblocking.png", { collision_mode: "none" }), f.save("nonblocking.png"));
  assert.equal(result.occupied_pixels, 0);
  assert.equal(result.contours.length, 0);
});

test("manual collision matte can exclude a visual shadow without editing the render sprite",t=>{
  const render=fixture(t,8,8);
  render.set(3,2,255);
  render.set(3,3,255); // opaque visual shadow: alpha threshold alone must not remove it
  render.set(4,3,255);
  const matte=fixture(t,8,8);
  matte.set(3,2,255); // collision body only; no shadow pixels
  const renderPath=render.save("render.png");
  const mattePath=path.join(render.dir,"collision-matte.png");
  fs.writeFileSync(mattePath,PNG.sync.write(matte.png));
  const withoutMatte=buildAssetCollision(config("render.png"),renderPath);
  assert.equal(withoutMatte.occupied_pixels,3,"the render silhouette includes the shadow pixels");
  const result=buildAssetCollision(config("render.png",{mask_image:"collision-matte.png"}),renderPath);
  assert.equal(result.occupied_pixels,1,"the separate matte must exclude visual-only shadow pixels");
  assert.notEqual(result.source_sha256,result.mask_source_sha256);
  assert.equal(result.mask_image,"collision-matte.png");
});
