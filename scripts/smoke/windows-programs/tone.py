"""Write an invented sound: one minute of 440 Hz."""
import math
import struct
import sys
import wave

with wave.open(sys.argv[1], "wb") as out:
    out.setnchannels(1)
    out.setsampwidth(2)
    out.setframerate(44100)
    out.writeframes(b"".join(
        struct.pack("<h", int(12000 * math.sin(2 * math.pi * 440 * n / 44100))) for n in range(44100 * 60)))
