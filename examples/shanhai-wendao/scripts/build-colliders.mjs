#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { fileURLToPath } from "node:url";
import { PNG } from "pngjs";

const VERSION = "1.0.0";

function assertFinitePoint(point, label) {
  if (!point || !Number.isFinite(point.x) || !Number.isFinite(point.y)) {
    throw new Error(label + " must contain finite x/y values");
  }
}

function pointKey(x, y) {
  return x + "," + y;
}

function signedArea(points) {
  let area = 0;
  for (let i = 0; i < points.length; i++) {
    const a = points[i], b = points[(i + 1) % points.length];
    area += a[0] * b[1] - b[0] * a[1];
  }
  return area / 2;
}

function perpendicularDistance(point, start, end) {
  const dx = end[0] - start[0], dy = end[1] - start[1];
  if (dx === 0 && dy === 0) return Math.hypot(point[0] - start[0], point[1] - start[1]);
  return Math.abs(dy * point[0] - dx * point[1] + end[0] * start[1] - end[1] * start[0]) / Math.hypot(dx, dy);
}

function simplifyOpen(points, tolerance) {
  if (points.length <= 2 || tolerance <= 0) return points.slice();
  let maxDistance = -1, index = -1;
  for (let i = 1; i < points.length - 1; i++) {
    const distance = perpendicularDistance(points[i], points[0], points[points.length - 1]);
    if (distance > maxDistance) { maxDistance = distance; index = i; }
  }
  if (maxDistance <= tolerance) return [points[0], points[points.length - 1]];
  const left = simplifyOpen(points.slice(0, index + 1), tolerance);
  const right = simplifyOpen(points.slice(index), tolerance);
  return left.slice(0, -1).concat(right);
}

export function simplifyRing(points, tolerance) {
  if (points.length <= 4 || tolerance <= 0) return points.map(p => p.slice());
  let farthest = 1, maxDistance = -1;
  for (let i = 1; i < points.length; i++) {
    const d = (points[i][0] - points[0][0]) ** 2 + (points[i][1] - points[0][1]) ** 2;
    if (d > maxDistance) { maxDistance = d; farthest = i; }
  }
  const firstArc = points.slice(0, farthest + 1);
  const secondArc = points.slice(farthest).concat([points[0]]);
  const a = simplifyOpen(firstArc, tolerance);
  const b = simplifyOpen(secondArc, tolerance);
  const result = a.slice(0, -1).concat(b.slice(0, -1));
  if (result.length < 3 || Math.abs(signedArea(result)) < 0.5) return points.map(p => p.slice());
  return result;
}

function traceMaskContours(mask, width, height, simplifyPx) {
  const edges = [];
  const occupied = (x, y) => x >= 0 && y >= 0 && x < width && y < height && mask[y * width + x] === 1;
  function add(x1, y1, x2, y2, direction) {
    edges.push({ from: pointKey(x1, y1), to: pointKey(x2, y2), a: [x1, y1], b: [x2, y2], direction, used: false });
  }
  for (let y = 0; y < height; y++) for (let x = 0; x < width; x++) {
    if (!occupied(x, y)) continue;
    if (!occupied(x, y - 1)) add(x, y, x + 1, y, 0);
    if (!occupied(x + 1, y)) add(x + 1, y, x + 1, y + 1, 1);
    if (!occupied(x, y + 1)) add(x + 1, y + 1, x, y + 1, 2);
    if (!occupied(x - 1, y)) add(x, y + 1, x, y, 3);
  }
  const outgoing = new Map();
  edges.forEach((edge, index) => {
    if (!outgoing.has(edge.from)) outgoing.set(edge.from, []);
    outgoing.get(edge.from).push(index);
  });
  const contours = [];
  const turnPriority = [1, 0, 3, 2]; // keep diagonally touching pixels as separate boundary loops
  for (let startIndex = 0; startIndex < edges.length; startIndex++) {
    if (edges[startIndex].used) continue;
    const start = edges[startIndex].from;
    const points = [];
    let currentIndex = startIndex, guard = 0, closed = false;
    while (guard++ <= edges.length + 1) {
      const edge = edges[currentIndex];
      if (edge.used) break;
      edge.used = true;
      points.push(edge.a);
      if (edge.to === start) { closed = true; break; }
      const candidates = (outgoing.get(edge.to) || []).filter(i => !edges[i].used);
      if (!candidates.length) break;
      let next = -1;
      for (const turn of turnPriority) {
        next = candidates.find(i => edges[i].direction === (edge.direction + turn) % 4) ?? -1;
        if (next >= 0) break;
      }
      if (next < 0) break;
      currentIndex = next;
    }
    if (!closed || points.length < 3) continue;
    const area = signedArea(points);
    const simplified = simplifyRing(points, simplifyPx);
    contours.push({
      role: area >= 0 ? "outer" : "hole",
      area_px2: Number(Math.abs(area).toFixed(3)),
      points,
      simplified_points: simplified
    });
  }
  return contours;
}

