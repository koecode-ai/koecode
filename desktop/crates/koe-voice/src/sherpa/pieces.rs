//! A hotword as Parakeet's own tokens. `sherpa-onnx` splits a hotword in text with its own SentencePiece over
//! `bpe.vocab`, a max-score split that is not the model's BPE: «worktree» comes out `▁work tree` where the model
//! writes `▁wor kt ree`, and a hotword whose tokens the model never writes never matches. Since 2.0.2
//! (k2-fsa/sherpa-onnx#4088) a hotword given as pieces of `tokens.txt` (starting with `▁`, separated by spaces) is
//! used as it is, so [`Pieces`] splits it the way the model's tokenizer does.

use std::collections::HashMap;
use std::path::Path;

/// SentencePiece's word start: a space, and the start of the text.
const WORD_START: char = '▁';

/// The pieces of Parakeet's `tokens.txt`, to split a hotword as the model's SentencePiece BPE does.
///
/// The model's tokenizer (`tokenizer.model`, which the model folder does not ship) is SentencePiece BPE with a
/// word start added before the text and no other normalization a hotword meets; its merge order is its pieces'
/// order, as each piece's score is minus its id. So a hotword splits by starting from its characters and merging,
/// again and again, the two neighbours whose union is the piece with the lowest id (the leftmost of equals), until
/// no union is a piece. Checked against the model's own tokenizer on 15,907 words (the tests'
/// `hotwords_split_as_the_models_tokenizer_does`).
#[derive(Clone, Debug, Default)]
pub struct Pieces {
    ids: HashMap<String, u32>,
}

impl Pieces {
    /// The pieces of a `tokens.txt` (`piece id` per line).
    pub fn from_tokens(tokens: &str) -> Self {
        let ids = tokens
            .lines()
            .filter_map(|line| {
                let (piece, id) = line.rsplit_once(' ')?;
                Some((piece.to_string(), id.trim().parse().ok()?))
            })
            .collect();
        Self { ids }
    }

    /// The pieces of a model folder's `tokens.txt`.
    pub fn load(dir: &Path) -> Result<Self, String> {
        std::fs::read_to_string(dir.join("tokens.txt"))
            .map(|tokens| Self::from_tokens(&tokens))
            .map_err(|e| format!("tokens.txt: {e}"))
    }

    /// `phrase` as the model's pieces, or `None` when a character of it is no piece (an accent written apart, a
    /// symbol the model never writes): `sherpa-onnx` then splits it from the text, as before. Words are separated
    /// by single spaces, as [`super::Hotwords`] cleans them.
    pub fn split(&self, phrase: &str) -> Option<Vec<String>> {
        let text = format!(
            "{WORD_START}{}",
            phrase.replace(' ', &WORD_START.to_string())
        );
        let mut symbols: Vec<String> = text.chars().map(String::from).collect();
        if symbols.iter().any(|s| !self.ids.contains_key(s)) {
            return None;
        }
        loop {
            let best = symbols
                .windows(2)
                .enumerate()
                .filter_map(|(i, pair)| {
                    Some((*self.ids.get(&format!("{}{}", pair[0], pair[1]))?, i))
                })
                .min();
            let Some((_, i)) = best else { break };
            let right = symbols.remove(i + 1);
            symbols[i].push_str(&right);
        }
        Some(symbols)
    }

    /// Other ways of writing `phrase` in the model's pieces, besides [`Pieces::split`]'s, at most `limit`: the same
    /// spelling, so the same text once decoded, along another path of tokens. The model does not always write a word
    /// the way its tokenizer splits it: it heard the user's «worktree» as `▁W ork …` and `▁W ord …` where the split is
    /// `▁W or kt ree`, and a hotword's bonus only follows the path it is written in. Like BPE-dropout's alternatives
    /// in CTC word spotting (arXiv 2406.07096), the likeliest come first: fewer pieces, then the earlier merges (the
    /// lower ids). Each word takes at most one piece more than its split; none for a phrase [`Pieces::split`] cannot
    /// write.
    pub fn alternatives(&self, phrase: &str, limit: usize) -> Vec<Vec<String>> {
        let Some(split) = self.split(phrase) else {
            return Vec::new();
        };
        if limit == 0 {
            return Vec::new();
        }
        let canonical: Vec<Vec<String>> = phrase.split(' ').filter_map(|w| self.split(w)).collect();
        let words: Vec<&str> = phrase.split(' ').collect();
        if canonical.len() != words.len() {
            return Vec::new();
        }
        // Each word's best `limit + 1` segmentations (one may be its split), then their best combinations.
        let mut combos: Vec<(usize, u64, Vec<String>)> = vec![(0, 0, Vec::new())];
        for (word, own) in words.iter().zip(&canonical) {
            let chars: Vec<char> = format!("{WORD_START}{word}").chars().collect();
            let mut found = Vec::new();
            let mut budget = SEARCH_BUDGET;
            self.segment(
                &chars,
                0,
                own.len() + 1,
                &mut Vec::new(),
                &mut found,
                &mut budget,
            );
            found.sort();
            found.truncate(limit + 1);
            let mut next = Vec::new();
            for (count, ids, pieces) in &combos {
                for (c, i, p) in &found {
                    let mut joined = pieces.clone();
                    joined.extend(p.iter().cloned());
                    next.push((count + c, ids + i, joined));
                }
            }
            next.sort();
            next.truncate(limit + 1);
            combos = next;
        }
        combos
            .into_iter()
            .map(|(_, _, pieces)| pieces)
            .filter(|pieces| *pieces != split)
            .take(limit)
            .collect()
    }

    /// The segmentations of `chars[at..]` into pieces, with at most `max` pieces in all, as (count, sum of ids,
    /// pieces); it stops once `budget` steps are spent, so a long word costs a bounded time.
    fn segment(
        &self,
        chars: &[char],
        at: usize,
        max: usize,
        path: &mut Vec<(String, u32)>,
        found: &mut Vec<(usize, u64, Vec<String>)>,
        budget: &mut usize,
    ) {
        if *budget == 0 {
            return;
        }
        *budget -= 1;
        if at == chars.len() {
            let ids = path.iter().map(|(_, id)| u64::from(*id)).sum();
            found.push((
                path.len(),
                ids,
                path.iter().map(|(p, _)| p.clone()).collect(),
            ));
            return;
        }
        if path.len() == max {
            return;
        }
        for end in (at + 1..=chars.len()).rev() {
            let piece: String = chars[at..end].iter().collect();
            // A piece that starts with `:` would read as a score.
            if piece.starts_with(':') {
                continue;
            }
            if let Some(id) = self.ids.get(&piece) {
                path.push((piece, *id));
                self.segment(chars, end, max, path, found, budget);
                path.pop();
            }
        }
    }
}

/// The most steps [`Pieces::alternatives`] takes to segment one word: a word of [`super::Hotwords::MAX_CHARS`]
/// characters whose every substring is a piece would otherwise take millions.
const SEARCH_BUDGET: usize = 20_000;
