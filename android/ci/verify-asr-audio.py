"""Independently inspect decoded device PCM, not just the Activity success state."""
import hashlib
import json
import math
import struct
import sys
import wave
from pathlib import Path


def verify(path, frequencies):
    with wave.open(path, "rb") as wav:
        if (wav.getnchannels(), wav.getframerate(), wav.getsampwidth(), wav.getcomptype()) != (1, 16000, 2, "NONE"):
            raise ValueError(f"{path}: not 16 kHz mono PCM16")
        frames = wav.getnframes()
        if not 45600 <= frames <= 50400:
            raise ValueError(f"{path}: wrong duration ({frames} frames)")
        samples = struct.unpack(f"<{frames}h", wav.readframes(frames))
    # Central second excludes AAC encoder priming and end padding.
    segment = samples[16000:32000]
    rms = math.sqrt(sum(x * x for x in segment) / len(segment))
    if not 1500 <= rms <= 4500:
        raise ValueError(f"{path}: wrong RMS: {rms}")
    magnitudes = {}
    for hz in frequencies:
        real = sum(x * math.cos(2 * math.pi * hz * i / 16000) for i, x in enumerate(segment))
        imag = sum(x * math.sin(2 * math.pi * hz * i / 16000) for i, x in enumerate(segment))
        amplitude = 2 * math.hypot(real, imag) / len(segment)
        if amplitude < 1000:
            raise ValueError(f"{path}: missing {hz} Hz tone, amplitude={amplitude}")
        magnitudes[str(hz)] = round(amplitude, 2)
    crossings = sum(a <= 0 < b for a, b in zip(segment, segment[1:]))
    if len(frequencies) == 1 and not 435 <= crossings <= 445:
        raise ValueError(f"{path}: wrong tone frequency: {crossings}")
    return {"sample_rate_hz": 16000, "channels": 1, "samples": frames, "duration_s": frames / 16000,
            "rms": round(rms, 2), "tone_amplitudes": magnitudes, "positive_zero_crossings": crossings}


def verify_job(source, receipt, output):
    record = json.loads(Path(receipt).read_text(encoding="utf-8"))
    proof = record["source_audio"]
    actual_source = hashlib.sha256(Path(source).read_bytes()).hexdigest()
    actual_wave = hashlib.sha256(Path(output).read_bytes()).hexdigest()
    decoded = verify(output, [440])
    if (record["stage"] != "source_pcm_verified"
            or record["status"] != "blocked_native_transcription_rendering"
            or "final_video" in record
            or record["source_sha256"] != actual_source
            or proof["source_sha256"] != actual_source
            or proof["sha256"] != actual_wave
            or proof["samples"] != decoded["samples"]
            or proof["sample_rate_hz"] != decoded["sample_rate_hz"]
            or proof["channels"] != decoded["channels"]
            or proof["bits_per_sample"] != 16):
        raise ValueError("saved per-job audio is not bound to the verified source and actual PCM")
    return {"job": record["job"], "source_sha256": actual_source,
            "pcm_sha256": actual_wave, "decoded": decoded}


if __name__ == "__main__":
    if len(sys.argv) == 5 and sys.argv[1] == "--job":
        print(json.dumps(verify_job(*sys.argv[2:]), indent=2))
        raise SystemExit(0)
    if len(sys.argv) != 3:
        raise SystemExit("usage: verify-asr-audio.py mono.wav stereo-downmix.wav")
    print(json.dumps({"mono": verify(sys.argv[1], [440]),
                      "stereo_downmix": verify(sys.argv[2], [440, 880])}, indent=2))
