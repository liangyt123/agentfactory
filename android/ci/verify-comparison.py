"""Decode the actual device MP4; exercise the known fixture's clock and content."""
import hashlib
import json
import subprocess
import sys
from fractions import Fraction
from pathlib import Path


def check(condition, message):
    if not condition:
        raise ValueError(message)


def sha(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def probe(path, *args):
    return json.loads(subprocess.check_output(
        ["ffprobe", "-v", "error", *args, "-of", "json", path]
    ))


def decode(path, *args):
    return subprocess.check_output(
        ["ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", path, *args, "pipe:1"]
    )


def audio_track(path):
    result = probe(path, "-select_streams", "a:0", "-show_packets", "-show_streams",
                   "-show_data_hash", "sha256")
    stream, = result["streams"]
    check(stream["codec_name"] == "aac", "comparison narration is no longer AAC")
    packets = result["packets"]
    check(packets, f"comparison narration has no AAC packets: {path}")
    scale = Fraction(stream["time_base"])
    pcm = decode(path, "-map", "0:a:0", "-f", "s16le", "-acodec", "pcm_s16le")
    check(pcm, f"comparison narration decodes to empty PCM: {path}")
    return stream, [(p["data_hash"], Fraction(p["pts"]) * scale,
                     Fraction(p["dts"]) * scale, Fraction(p["duration"]) * scale) for p in packets], sha_bytes(pcm)


def sha_bytes(data):
    return hashlib.sha256(data).hexdigest()


def frame_maps(path, indexes):
    expression = "+".join(f"eq(n\\,{i})" for i in indexes)
    data = decode(path, "-map", "0:v:0", "-vf", "select=" + expression,
                  "-fps_mode", "passthrough", "-pix_fmt", "rgb24", "-f", "rawvideo")
    size = 720 * 1280 * 3
    check(len(data) == len(indexes) * size, "did not decode every requested frame witness")
    return {i: memoryview(data)[n * size:(n + 1) * size] for n, i in enumerate(indexes)}


def at(frame, x, y):
    pos = (y * 720 + x) * 3
    return tuple(frame[pos:pos + 3])


def distance(a, b):
    return sum(abs(i - j) for i, j in zip(a, b)) / len(a)


def points(frame, bounds):
    x1, y1, x2, y2 = bounds
    for y in range(y1, y2):
        for x in range(x1, x2):
            pixel = at(frame, x, y)
            if min(pixel) >= 91 and max(pixel) - min(pixel) < 65:
                yield x, y


def centroid(frame, bounds):
    p = list(points(frame, bounds))
    if not p:
        return 0, 0, 0
    return len(p), sum(x for x, _ in p) / len(p), sum(y for _, y in p) / len(p)


def assert_entry(early, steady, axis, message):
    check(early[0] >= 10 and steady[0] >= 65, message + " is not drawn")
    other = 1 if axis == 2 else 2
    check(early[axis] - steady[axis] >= 2.5 and abs(early[other] - steady[other]) <= 3,
          f"{message} moves on wrong axis, or was statically substituted: {early} -> {steady}")


def mean_patch_distance(a, b, bounds):
    x1, y1, x2, y2 = bounds
    vals = [distance(at(a, x, y), at(b, x, y))
            for y in range(y1, y2, 3) for x in range(x1, x2, 3)]
    return sum(vals) / len(vals)


def verify(source, video, plan_file, proof_file, device_file):
    plan = json.loads(Path(plan_file).read_text(encoding="utf-8"))
    proof = json.loads(Path(proof_file).read_text(encoding="utf-8"))
    device = json.loads(Path(device_file).read_text(encoding="utf-8"))
    check(proof["planner"] == "host-go" and proof["pattern"] == "same_object_two_conditions"
          and device["renderer"] == "android-media3" and device["video_encoder"]
          and proof["scope"] == device["scope"] == "owned-test-only",
          "fixture, rule or actual renderer proof is not bound")
    check(sha(source) == plan["source_sha256"] == proof["source_sha256"] == device["source_sha256"]
          and sha(plan_file) == proof["raster_sha256"] == device["raster_sha256"]
          and sha(video) == device["output_sha256"], "source, Go raster or actual MP4 has different bytes")
    check((plan["width"], plan["height"], plan["fps"], plan["frames"]) == (720, 1280, 30, 192),
          "unexpected independent fixture envelope")
    schedule = [(s["start_frame"], s["end_frame"], [l["text"] for l in s["layers"] if l["kind"] == "text"])
                for s in plan["scenes"]]
    check(schedule == [(0, 3, []), (3, 30, []), (30, 90, ["冷库"]), (90, 150, ["展厅"]), (150, 192, [])],
          "Go comparison compiler did not retain the independent cue oracle")

    stream, = probe(video, "-select_streams", "v:0", "-count_frames", "-show_streams")["streams"]
    rotations = [int(d["rotation"]) for d in stream.get("side_data_list", []) if "rotation" in d]
    check(len(rotations) <= 1, "ambiguous output display rotation")
    angle = (rotations[0] if rotations else 0) % 360
    coded = (stream["width"], stream["height"])
    device_angle = device["rotation_degrees"]
    check(coded == (device["coded_width"], device["coded_height"])
          and (angle == device_angle or angle == (360 - device_angle) % 360)
          and ((coded == (720, 1280) and angle == 0) or (coded == (1280, 720) and angle in (90, 270))),
          f"wrong coded/display geometry: {coded}, rotation={angle}, device rotation={device_angle}")
    check(stream["codec_name"] == "h264" and int(stream["nb_read_frames"]) == 192
          and Fraction(stream["avg_frame_rate"]) == 30,
          f"wrong codec, frame count or fps: {stream['codec_name']}, {stream['nb_read_frames']}, {stream['avg_frame_rate']}")
    pictures = probe(video, "-select_streams", "v:0", "-show_frames",
                     "-show_entries", "frame=best_effort_timestamp_time")["frames"]
    check(len(pictures) == 192 and all(abs(float(f["best_effort_timestamp_time"]) - i / 30) < 0.00005
                                      for i, f in enumerate(pictures)), "encoded frame timestamps differ from the plan")
    a, ap, pcm_a = audio_track(source)
    b, bp, pcm_b = audio_track(video)
    rate = int(a["sample_rate"])
    check(rate == 48000 and a["channels"] == 1, "unexpected source narration format")
    tick = Fraction(1, rate)
    step = 1024 * tick
    video_end = Fraction(plan["frames"], plan["fps"])
    # The fixture's ADTS encoder may flush one complete trailing access unit.
    # Require a continuous, zero-based source clock through the whole clip;
    # compare every actual packet below, including any trailing access unit.
    check(all(abs(p[1] - i * step) <= tick and abs(p[2] - p[1]) <= tick
              and abs(p[3] - step) <= tick for i, p in enumerate(ap)),
          "source AAC clock is not continuous from zero")
    source_end = ap[-1][1] + ap[-1][3]
    check(video_end - tick <= source_end <= video_end + step + tick,
          f"source AAC does not cover the {float(video_end):.6f}s timeline within one AAC packet: {float(source_end):.6f}s")
    check(device["audio_conversion"] == "transmuxed"
          and (a["sample_rate"], a["channels"]) == (b["sample_rate"], b["channels"]),
          "encoded narration format or transmux mode changed")
    check(len(ap) == len(bp), f"AAC packet count changed: {len(ap)} source, {len(bp)} output")
    for i, (x, y) in enumerate(zip(ap, bp)):
        check(x[0] == y[0], f"AAC payload changed at packet {i}")
        check(all(abs(x[k] - y[k]) <= tick for k in (1, 2, 3)),
              f"AAC clock changed at packet {i}: {x[1:]} -> {y[1:]}")
    check(pcm_a == pcm_b, "encoded narration decodes to different PCM")

    decoded = frame_maps(video, [10, 20, 28, 29, 30, 31, 36, 55, 89, 90, 91, 96, 116, 149, 150, 151])
    original = frame_maps(source, [150, 151])
    label = (430, 537, 635, 608)
    samples = {i: centroid(decoded[i], label) for i in (29, 30, 31, 36, 55, 89, 90, 91, 96, 116, 149)}
    check(all(samples[i][0] < 5 for i in (29, 30, 90)), "label appears before cue or old label persists")
    assert_entry(samples[31], samples[36], 1, "first label")
    assert_entry(samples[91], samples[96], 2, "second label")
    for i, end in ((36, 89), (96, 149)):
        check(samples[end][0] >= 65 and max(abs(samples[i][k] - samples[end][k]) for k in (1, 2)) <= 1.5,
              "label did not hold until the next semantic cue")
    check(mean_patch_distance(decoded[55], decoded[116], label) > 2,
          "different conditions did not draw perceptibly different labels")
    for n in (10, 36, 96, 149):
        check(distance(at(decoded[n], 360, 270), (160, 104, 42)) < 16
              and distance(at(decoded[n], 360, 302), (193, 143, 67)) < 16,
              "the same authored subject graphic did not persist in place")
    for n in (150, 151):
        check(mean_patch_distance(decoded[n], original[n], (255, 225, 540, 390)) < 25,
              "presenter did not return at the exact approved cut")
    check(len(list(points(decoded[20], (230, 1078, 490, 1134)))) > 100
          and len(list(points(decoded[28], (230, 1078, 490, 1134)))) < 5,
          "bottom subtitle lane is not aligned to its cue and following gap")

    return {"scope": "owned-comparison-device-proof", "pattern": proof["pattern"],
            "source_sha256": sha(source), "mp4_sha256": sha(video), "raster_sha256": sha(plan_file),
            "frames": 192, "fps": 30, "encoder": device["video_encoder"],
            "coded_size": coded, "display_size": [720, 1280], "rotation_degrees": device_angle,
            "aac_packets_unchanged": len(ap),
            "decoded_audio_sha256": pcm_a, "pixel_witnesses": list(decoded),
            "label_entry_and_hold_centroids": samples, "cue_schedule": schedule}


if __name__ == "__main__":
    print(json.dumps(verify(*sys.argv[1:]), indent=2, ensure_ascii=False))