function connectedComponents(mask, width, height) {
  const visited = new Uint8Array(mask.length);
  const components = [];
  const queue = new Int32Array(mask.length);
  for (let start = 0; start < mask.length; start++) {
    if (!mask[start] || visited[start]) continue;
    let head = 0, tail = 0, minX = width, minY = height, maxX = -1, maxY = -1;
    queue[tail++] = start; visited[start] = 1;
    while (head < tail) {
      const index = queue[head++], x = index % width, y = Math.floor(index / width);
      minX = Math.min(minX, x); minY = Math.min(minY, y);
      maxX = Math.max(maxX, x); maxY = Math.max(maxY, y);
      const neighbors = [x > 0 ? index - 1 : -1, x + 1 < width ? index + 1 : -1, y > 0 ? index - width : -1, y + 1 < height ? index + width : -1];
      for (const next of neighbors) {
        if (next >= 0 && mask[next] && !visited[next]) { visited[next] = 1; queue[tail++] = next; }
      }
    }
    components.push({ area_px: tail, bounds: { x: minX, y: minY, width: maxX - minX + 1, height: maxY - minY + 1 }, pixels: Array.from(queue.subarray(0, tail)) });
  }
  return components;
}

function packMask(mask) {
  const bytes = Buffer.alloc(Math.ceil(mask.length / 8));
  for (let i = 0; i < mask.length; i++) if (mask[i]) bytes[i >> 3] |= 1 << (i & 7);
  return bytes.toString("base64");
}

function drawLine(png, a, b, color = [255, 40, 100, 255]) {
  let x0 = Math.round(a[0]), y0 = Math.round(a[1]), x1 = Math.round(b[0]), y1 = Math.round(b[1]);
  const dx = Math.abs(x1 - x0), sx = x0 < x1 ? 1 : -1;
  const dy = -Math.abs(y1 - y0), sy = y0 < y1 ? 1 : -1;
  let error = dx + dy;
  while (true) {
    if (x0 >= 0 && y0 >= 0 && x0 < png.width && y0 < png.height) {
      const offset = (y0 * png.width + x0) * 4;
      png.data[offset] = color[0]; png.data[offset + 1] = color[1]; png.data[offset + 2] = color[2]; png.data[offset + 3] = color[3];
    }
    if (x0 === x1 && y0 === y1) break;
    const twice = 2 * error;
    if (twice >= dy) { error += dy; x0 += sx; }
    if (twice <= dx) { error += dx; y0 += sy; }
  }
}

function validateAssetConfig(asset) {
  if (!asset || typeof asset.id !== "string" || !asset.id.trim()) throw new Error("each asset requires a stable id");
  if (typeof asset.image !== "string" || !asset.image) throw new Error(asset.id + ": image path is required");
  if (!["alpha", "color_key"].includes(asset.mask_source)) throw new Error(asset.id + ": mask_source must be explicitly alpha or color_key");
  if (!Number.isInteger(asset.alpha_threshold) || asset.alpha_threshold < 1 || asset.alpha_threshold > 255) throw new Error(asset.id + ": alpha_threshold must be an integer from 0 to 255");
  if (!Number.isInteger(asset.min_component_area_px) || asset.min_component_area_px < 0) throw new Error(asset.id + ": min_component_area_px must be an explicit non-negative integer");
  if (!Number.isFinite(asset.contour_simplify_px) || asset.contour_simplify_px < 0) throw new Error(asset.id + ": contour_simplify_px must be an explicit non-negative number");
  assertFinitePoint(asset.anchor, asset.id + ".anchor");
  assertFinitePoint(asset.offset, asset.id + ".offset");
  if (!["mask", "none"].includes(asset.collision_mode)) throw new Error(asset.id + ": collision_mode must be explicitly mask or none");
  if (asset.mask_source === "color_key") {
    if (!asset.color_key || ![asset.color_key.r, asset.color_key.g, asset.color_key.b, asset.color_key.tolerance].every(Number.isFinite)) {
      throw new Error(asset.id + ": color_key requires r/g/b/tolerance");
    }
  }
  if (asset.frame) {
    if (![asset.frame.x, asset.frame.y, asset.frame.width, asset.frame.height].every(Number.isInteger) || asset.frame.x < 0 || asset.frame.y < 0 || asset.frame.width <= 0 || asset.frame.height <= 0) {
      throw new Error(asset.id + ": frame must contain valid integer x/y/width/height");
    }
  }
}

