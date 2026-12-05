"""Offline bootstrap QR generator. Install qrcode[pil] from a trusted source first."""
import argparse
import re
from pathlib import Path
import qrcode

p = argparse.ArgumentParser(description=__doc__)
p.add_argument("house", choices=["1", "2"])
p.add_argument("fingerprint", help="SHA-256 certificate fingerprint from trusted router SSH")
p.add_argument("--out", type=Path, default=Path("g5tc-pairing.png"))
a = p.parse_args()
pin = re.sub(r"[:\s]", "", a.fingerprint).lower()
if not re.fullmatch(r"[0-9a-f]{64}", pin):
    p.error("Expected exactly 64 hexadecimal characters, no prefix")
qrcode.make(f"g5tc-pair:v1:{a.house}:{pin}").save(a.out)
print(f"Saved public pairing code: {a.out}")
