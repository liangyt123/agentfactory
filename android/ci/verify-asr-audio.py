"""Independently inspect decoded device PCM, not just the Activity success state."""
import json
import math
import struct
import sys
import wave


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
    return {"sample_rate_hz": 16000, "channels": 1, "duration_s": frames / 16000,
            "rms": round(rms, 2), "tone_amplitudes": magnitudes, "positive_zero_crossings": crossings}


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: verify-asr-audio.py mono.wav stereo-downmix.wav")
    print(json.dumps({"mono": verify(sys.argv[1], [440]),
                      "stereo_downmix": verify(sys.argv[2], [440, 880])}, indent=2))