export function buildAssetCollision(asset, imagePath) {
  validateAssetConfig(asset);
  const imageBytes = fs.readFileSync(imagePath);
  const source = PNG.sync.read(imageBytes);
  const maskImagePath = asset.mask_image ? path.resolve(path.dirname(imagePath), asset.mask_image) : imagePath;
  const maskImageBytes = asset.mask_image ? fs.readFileSync(maskImagePath) : imageBytes;
  const maskSource = PNG.sync.read(maskImageBytes);
  if (maskSource.width !== source.width || maskSource.height !== source.height) throw new Error(asset.id + ": mask_image dimensions must match the render image");
  const frame = asset.frame || { x: 0, y: 0, width: source.width, height: source.height };
  if (frame.x + frame.width > source.width || frame.y + frame.height > source.height) throw new Error(asset.id + ": frame exceeds source image bounds");
  const mask = new Uint8Array(frame.width * frame.height);
  if (asset.collision_mode === "mask") {
    for (let y = 0; y < frame.height; y++) for (let x = 0; x < frame.width; x++) {
      const sourceOffset = ((frame.y + y) * maskSource.width + frame.x + x) * 4;
      const red = maskSource.data[sourceOffset], green = maskSource.data[sourceOffset + 1], blue = maskSource.data[sourceOffset + 2], alpha = maskSource.data[sourceOffset + 3];
      let solid = alpha >= asset.alpha_threshold;
      if (solid && asset.mask_source === "color_key") {
        const key = asset.color_key;
        const distance = Math.hypot(red - key.r, green - key.g, blue - key.b);
        solid = distance > key.tolerance;
      }
      mask[y * frame.width + x] = solid ? 1 : 0;
    }
  }
  const components = connectedComponents(mask, frame.width, frame.height);
  const retained = components.filter(component => component.area_px >= asset.min_component_area_px);
  const filteredMask = new Uint8Array(mask.length);
  for (const component of retained) for (const index of component.pixels) filteredMask[index] = 1;
  const occupiedPixels = filteredMask.reduce((sum, value) => sum + value, 0);
  if (asset.collision_mode === "mask" && occupiedPixels === 0) throw new Error(asset.id + ": mask collision has no occupied pixels; use collision_mode none only when non-blocking is intentional");
  const contours = asset.collision_mode === "mask"
    ? traceMaskContours(filteredMask, frame.width, frame.height, asset.contour_simplify_px)
    : [];
  const debug = new PNG({ width: frame.width, height: frame.height });
  for (let y = 0; y < frame.height; y++) for (let x = 0; x < frame.width; x++) {
    const from = ((frame.y + y) * source.width + frame.x + x) * 4, to = (y * frame.width + x) * 4;
    debug.data[to] = source.data[from]; debug.data[to + 1] = source.data[from + 1];
    debug.data[to + 2] = source.data[from + 2]; debug.data[to + 3] = source.data[from + 3];
  }
  for (const contour of contours) {
    const points = contour.simplified_points;
    for (let i = 0; i < points.length; i++) drawLine(debug, points[i], points[(i + 1) % points.length], contour.role === "hole" ? [50, 210, 255, 255] : [255, 40, 100, 255]);
  }
  return {
    id: asset.id,
    image: asset.image,
    source_sha256: crypto.createHash("sha256").update(imageBytes).digest("hex"),
    mask_image: asset.mask_image || null,
    mask_source_sha256: crypto.createHash("sha256").update(maskImageBytes).digest("hex"),
    frame,
    width: frame.width,
    height: frame.height,
    anchor: { x: asset.anchor.x, y: asset.anchor.y },
    offset: { x: asset.offset.x, y: asset.offset.y },
    collision_mode: asset.collision_mode,
    mask_source: asset.mask_source,
    alpha_threshold: asset.alpha_threshold,
    min_component_area_px: asset.min_component_area_px,
    contour_simplify_px: asset.contour_simplify_px,
    occupied_pixels: occupiedPixels,
    components: retained.map(({ area_px, bounds }) => ({ area_px, bounds })),
    contours,
    mask_bits: packMask(filteredMask),
    debug_png: debug
  };
}

