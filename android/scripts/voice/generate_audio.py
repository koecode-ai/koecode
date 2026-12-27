#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.10,<3.14"
# dependencies = ["piper-tts>=1.5", "scipy>=1.10"]
# ///
"""Synthesizes the voice battery with Piper: one WAV per phrase, 16 kHz mono PCM 16-bit.

    uv run scripts/voice/generate_audio.py              # the WAVs the instrumented tests use
    uv run scripts/voice/generate_audio.py --battery    # every phrase, into --out

The voice is Piper's es_ES-davefx-medium (https://huggingface.co/rhasspy/piper-voices): its dataset and its base
model are CC0 and the voices repository is MIT, so the WAVs can be redistributed with the app's sources (NOTICE).
It is downloaded once into --voices-dir and checked against its SHA-256.

Without --battery it writes the test assets into app/src/androidTest/assets/voice, named after the phrases they
say: p02_davefx.wav, p13_davefx.wav, p31_davefx.wav and p02_p05_p13_davefx.wav, the three phrases 2.5 s apart (more
than the segmenter's default grace of 1.5 s, so they are three utterances). With --battery it writes
<out>/<id>_davefx.wav for every phrase and <out>/manifest.tsv (file, id, voice, tags, text). Each WAV carries
--lead/--tail seconds of digital silence around the speech, so the VAD's pre-roll has something to keep and the
grace period can expire. The phrases are phrases.txt, beside this script.

Piper draws noise at each run, so a new run gives WAVs that sound the same but are not byte for byte equal: run
it only to change the voice or the phrases. With `uv`, the dependencies install themselves (see the header);
otherwise `pip install piper-tts scipy` in Python 3.10 to 3.13.
"""

from __future__ import annotations

import argparse
import csv
import hashlib
import os
import sys
import urllib.request
import wave
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from piper import PiperVoice
from scipy.signal import resample_poly

HERE = Path(__file__).resolve().parent
PHRASES = HERE / "phrases.txt"
TEST_ASSETS_DIR = HERE.parent.parent / "app" / "src" / "androidTest" / "assets" / "voice"
CACHE = Path(os.environ.get("XDG_CACHE_HOME", Path.home() / ".cache")) / "koecode"
MANIFEST_NAME = "manifest.tsv"
SAMPLE_RATE = 16_000

# The voice and where it comes from: es/es_ES/davefx/medium of rhasspy/piper-voices (MODEL_CARD: dataset CC0,
# finetuned from the CC0 rdh base model; needs Piper 1.5 or later).
VOICE = "es_ES-davefx-medium"
VOICE_SLUG = "davefx"
VOICE_URL = "https://huggingface.co/rhasspy/piper-voices/resolve/main/es/es_ES/davefx/medium/"
VOICE_SHA256 = "d2c9224e122321aac3c33343957fff4d0f465226cb74c66b0f520ca3f8c0dd07"

# The instrumented tests' WAVs: the phrases each one says, in order.
TEST_ASSETS = (("p02",), ("p13",), ("p31",), ("p02", "p05", "p13"))
GAP_S = 2.5

# Piper speaks at full scale, which clips once resampled: each phrase is brought to half of it (-6 dBFS).
PEAK = 0.5


@dataclass(frozen=True)
class Phrase:
    id: str
    tags: frozenset[str]
    text: str


def load_phrases(path: Path = PHRASES) -> list[Phrase]:
    phrases = []
    for n, raw in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        if not raw.strip() or raw.startswith("#"):
            continue
        parts = raw.split("\t")
        if len(parts) != 3:
            raise ValueError(f"{path}:{n}: expected <id> TAB <tags> TAB <text>")
        pid, tags, text = (p.strip() for p in parts)
        tag_set = frozenset() if tags == "-" else frozenset(t.strip() for t in tags.split(","))
        phrases.append(Phrase(pid, tag_set, text))
    ids = [p.id for p in phrases]
    if len(set(ids)) != len(ids):
        raise ValueError(f"{path}: duplicated phrase ids")
    return phrases


