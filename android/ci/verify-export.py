"""Independent host-side checks of the bytes exported by the Android app."""
import array
import hashlib
import json
import math
import subprocess
import sys


def inspect(path):
    streams = json.loads(subprocess.check_output(
        ["ffprobe", "-v", "error", "-show_streams", "-of", "json", path]
    ))["streams"]
    if sorted(s["codec_type"] for s in streams) != ["audio", "video"]:
        raise ValueError("missing/extra tracks: " + path)
    by_type = {s["codec_type"]: s for s in streams}
    if (by_type["video"]["codec_name"], by_type["audio"]["codec_name"]) != ("h264", "aac"):
        raise ValueError("unexpected codecs: " + path)
    for s in streams:
        if abs(float(s["duration"]) - 3.0) > 0.12:
            raise ValueError("unexpected track duration: " + path)

    def decode(*args):
        return subprocess.check_output(["ffmpeg", "-v", "error", "-i", path, *args, "pipe:1"])

    pixels = decode("-map", "0:v:0", "-vsync", "0", "-f", "rawvideo", "-pix_fmt", "yuv420p")
    if len(pixels) != 45 * 320 * 240 * 3 // 2:
        raise ValueError("fixture does not contain 45 decoded 320x240 frames: " + path)
    audio = array.array("h", decode("-map", "0:a:0", "-ac", "1", "-ar", "44100", "-f", "s16le"))
    if sys.byteorder != "little":
        audio.byteswap()
    window = audio[44100:88200]
    if len(window) != 44100:
        raise ValueError("audio too short: " + path)
    rms = math.sqrt(sum(x*x for x in window) / len(window))
    crossings = sum(a <= 0 < b for a, b in zip(window, window[1:]))
    if rms < 300 or abs(crossings - 440) > 4:
        raise ValueError("expected an audible 440 Hz tone: " + path)
    return {"frames": 45, "frame_sha256": hashlib.sha256(pixels).hexdigest(),
            "sound_hz": crossings, "sound_rms": round(rms), "streams": {
                k: {"codec": s["codec_name"], "duration_s": float(s["duration"])}
                for k, s in by_type.items()}}


source, output = map(inspect, sys.argv[1:])
if source["frame_sha256"] != output["frame_sha256"]:
    raise ValueError("decoded picture differs from the source")
print(json.dumps({"source": source, "export": output}, indent=2))
