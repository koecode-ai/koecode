"""Term recall of `koe-voice-study asr` result files: of the terms the references say, how many the hypotheses have.

    uv run --with jiwer python3 score_vocab.py <manifest.jsonl> <terms.txt> <result.jsonl> [...]

`terms.txt` has one term per line (a hotwords file). Matching ignores case, punctuation and hyphens («sherpa onnx»
is «sherpa-onnx»), on word boundaries. Per result file: terms heard / said, terms heard where none was said (a
hotword pulling ordinary speech), WER, and the terms missed most.
"""
import json
import re
import sys
import unicodedata

import jiwer


def norm(text: str) -> str:
    text = unicodedata.normalize("NFC", text.lower()).replace("-", " ")
    text = re.sub(r"[^\w\s']|_", " ", text)
    return re.sub(r"\s+", " ", text).strip()


def has(text: str, term: str) -> bool:
    return re.search(r"(?<!\w)" + re.escape(term) + r"(?!\w)", text) is not None


def main() -> None:
    refs = {json.loads(line)["path"]: json.loads(line)["text"] for line in open(sys.argv[1], encoding="utf-8")}
    terms = sorted({norm(t) for t in open(sys.argv[2], encoding="utf-8").read().splitlines() if norm(t)})
    for result in sys.argv[3:]:
        rows = [json.loads(line) for line in open(result, encoding="utf-8") if '"path"' in line]
        said = heard = extra = 0
        missed: dict[str, int] = {}
        for row in rows:
            ref, hyp = norm(refs[row["path"]]), norm(row["text"])
            for term in terms:
                if has(ref, term):
                    said += 1
                    if has(hyp, term):
                        heard += 1
                    else:
                        missed[term] = missed.get(term, 0) + 1
                elif has(hyp, term) and not has(ref, term):
                    extra += 1
        wer = jiwer.wer([norm(refs[r["path"]]) for r in rows], [norm(r["text"]) for r in rows])
        top = ", ".join(f"{t} {n}" for t, n in sorted(missed.items(), key=lambda x: -x[1])[:8])
        share = f"{100 * heard / said:.0f} %" if said else "n/a"
        print(
            f"{result.split('/')[-1]}: terms {heard}/{said} ({share}), heard but not said {extra}, "
            f"WER {100 * wer:.1f} %; missed: {top}"
        )


if __name__ == "__main__":
    main()
