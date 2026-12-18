"""Compare the built ELF, packaged APK code and unprivileged device execution receipt."""
import hashlib
import json
from pathlib import Path
import struct
import sys
import zipfile


apk, build = map(Path, sys.argv[1:3])
expected = {"x86_64": 62, "arm64-v8a": 183}
result = {}
with zipfile.ZipFile(apk) as z:
    for abi, machine in expected.items():
        name = f"lib/{abi}/libagentfactory.so"
        elf = z.read(name)
        if elf[:6] != b"\x7fELF\x02\x01" or struct.unpack_from("<HH", elf, 16) != (3, machine):
            raise ValueError(f"{name} is not a 64-bit PIE for the requested Android ABI")
        digest = hashlib.sha256(elf).hexdigest()
        if hashlib.sha256((build / abi / "libagentfactory.so").read_bytes()).hexdigest() != digest:
            raise ValueError(f"{name} differs from the compiled AgentFactory binary")
        result[abi] = {"apk_entry": name, "sha256": digest, "bytes": len(elf)}
if len(sys.argv) == 4:
    device = json.loads(Path(sys.argv[3]).read_text())
    if device["abi"] != "x86_64" or device["native_sha256"] != result["x86_64"]["sha256"]:
        raise ValueError("app did not call the same binary packaged in the APK")
    if device["uid"] < 10000 or not device["airplane_mode"] or device["internet_allowed"]:
        raise ValueError("device check is not an unprivileged, offline app session")
    result["device_verified"] = device
print(json.dumps(result, indent=2))
