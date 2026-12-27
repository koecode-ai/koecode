"""WER and decode time of `koe-voice-study asr` result files against a manifest.

    uv run --with jiwer --with num2words python3 score_asr.py <manifest.jsonl> <result.jsonl> [...]

The manifest has one JSON line per WAV: {"path", "text", "lang"} ("es" or "en"). Both sides are normalized alike:
numbers in digits spelled out in the utterance's language (VoxPopuli spells them), lower case, punctuation removed,
accents kept. One line per result file: utterances, words, WER (substitutions, deletions, insertions), median and
p90 decode ms, real-time factor.
"""
import json
import re
import statistics
import sys
import unicodedata

import jiwer
from num2words import num2words


def spell(match: re.Match, lang: str) -> str:
    raw = match.group(0)
    raw = raw.replace(".", "").replace(",", ".") if lang == "es" else raw.replace(",", "")
    try:
        return " " + num2words(float(raw) if "." in raw else int(raw), lang=lang) + " "
    except (ValueError, NotImplementedError, OverflowError):
        return match.group(0)


def norm(text: str, lang: str) -> str:
    text = text.replace("%", " por ciento " if lang == "es" else " percent ")
    text = re.sub(r"\d+(?:[.,]\d+)*", lambda m: spell(m, lang), text)
    text = unicodedata.normalize("NFC", text.lower())
    text = re.sub(r"[^\w\s']|_", " ", text)
    return re.sub(r"\s+", " ", text).strip()


def main() -> None:
    refs = {}
    for line in open(sys.argv[1], encoding="utf-8"):
        row = json.loads(line)
        refs[row["path"]] = (row["text"], row.get("lang", "es"))
    for result in sys.argv[2:]:
        hyp, ref, decode, audio = [], [], [], []
        for line in open(result, encoding="utf-8"):
            row = json.loads(line)
            if "path" not in row:
                continue
            text, lang = refs[row["path"]]
            ref.append(norm(text, lang))
            hyp.append(norm(row["text"], lang))
            decode.append(row["decode_ms"])
            audio.append(row["audio_ms"])
        out = jiwer.process_words(ref, hyp)
        words = sum(len(r.split()) for r in ref)
        p90 = statistics.quantiles(decode, n=10)[8]
        print(
            f"{result.split('/')[-1]}: {len(ref)} utt, {words} words, WER {out.wer * 100:.1f} % "
            f"(sub {out.substitutions}, del {out.deletions}, ins {out.insertions}); "
            f"decode median {statistics.median(decode):.0f} ms, p90 {p90:.0f} ms; RTF {sum(decode) / sum(audio):.3f}"
        )


if __name__ == "__main__":
    main()
