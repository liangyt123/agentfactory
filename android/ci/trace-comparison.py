"""Read-only clock diagnostics; never an acceptance substitute."""
import hashlib
import json
import re
import subprocess
import sys
from fractions import Fraction
from pathlib import Path


def probe_media(path, ignore_edits):
    option = ["-ignore_editlist", "1"] if ignore_edits else []
    probe = subprocess.run(
        ["ffprobe", "-v", "trace", *option, "-i", path, "-select_streams", "v:0",
         "-show_packets", "-show_streams", "-show_entries",
         "stream=codec_name,time_base,start_pts,duration_ts:packet=pts,dts,duration",
         "-of", "json"],
        check=True, text=True, capture_output=True,
    )
    return json.loads(probe.stdout), [
        line for line in probe.stderr.splitlines()
        if "'elst'" in line or "edit_count" in line or " edit list " in line
    ]


def clock_summary(doc):
    stream, = doc["streams"]
    scale = Fraction(stream["time_base"]) * 1_000_000
    packet_clock = [
        tuple(round(int(p[key]) * scale) if key in p else None for key in ("pts", "dts", "duration"))
        for p in doc["packets"]
    ]
    return {
        "packets": len(packet_clock),
        "first_video_pts_us": packet_clock[0][0],
        "last_video_pts_us": packet_clock[-1][0],
        "duration_us": round(int(stream["duration_ts"]) * scale) if "duration_ts" in stream else None,
    }, packet_clock


def source_report(source, results):
    applied, atom_log = probe_media(source, False)
    ignored, _ = probe_media(source, True)
    before, before_pts = clock_summary(applied)
    after, after_pts = clock_summary(ignored)
    results = Path(results)
    for label, doc in (("applied", applied), ("ignored", ignored)):
        (results / f"comparison-input-edits-{label}.json").write_text(json.dumps(doc, indent=2) + "\n", encoding="utf-8")
    (results / "comparison-input-edit-atoms.txt").write_text("\n".join(atom_log) + "\n", encoding="utf-8")
    return {
        "source_sha256": hashlib.sha256(Path(source).read_bytes()).hexdigest(),
        "edits_applied": before,
        "edits_ignored": after,
        "same_packet_clock_in_microseconds": before_pts == after_pts,
        "edit_atom_trace_lines": len(atom_log),
    }


def event_window(events, name, included=None):
    if not isinstance(events, dict) or not isinstance(events.get(name), dict):
        return {"available": False}
    event = events[name]

    def pts_window(key):
        timestamps = []
        for item in event.get(key, []):
            match = re.fullmatch(r"(-?\d+)us@\d+ms(?:\((.*)\))?", item)
            if match and (included is None or included(match[2] or "")):
                timestamps.append(int(match[1]))
        return list(dict.fromkeys(timestamps))

    return {
        "recorded_events_including_duplicates_or_eos": event["count"],
        "first_window_distinct_pts_us": pts_window("first"),
        "last_window_distinct_pts_us": pts_window("last"),
    }


def trace_report(device, source):
    dev = json.loads(Path(device).read_text(encoding="utf-8"))
    original = json.loads(Path(source).read_text(encoding="utf-8"))
    if dev["scope"] != "owned-test-only" or dev["source_sha256"] != original["source_sha256"]:
        raise ValueError("device trace does not belong to the same owned input")
    trace = dev["media3"]
    video = lambda tag: tag.casefold() == "video"
    return {
        "source_sha256": dev["source_sha256"], "raster_sha256": dev["raster_sha256"],
        "windows": "Media3 stores up to ten first and ten last events, not the middle; deduplication is within each displayed window only",
        "video_decoder_data_inputs": event_window(trace.get("VideoDecoder"), "AcceptedInput", lambda tag: tag != "bytes=0"),
        "video_decoder_releases_to_surface": event_window(trace.get("VideoDecoder"), "ProducedOutput"),
        "gl_frames_rendered_to_output_surface": event_window(trace.get("VideoFrameProcessor"), "RenderedToOutputSurface"),
        "video_encoder_outputs": event_window(trace.get("VideoEncoder"), "ProducedOutput"),
        "mux_accepted_both_tracks_with_only_video_in_windows": event_window(trace.get("Muxer"), "AcceptedInput", video),
        "mux_end_both_tracks_with_only_video_in_windows": event_window(trace.get("Muxer"), "InputEnded", video),
    }


if __name__ == "__main__":
    operation, first, second = sys.argv[1:]
    if operation == "source":
        data = source_report(first, second)
    elif operation == "report":
        data = trace_report(first, second)
    else:
        raise SystemExit("expected source or report")
    print(json.dumps(data, indent=2))