export function maskIntersectsCircle(mask, instance, circleX, circleY, radius) {
  if (!mask || mask.collision_mode !== "mask" || !instance || ![instance.x, instance.y, instance.scale, circleX, circleY, radius].every(Number.isFinite) || instance.scale <= 0 || radius < 0) return false;
  const anchor = mask.anchor || { x: 0, y: 0 }, offset = mask.offset || { x: 0, y: 0 };
  const scale = instance.scale;
  const originX = instance.x + offset.x - anchor.x * scale;
  const originY = instance.y + offset.y - anchor.y * scale;
  const minX = Math.max(0, Math.floor((circleX - radius - originX) / scale));
  const maxX = Math.min(mask.width - 1, Math.floor((circleX + radius - originX) / scale));
  const minY = Math.max(0, Math.floor((circleY - radius - originY) / scale));
  const maxY = Math.min(mask.height - 1, Math.floor((circleY + radius - originY) / scale));
  if (minX > maxX || minY > maxY) return false;
  const bytes = typeof atob === "function"
    ? Uint8Array.from(atob(mask.mask_bits), character => character.charCodeAt(0))
    : new Uint8Array(Buffer.from(mask.mask_bits, "base64"));
  for (let y = minY; y <= maxY; y++) for (let x = minX; x <= maxX; x++) {
    const index = y * mask.width + x;
    if ((bytes[index >> 3] & (1 << (index & 7))) === 0) continue;
    const left = originX + x * scale, top = originY + y * scale;
    const nearestX = Math.max(left, Math.min(circleX, left + scale));
    const nearestY = Math.max(top, Math.min(circleY, top + scale));
    const dx = circleX - nearestX, dy = circleY - nearestY;
    if (dx * dx + dy * dy < radius * radius - 1e-7 || (radius === 0 && dx === 0 && dy === 0)) return true;
  }
  return false;
}

function parseArgs(argv) {
  const args = { manifest: "assets/collision-manifest.json", output: null, debugDir: null };
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--manifest") args.manifest = argv[++i];
    else if (argv[i] === "--out") args.output = argv[++i];
    else if (argv[i] === "--debug-dir") args.debugDir = argv[++i];
    else throw new Error("unknown argument: " + argv[i]);
  }
  return args;
}

export function runCli(argv = process.argv.slice(2)) {
  const args = parseArgs(argv);
  const manifestPath = path.resolve(args.manifest);
  const manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
  if (manifest.schema_version !== 1 || !Array.isArray(manifest.assets) || !Array.isArray(manifest.instances)) {
    throw new Error("manifest requires schema_version: 1, assets: [], and instances: []");
  }
  const base = path.dirname(manifestPath);
  const outputPath = path.resolve(args.output || path.join(base, "collision-data.js"));
  const debugDir = path.resolve(args.debugDir || path.join(base, "collision-debug"));
  const assets = {};
  const debugFiles = [];
  for (const asset of manifest.assets) {
    if (assets[asset.id]) throw new Error("duplicate asset id: " + asset.id);
    const imagePath = path.resolve(base, asset.image);
    const result = buildAssetCollision(asset, imagePath);
    const { debug_png, ...serializable } = result;
    assets[result.id] = serializable;
    if (result.collision_mode === "mask") {
      fs.mkdirSync(debugDir, { recursive: true });
      const debugPath = path.join(debugDir, result.id + ".collision.png");
      fs.writeFileSync(debugPath, PNG.sync.write(debug_png));
      debugFiles.push(path.relative(base, debugPath).split(path.sep).join("/"));
    }
  }
  const ids = new Set(Object.keys(assets));
  const instanceIds = new Set();
  for (const instance of manifest.instances) {
    if (!instance || typeof instance.id !== "string" || instanceIds.has(instance.id)) throw new Error("instances require unique stable ids");
    instanceIds.add(instance.id);
    if (!ids.has(instance.asset_id)) throw new Error(instance.id + ": references missing asset " + instance.asset_id);
    if (![instance.x, instance.y, instance.scale].every(Number.isFinite) || instance.scale <= 0) throw new Error(instance.id + ": x/y/scale must be finite and scale must be positive");
  }
  const output = { schema_version: 1, generator_version: VERSION, assets, instances: manifest.instances };
  fs.mkdirSync(path.dirname(outputPath), { recursive: true });
  const source = "/* Generated by scripts/build-colliders.mjs. Do not edit by hand. */\n" +
    "globalThis.ShGameCollisionData = " + JSON.stringify(output) + ";\n";
  fs.writeFileSync(outputPath, source);
  process.stdout.write("Generated " + Object.keys(assets).length + " asset collider(s), " + manifest.instances.length + " placed instance(s).\n");
  process.stdout.write("Collision data: " + outputPath + "\n");
  if (debugFiles.length) process.stdout.write("Debug overlays: " + debugFiles.join(", ") + "\n");
  return output;
}

const invokedPath = process.argv[1] ? path.resolve(process.argv[1]) : "";
if (invokedPath === fileURLToPath(import.meta.url)) {
  try { runCli(); }
  catch (error) { process.stderr.write((error.stack || error.message) + "\n"); process.exitCode = 1; }
}
