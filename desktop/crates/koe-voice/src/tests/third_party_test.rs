//! The third-party list of the voice (`third-party.json`): every piece the voice puts in the app or
//! downloads, with its license, attribution and source, in step with the catalog and Cargo.lock, and none
//! non-commercial or research-only. Desktop's own test.

use std::collections::BTreeSet;
use std::path::Path;

use serde_json::Value;

use crate::catalog::{ARCHIVES, SILERO_VAD_LICENSE, TTS_VOICES};

fn list() -> Value {
    serde_json::from_str(crate::THIRD_PARTY_JSON).unwrap()
}

fn components() -> Vec<Value> {
    list()["components"].as_array().unwrap().clone()
}

fn named<'a>(components: &'a [Value], field: &str, value: &str) -> Vec<&'a Value> {
    components.iter().filter(|c| c[field] == value).collect()
}

/// `name` → `version` of every package in Cargo.lock.
fn locked_versions() -> Vec<(String, String)> {
    let lock =
        std::fs::read_to_string(Path::new(env!("CARGO_MANIFEST_DIR")).join("../../Cargo.lock"))
            .unwrap();
    let mut packages = Vec::new();
    let mut name: Option<String> = None;
    for line in lock.lines() {
        if let Some(n) = line.strip_prefix("name = ") {
            name = Some(n.trim_matches('"').to_string());
        } else if let (Some(v), Some(n)) = (line.strip_prefix("version = "), name.take()) {
            packages.push((n, v.trim_matches('"').to_string()));
        }
    }
    packages
}

#[test]
fn every_component_has_a_name_version_license_attribution_and_source() {
    let components = components();
    assert!(!components.is_empty());
    for c in &components {
        for field in ["name", "version", "license", "attribution", "source", "url"] {
            assert!(
                c[field].as_str().is_some_and(|s| !s.trim().is_empty()),
                "{field} of {c}"
            );
        }
        assert!(
            ["library", "model", "voice"].contains(&c["kind"].as_str().unwrap()),
            "{c}"
        );
        assert!(
            ["bundled", "downloaded"].contains(&c["delivery"].as_str().unwrap()),
            "{c}"
        );
    }
    let names: BTreeSet<&str> = components
        .iter()
        .map(|c| c["name"].as_str().unwrap())
        .collect();
    assert_eq!(names.len(), components.len(), "a name twice");
}

#[test]
fn no_component_is_non_commercial_or_research_only() {
    for c in components() {
        let license = c["license"].as_str().unwrap();
        assert!(!license.contains("NC"), "{c}");
        let text = format!("{} {}", c["license"], c["attribution"]).to_lowercase();
        for clause in [
            "non-commercial",
            "noncommercial",
            "research only",
            "research-only",
        ] {
            assert!(!text.contains(clause), "{c}");
        }
    }
}

#[test]
fn it_names_the_pieces_inside_the_voice() {
    let components = components();
    for name in [
        "sherpa-onnx",
        "ONNX Runtime",
        "Silero VAD",
        "Parakeet TDT 0.6B v3 int8",
        "piper-phonemize-sys",
        "espeak-ng",
        "cpal",
    ] {
        assert_eq!(named(&components, "name", name).len(), 1, "{name}");
    }
    let espeak = named(&components, "name", "espeak-ng")[0];
    assert_eq!(espeak["license"], "GPL-3.0-or-later");
    assert_eq!(
        named(&components, "name", "Parakeet TDT 0.6B v3 int8")[0]["license"],
        "CC-BY-4.0"
    );
}

#[test]
fn every_model_and_voice_of_the_catalog_is_there_with_its_license() {
    let components = components();
    for archive in ARCHIVES {
        let found = named(&components, "model", archive.id);
        let model: Vec<_> = found.iter().filter(|c| c["kind"] == "model").collect();
        assert_eq!(model.len(), 1, "{}", archive.id);
        let model = model[0];
        assert_eq!(model["license"], archive.license.spdx, "{}", archive.id);
        assert_eq!(
            model["attribution"], archive.license.attribution,
            "{}",
            archive.id
        );
        assert_eq!(model["source"], archive.license.source, "{}", archive.id);
        assert_eq!(model["delivery"], "downloaded");
    }
    for voice in TTS_VOICES {
        let found = named(&components, "voice", voice.id);
        assert_eq!(found.len(), 1, "{}", voice.id);
        let entry = found[0];
        assert_eq!(entry["kind"], "voice");
        assert_eq!(entry["model"], voice.model.id, "{}", voice.id);
        assert_eq!(entry["license"], voice.model.license.spdx, "{}", voice.id);
        assert_eq!(entry["source"], voice.model.license.source, "{}", voice.id);
        assert!(entry["attribution"]
            .as_str()
            .unwrap()
            .contains(voice.model.license.attribution));
    }
    let silero = named(&components, "name", "Silero VAD")[0];
    assert_eq!(silero["license"], SILERO_VAD_LICENSE.spdx);
    assert_eq!(silero["attribution"], SILERO_VAD_LICENSE.attribution);
    assert_eq!(silero["source"], SILERO_VAD_LICENSE.source);
    assert_eq!(silero["delivery"], "bundled");
    // Nothing that is not in the catalog.
    for c in components.iter().filter(|c| c["kind"] == "voice") {
        assert!(TTS_VOICES.iter().any(|v| c["voice"] == v.id), "{c}");
    }
}

#[test]
fn the_crates_have_the_versions_of_cargo_lock() {
    let locked = locked_versions();
    for c in components() {
        let Some(name) = c["crate"].as_str() else {
            continue;
        };
        let version = c["version"].as_str().unwrap();
        assert!(
            locked.iter().any(|(n, v)| n == name && v == version),
            "{name} {version} is not in Cargo.lock"
        );
    }
}

#[test]
fn every_dependency_of_the_crate_is_listed() {
    let manifest =
        std::fs::read_to_string(Path::new(env!("CARGO_MANIFEST_DIR")).join("Cargo.toml")).unwrap();
    let listed: BTreeSet<String> = components()
        .iter()
        .filter_map(|c| c["crate"].as_str().map(str::to_string))
        .collect();
    // The dependencies of the app's build: [dependencies] and the targets' (not dev, not build), but Tauri, which
    // is the app's own and goes in its list.
    let mut section = String::new();
    for line in manifest.lines() {
        let line = line.trim();
        if line.starts_with('[') {
            section = line.to_string();
            continue;
        }
        let runtime = section == "[dependencies]"
            || (section.starts_with("[target.") && section.ends_with(".dependencies]"));
        if !runtime || line.starts_with('#') || line.is_empty() {
            continue;
        }
        let Some((name, _)) = line.split_once('=') else {
            continue;
        };
        let name = name.trim();
        if name == "tauri" {
            continue;
        }
        assert!(listed.contains(name), "{name} is not in third-party.json");
    }
}