def voice_files(voices_dir: Path) -> Path:
    """The voice's model in [voices_dir], downloaded the first time. Returns the .onnx (its .onnx.json beside)."""
    voices_dir.mkdir(parents=True, exist_ok=True)
    model = voices_dir / f"{VOICE}.onnx"
    for path in (model, voices_dir / f"{VOICE}.onnx.json"):
        if not path.exists():
            print(f"downloading {path.name}", file=sys.stderr)
            part = path.with_suffix(path.suffix + ".part")
            urllib.request.urlretrieve(VOICE_URL + path.name, part)
            part.rename(path)
    digest = hashlib.sha256(model.read_bytes()).hexdigest()
    if digest != VOICE_SHA256:
        raise RuntimeError(f"{model}: SHA-256 {digest}, expected {VOICE_SHA256}; delete it to download it again")
    return model


def synthesize(voice: PiperVoice, text: str) -> np.ndarray:
    """[text] spoken, as int16 samples at 16 kHz peaking at [PEAK], trimmed to its first and last sound."""
    pcm = np.concatenate([chunk.audio_float_array for chunk in voice.synthesize(text)]).astype(np.float64) * 32767
    rate = voice.config.sample_rate
    if rate != SAMPLE_RATE:
        g = np.gcd(rate, SAMPLE_RATE)
        pcm = resample_poly(pcm, SAMPLE_RATE // g, rate // g)
    pcm *= PEAK * 32767 / np.max(np.abs(pcm))
    loud = np.flatnonzero(np.abs(pcm) > 100)
    if loud.size:
        pcm = pcm[loud[0] : loud[-1] + 1]
    return np.clip(np.rint(pcm), -32768, 32767).astype(np.int16)


def silence(seconds: float) -> np.ndarray:
    return np.zeros(round(seconds * SAMPLE_RATE), dtype=np.int16)


def write_wav(path: Path, parts: list[np.ndarray], lead: float, tail: float) -> float:
    samples = np.concatenate([silence(lead), *parts, silence(tail)])
    with wave.open(str(path), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(SAMPLE_RATE)
        w.writeframes(samples.astype("<i2").tobytes())
    return samples.size / SAMPLE_RATE


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--battery", action="store_true", help="every phrase into --out, not the test assets")
    ap.add_argument("--phrases", type=Path, default=PHRASES)
    ap.add_argument("--out", type=Path, default=None, help=f"default: {TEST_ASSETS_DIR} (or {CACHE / 'voice-audio'} with --battery)")
    ap.add_argument("--voices-dir", type=Path, default=CACHE / "piper-voices", help="where the voice is downloaded")
    ap.add_argument("--lead", type=float, default=0.6, help="seconds of silence before the speech")
    ap.add_argument("--tail", type=float, default=0.6, help="seconds of silence after the speech")
    args = ap.parse_args()

    phrases = {p.id: p for p in load_phrases(args.phrases)}
    out = args.out or (CACHE / "voice-audio" if args.battery else TEST_ASSETS_DIR)
    out.mkdir(parents=True, exist_ok=True)
    voice = PiperVoice.load(voice_files(args.voices_dir))

    if args.battery:
        rows = []
        total = 0.0
        for p in phrases.values():
            name = f"{p.id}_{VOICE_SLUG}.wav"
            total += write_wav(out / name, [synthesize(voice, p.text)], args.lead, args.tail)
            rows.append({"file": name, "id": p.id, "voice": VOICE, "tags": ",".join(sorted(p.tags)) or "-", "text": p.text})
        with open(out / MANIFEST_NAME, "w", encoding="utf-8", newline="") as f:
            writer = csv.DictWriter(f, fieldnames=["file", "id", "voice", "tags", "text"], delimiter="\t", lineterminator="\n")
            writer.writeheader()
            writer.writerows(rows)
        print(f"{len(rows)} WAVs, {total:.1f} s of audio in {out} (+ {MANIFEST_NAME})")
        return 0

    missing = sorted({pid for ids in TEST_ASSETS for pid in ids} - phrases.keys())
    if missing:
        print(f"phrases missing from {args.phrases}: {missing}", file=sys.stderr)
        return 1
    for ids in TEST_ASSETS:
        parts = []
        for pid in ids:
            if parts:
                parts.append(silence(GAP_S))
            parts.append(synthesize(voice, phrases[pid].text))
        name = f"{'_'.join(ids)}_{VOICE_SLUG}.wav"
        seconds = write_wav(out / name, parts, args.lead, args.tail)
        print(f"{name}: {seconds:.2f} s, «{' / '.join(phrases[pid].text for pid in ids)}»")
    return 0


if __name__ == "__main__":
    sys.exit(main())
