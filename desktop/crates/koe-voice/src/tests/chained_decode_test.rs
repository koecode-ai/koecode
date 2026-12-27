//! `ChainedDecodeTest`: a long dictation for a whole-clip recognizer — pieces of at most 25 s, cut in a pause, and
//! their texts joined.

use crate::audio::pcm::{self, FRAME_SAMPLES};
use crate::facts;
use crate::recognition::{ChainedDecode, RecognitionResult};
use crate::testing::{quiet_frame, speech_frame};

/// `seconds` of capture frames of speech or of quiet.
fn frames(seconds: f64, speech: bool) -> Vec<Vec<i16>> {
    let frame = if speech {
        speech_frame()
    } else {
        quiet_frame()
    };
    vec![frame; pcm::seconds_to_samples(seconds) / FRAME_SAMPLES]
}

fn t(text: &str) -> RecognitionResult {
    RecognitionResult::Transcribed {
        text: text.into(),
        facts: facts![],
    }
}

fn text_of(result: &RecognitionResult) -> &str {
    match result {
        RecognitionResult::Transcribed { text, .. } => text,
        other => panic!("{other:?}"),
    }
}

#[test]
fn a_short_utterance_is_one_piece_given_at_the_end() {
    let mut chain = ChainedDecode::default();
    let mut written = 0;
    for frame in frames(8.0, true) {
        assert!(chain.write(&frame).is_empty());
        written += frame.len();
    }
    assert_eq!(written, chain.rest().len());
}

#[test]
fn a_minute_is_cut_in_pieces_of_at_most_25_s_each_in_the_pause_before_its_end() {
    let mut chain = ChainedDecode::default();
    let mut pieces: Vec<Vec<i16>> = Vec::new();
    let mut written = 0;
    // Phrases of 6.5 s and pauses of 0.5 s, in the capture's frames: 70 s.
    for _ in 0..10 {
        for frame in [frames(6.5, true), frames(0.5, false)].concat() {
            pieces.extend(chain.write(&frame));
            written += frame.len();
        }
    }
    pieces.push(chain.rest());
    assert_eq!(written, pieces.iter().map(Vec::len).sum::<usize>());
    assert!(pieces.len() >= 3);
    let quiet = *quiet_frame().iter().max().unwrap();
    for piece in &pieces[..pieces.len() - 1] {
        assert!(piece.len() <= pcm::seconds_to_samples(ChainedDecode::PIECE_SEC));
        // Cut in a pause: the piece ends in quiet.
        let tail = &piece[piece.len() - pcm::seconds_to_samples(0.05)..];
        assert_eq!(quiet, *tail.iter().max().unwrap());
    }
    // In order: the samples, put back together, are the ones written.
    let all: Vec<i16> = pieces.concat();
    assert_eq!(speech_frame()[0], all[0]);
    assert_eq!(quiet, *all.last().unwrap());
}

#[test]
fn the_texts_are_joined_in_order_a_failed_piece_left_out_and_all_failed_is_a_failure() {
    let failed = || RecognitionResult::Failed {
        error: "decode failed".into(),
        facts: facts![],
    };
    assert_eq!(
        "uno dos tres",
        text_of(&RecognitionResult::join(vec![
            t("uno"),
            t("dos"),
            t("tres")
        ]))
    );
    let partial = RecognitionResult::join(vec![t("uno"), failed(), t("tres")]);
    assert_eq!("uno tres", text_of(&partial));
    assert_eq!(
        Some(&serde_json::json!(1)),
        partial.facts().get("pieces_failed")
    );
    assert!(matches!(
        RecognitionResult::join(vec![failed(), failed()]),
        RecognitionResult::Failed { error, .. } if error == "decode failed"
    ));
    assert_eq!(failed(), RecognitionResult::join(vec![failed()]));
}

/// Not in Android's class: blank texts and spaces at the edges do not reach the joined text, and the facts of the last
/// piece go with the pieces' count.
#[test]
fn blank_pieces_and_edge_spaces_are_left_out_of_the_joined_text() {
    let last = RecognitionResult::Transcribed {
        text: " tres ".into(),
        facts: facts![("decode_ms", 7)],
    };
    let joined = RecognitionResult::join(vec![t(" uno"), t("  "), last]);
    assert_eq!("uno tres", text_of(&joined));
    assert_eq!(Some(&serde_json::json!(7)), joined.facts().get("decode_ms"));
    assert_eq!(Some(&serde_json::json!(3)), joined.facts().get("pieces"));
    assert!(matches!(
        RecognitionResult::join(Vec::new()),
        RecognitionResult::Failed { error, .. } if error == RecognitionResult::EMPTY
    ));
}

// `ResumingSessionTest`: the same dictation for the system recognizer, whose session ends on its own in a pause. The
// desktop has only Parakeet, a whole-clip recognizer with no session of its own to end (`ChainedDecode` above):
