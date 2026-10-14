#!/usr/bin/env python3
"""Builds the ambient sound loops in this folder (see CREDITS.md).

Every sound is free of copyright: public-domain or CC0 recordings, or made
here from nothing but random numbers. All loops are 44.1 kHz stereo Ogg
Vorbis that join end to start without a click.

    python3 make_sounds.py SOURCE_DIR

SOURCE_DIR holds the downloaded recordings named as in RECORDINGS below.
Needs numpy and ffmpeg (with libvorbis). The random seed is fixed, so the
generated sounds come out the same every time.
"""

import os
import subprocess
import sys

import numpy as np

SR = 44100
HERE = os.path.dirname(os.path.abspath(__file__))

# name: (source file, seconds to keep, loudness in dB RMS)
RECORDINGS = {
    "fire": ("fireplace.ogg", 26, -24),
    "birds": ("birds.ogg", 75, -27),
    "stream": ("stream.ogg", 60, -25),
    "wind": ("wind.ogg", 15, -25),
    "night": ("summer-night.ogg", 50, -27),
    "cafe": ("coffee-shop.ogg", 17, -25),
}


def load(path):
    raw = subprocess.run(
        ["ffmpeg", "-v", "error", "-i", path, "-f", "f32le", "-ac", "2", "-ar", str(SR), "-"],
        check=True, capture_output=True).stdout
    return np.frombuffer(raw, dtype="<f4").reshape(-1, 2).astype(np.float64)


def save(name, x):
    x = np.clip(x, -1, 1).astype("<f4")
    out = os.path.join(HERE, name + ".ogg")
    subprocess.run(
        ["ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ac", "2", "-ar", str(SR), "-i", "-",
         "-c:a", "libvorbis", "-q:a", "2", out],
        input=x.tobytes(), check=True)
    print(f"{name}.ogg  {len(x) / SR:5.1f} s  {os.path.getsize(out) // 1024} KB")


def loop(x, fade=1.0):
    """Makes x loop seamlessly: its tail fades into its start (equal power).
    The result is fade seconds shorter."""
    c = int(fade * SR)
    t = np.linspace(0, np.pi / 2, c)[:, None]
    head = x[:c] * np.sin(t) + x[-c:] * np.cos(t)
    return np.concatenate([head, x[c:-c]])


def level(x, rms_db, peak_db=-1.0):
    """Scales x to an RMS level, keeping peaks under peak_db."""
    rms = np.sqrt(np.mean(x ** 2))
    g = 10 ** (rms_db / 20) / rms
    peak = np.max(np.abs(x)) * g
    if peak > 10 ** (peak_db / 20):
        g *= 10 ** (peak_db / 20) / peak
    return x * g


def freqs(n):
    f = np.fft.rfftfreq(n, 1 / SR)
    f[0] = 1
    return f


def colored(n, rng, slope, low=20.0):
    """Noise with power falling off as 1/f^slope (0 white, 1 pink, 2 brown),
    shaped in the frequency domain so it loops perfectly over n samples."""
    f = freqs(n)
    spec = rng.normal(size=f.size) + 1j * rng.normal(size=f.size)
    amp = f ** (-slope / 2)
    amp[f < low] = 0
    return np.fft.irfft(spec * amp, n)


def lowpass(x, cut, order=4):
    f = freqs(len(x))
    return np.fft.irfft(np.fft.rfft(x) / np.sqrt(1 + (f / cut) ** (2 * order)), len(x))


def bandpass(x, lo, hi, order=4):
    f = freqs(len(x))
    h = 1 / np.sqrt(1 + (f / hi) ** (2 * order)) / np.sqrt(1 + (lo / f) ** (2 * order))
    return np.fft.irfft(np.fft.rfft(x) * h, len(x))


def stereo_noise(n, rng, slope, width=0.8):
    """Two channels of noise, partly shared so the sound has a centre."""
    a, b, c = (colored(n, rng, slope) for _ in range(3))
    k = np.sqrt(1 - width ** 2)
    return np.stack([k * c + width * a, k * c + width * b], axis=1)


def place(out, x, at):
    """Adds x into out at sample at, wrapping round the end (for loops)."""
    n = len(out)
    idx = (at + np.arange(len(x))) % n
    np.add.at(out, idx, x)


