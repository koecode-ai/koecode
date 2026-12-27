//! The translated tests of `core:voice`, one module per Kotlin test class.

mod audio_feed_test;
mod audio_input_test;
mod audio_track_output_test;
mod chained_decode_test;
#[cfg(feature = "dev")]
mod dev_commands_test;
mod long_dictation_test;
mod model_catalog_test;
mod parakeet_model_store_test;
mod playback_gate_test;
mod recognizer_choice_test;
mod sentence_splitter_test;
mod sherpa_services_test;
mod speech_text_test;
mod spoken_test;
mod text_to_speech_engine_test;
mod third_party_test;
mod tone_synth_test;
mod tts_queue_test;
mod utterance_pipeline_test;
mod utterance_segmenter_test;
mod vad_config_test;
mod voice_engine_test;
mod voice_log_test;
mod wav_routes_test;
