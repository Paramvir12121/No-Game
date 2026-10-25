#!/usr/bin/env python3
"""Builds the ambient sound loops in this folder (see CREDITS.md).

Every sound is free of copyright: public-domain or CC0 recordings, or made
here from nothing but random numbers (the noises and the waves). All loops are 44.1 kHz stereo Ogg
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


def resample(x, rate):
    """Plays x at rate times its speed: below 1 it is slower and deeper,
    as thunder sounds from further away."""
    n = int(len(x) / rate)
    return np.interp(np.arange(n) * rate, np.arange(len(x)), x)


def thunder(seconds, rng, rumble, crack):
    """Thunderstorm strikes at different distances, from a public-domain
    recording of a rolling rumble and of a close crack. Far strikes are
    slower, deeper and muffled; close ones open with the crack. A faint
    distant rumble fills the gaps between strikes."""
    n = int(seconds * SR)
    out = np.zeros((n, 2))
    rumble = rumble / np.abs(rumble).max()
    crack = crack / np.abs(crack).max()
    strikes = [  # start (s), speed, muffled above (Hz, 0 = not), loudness, pan, crack
        (3.0, 1.0, 0, 1.0, -0.2, True),
        (16.0, 0.72, 600, 0.55, 0.4, False),
        (29.0, 0.9, 2000, 0.75, -0.35, False),
        (41.0, 0.7, 500, 0.45, 0.1, False),
        (43.2, 0.64, 450, 0.4, 0.3, False),
        (55.0, 0.95, 0, 0.9, 0.25, True),
        (68.0, 0.84, 1200, 0.6, -0.15, False),
        (80.0, 0.68, 450, 0.42, -0.4, False),
    ]
    for start, speed, muffle, loud, pan, close in strikes:
        x = resample(rumble, speed)
        # The roll goes on: a slower, quieter echo of the rumble.
        echo = 0.5 * lowpass(resample(rumble, speed * 0.82), muffle or 2500)
        lag = int(rng.uniform(1.2, 2.2) * SR)
        x = np.concatenate([x, np.zeros(lag + len(echo) - len(x))]) if lag + len(echo) > len(x) else x
        x[lag: lag + len(echo)] += echo
        if close:
            c = crack
            x = np.concatenate([np.zeros(int(0.25 * SR)), x])
            x[: len(c)] += 0.9 * c
        if muffle:
            x = lowpass(x, muffle)
        t = np.arange(len(x))
        x *= loud * np.minimum(1, t / (0.01 * SR))  # no click at the start
        x *= np.clip((len(x) - t) / (1.5 * SR), 0, 1) ** 2  # or at the end
        # A little later and quieter on the far side, as from one place.
        d = int(abs(pan) * 0.0006 * SR)
        near, far = x, np.concatenate([np.zeros(d), x])[: len(x)] * (1 - abs(pan) * 0.6)
        st = np.stack([near, far] if pan < 0 else [far, near], axis=1)
        place(out, st, int(start * SR))
    # The distant bed: grains of the rumble, slowed and muffled.
    bed = lowpass(resample(rumble[int(0.2 * SR): int(2.6 * SR)], 0.55), 300)
    out += 0.06 * granular(bed / np.abs(bed).max(), seconds, rng, grain=1.2)  # 1.2 s grains fit 90 s exactly
    return out


def wave(rng, seconds=11.0, crest=(1.8, 3.0), slow=1.0, size=(0.35, 1.0)):
    """One wave breaking on a beach, made from noise: it swells (a low
    rumble rising), breaks (a burst across the band) and washes up and back:
    its hiss fades from the top down and crackles with foam, which fizzes
    again as the water runs back. Placed a little to one side, as waves
    break along a beach. slow scales how long it takes (small waves are
    quicker)."""
    m = int(seconds * SR)
    t = np.arange(m) / SR
    top = rng.uniform(*crest)  # when it breaks
    back = top + slow * rng.uniform(2.2, 3.2)  # when the water runs back

    def env(rise, tau):
        """Rises over rise seconds to the crest, then dies away (tau)."""
        rise, tau = rise * slow, tau * slow
        up = np.sin(np.clip((t - (top - rise)) / rise, 0, 1) * np.pi / 2) ** 2
        return up * np.where(t > top, np.exp(-(t - top) / tau), 1)

    fizz = np.exp(-0.5 * ((t - back) / (0.9 * slow)) ** 2)
    # Foam: the hiss flickers a few dozen times a second.
    foam = bandpass(colored(m, rng, 0), 6, 40)
    foam = np.clip(1 + 0.7 * foam / np.sqrt(np.mean(foam ** 2)), 0, None)
    x = stereo_noise(m, rng, 1, width=0.7)
    out = np.zeros_like(x)
    for ch in range(2):
        nz = x[:, ch]
        out[:, ch] = (0.22 * lowpass(nz, 350) * env(min(top, 2.5), 2.8)
                      + 1.1 * bandpass(nz, 350, 1800) * env(0.9, 1.8)
                      + 0.65 * bandpass(nz, 1800, 9000) * foam * (env(0.6, 1.0) + 0.35 * fizz))
    out *= np.clip((m - np.arange(m)) / SR, 0, 1)[:, None]  # no click at the end
    pan = rng.uniform(-0.4, 0.4)
    return rng.uniform(*size) * out * [1 - max(pan, 0) * 0.6, 1 + min(pan, 0) * 0.6]


def waves(seconds, rng):
    """Surf on a beach, made from noise (so free of copyright like the
    noises): a wave breaking every 5 to 14 seconds, unevenly and of all
    sizes, smaller waves and washes in between, over the steady roar and
    hiss of the surf, which wander slowly. It loops seamlessly: the waves
    wrap round the end, and the roar and its wandering repeat exactly."""
    n = int(seconds * SR)

    def wander(depth):
        """A slow, uneven swell (about a cycle in 10 s) that loops."""
        w = lowpass(colored(n, rng, 2), 0.3)
        return np.clip(1 + depth * w / np.sqrt(np.mean(w ** 2)), 0.2, None)

    def bed(lo, hi, level, depth):
        x = stereo_noise(n, rng, 1, width=0.6)
        for ch in range(2):
            x[:, ch] = bandpass(x[:, ch], lo, hi)
        return level * x / np.sqrt(np.mean(x ** 2)) * wander(depth)[:, None]

    out = bed(200, 2500, 0.22, 0.5) + bed(1500, 9000, 0.1, 0.6)

    def spread(gap, make):
        """Places waves from make every gap() seconds, filling the loop
        exactly (the last wraps round to the start)."""
        gaps = []
        while sum(gaps) < seconds:
            gaps.append(gap())
        at = 0.0
        for g in np.array(gaps) * seconds / sum(gaps):
            w = make()
            place(out, w, int(at * SR))
            at += g

    unit = lambda w: w / np.sqrt(np.mean(w ** 2))
    spread(lambda: rng.uniform(5, 14), lambda: unit(wave(rng)) * rng.uniform(0.5, 1.0))
    spread(lambda: rng.uniform(1.2, 4.0),
           lambda: unit(wave(rng, 5.0, crest=(0.5, 1.0), slow=0.45)) * rng.uniform(0.25, 0.6))
    return np.stack([lowpass(out[:, ch], 10000) for ch in range(2)], axis=1)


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

    # Thunder: strikes built from a public-domain recording (as rumble
    # and crack in SuperTux, sampled from pdsounds.org).
    rumble = load(os.path.join(src, "thunder.wav"))[:, 0]
    crack = load(os.path.join(src, "lightning.wav"))[:, 0]
    save("thunder", level(thunder(90, np.random.default_rng(1), rumble, crack), -28, peak_db=-2))

    # Waves: made from noise, with a random generator of their own so the
    # sounds before and after them come out as they did.
    save("waves", level(waves(90, np.random.default_rng(20261025)), -25))

    n = 30 * SR
    save("white-noise", level(stereo_noise(n, rng, 0), -30))
    save("pink-noise", level(stereo_noise(n, rng, 1), -27))
    save("brown-noise", level(stereo_noise(n, rng, 2), -24))


if __name__ == "__main__":
    main()