def granular(src, seconds, rng, grain=1.0):
    """A long, non-repeating texture from a short recording of something
    noise-like: overlapping grains from random places in src, each channel
    on its own, so the result is wide and loops seamlessly."""
    n = int(seconds / (grain / 2)) * int(grain / 2 * SR)
    g = int(grain * SR)
    hop = g // 2
    w = np.sin(np.pi * np.arange(g) / g)  # sine windows: power adds to 1 at 50% overlap
    out = np.zeros((n, 2))
    for ch in range(2):
        for at in range(0, n, hop):
            o = rng.integers(0, len(src) - g)
            gain = 10 ** (rng.normal(0, 1.0) / 20)
            place(out[:, ch], src[o:o + g] * w * gain, at)
    return out


def thunder(seconds, rng):
    """Rolls of thunder at different distances: low noise shaped by many
    overlapping decaying bursts, as echoes along the lightning channel arrive
    at different times. The closest one starts with a crack."""
    n = int(seconds * SR)
    out = np.zeros((n, 2))
    strikes = [  # start (s), length (s), brightness (Hz), loudness, crack
        (2.0, 11, 260, 0.55, False),
        (19.0, 9, 520, 0.8, False),
        (37.0, 10, 1400, 1.0, True),
        (58.0, 12, 220, 0.45, False),
        (73.0, 9, 700, 0.7, False),
    ]
    for start, length, bright, loud, crack in strikes:
        m = int(length * SR)
        t = np.arange(m) / SR
        x = np.zeros((m, 2))
        total = np.zeros(m)
        # Each burst is an echo from part of the lightning channel: nearer
        # parts arrive first, louder and brighter, with a sharper onset.
        for _ in range(rng.integers(16, 28)):
            tb = min(rng.exponential(length / 5), length * 0.8)
            near = np.exp(-tb / (length / 3))
            att = rng.uniform(0.01, 0.12) if crack or near > 0.6 else rng.uniform(0.08, 0.3)
            tau = rng.uniform(0.25, 1.4)
            a = rng.lognormal(0, 0.6) * near
            s = np.clip(t - tb, 0, None)
            env = a * (1 - np.exp(-s / att)) * np.exp(-s / tau) * (t >= tb)
            total += env
            cut = bright * rng.uniform(0.5, 1.8) * (0.6 + 0.8 * near)
            nb = stereo_noise(m, rng, 2, width=0.5)
            nb = np.stack([lowpass(nb[:, c], cut) for c in range(2)], axis=1)
            nb /= np.sqrt(np.mean(nb ** 2))
            x += nb * env[:, None]
        x /= np.abs(x).max()
        env = total / total.max()
        pan = rng.uniform(-0.3, 0.3)
        # Deep boom under the roll.
        boom = lowpass(colored(m, rng, 1), 90)
        boom /= np.sqrt(np.mean(boom ** 2))
        x += (0.25 * boom * env ** 0.7)[:, None]
        if crack:
            c = int(0.6 * SR)
            ct = np.arange(c) / SR
            crackle = np.zeros(c)
            for _ in range(60):
                tb = rng.uniform(0, 0.35)
                s = np.clip(ct - tb, 0, None)
                crackle += rng.uniform(0.3, 1) * np.exp(-s / 0.012) * (ct >= tb)
            cn = bandpass(rng.normal(size=c), 300, 6000) * crackle
            cn /= np.abs(cn).max()
            x[:c] += 1.2 * cn[:, None]
        fade = np.clip((length - t) / 3.0, 0, 1) ** 2  # die away, no cut-off
        x *= np.stack([1 - pan + 0 * t, 1 + pan + 0 * t], axis=1) * (loud * fade)[:, None]
        place(out, x, int(start * SR))
    return out


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    src = sys.argv[1]
    rng = np.random.default_rng(20261014)

    for name, (file, keep, db) in RECORDINGS.items():
        x = load(os.path.join(src, file))[: int((keep + 1) * SR)]
        save(name, level(loop(x), db))

    # Rain: grains of a 6-second CC0 recording of heavy rain.
    rain = load(os.path.join(src, "weather_rain_heavy.ogg"))[:, 0]
    save("rain", level(granular(rain, 60, rng), -24))

    save("thunder", level(thunder(90, rng), -30, peak_db=-2))

    n = 30 * SR
    save("white-noise", level(stereo_noise(n, rng, 0), -30))
    save("pink-noise", level(stereo_noise(n, rng, 1), -27))
    save("brown-noise", level(stereo_noise(n, rng, 2), -24))


if __name__ == "__main__":
    main()
