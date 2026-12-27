//! The installation key in the system's secret store, and the account
//! record beside it, over the store's double. And point 3's signature: the core signs every string of
//! assets/pro/request-cases.json, read in place, and the signature verifies with the key's SPKI.

use std::sync::Arc;

use koe_account::{AccountRecord, InstallationKey, KeyError, RecordError, MAX_RECORD};
use koe_engines::secrets::{MemoryMode, MemorySecret, SecretSlot};
use ring::signature::{UnparsedPublicKey, ECDSA_P256_SHA256_ASN1};
use sha2::{Digest, Sha256};

#[test]
fn is_made_once_and_kept() {
    let slot = MemorySecret::new(MemoryMode::Working);
    let first = InstallationKey::load_or_create(slot.as_ref()).unwrap();
    let stored = slot.stored().expect("the key is in the store");
    let again = InstallationKey::load_or_create(slot.as_ref()).unwrap();
    assert_eq!(
        first.fingerprint(),
        again.fingerprint(),
        "the same key at every launch"
    );
    assert_eq!(
        slot.stored(),
        Some(stored),
        "the stored key is not replaced"
    );
    assert_eq!(
        first.fingerprint(),
        hex(&Sha256::digest(first.spki())),
        "its id is the SHA-256 of its SPKI"
    );
    assert_eq!(
        first.spki().len(),
        91,
        "a P-256 SPKI with its uncompressed point"
    );
}

#[test]
fn is_apart_from_the_client_identity() {
    assert_ne!(koe_account::KEY_ACCOUNT, koe_engines::identity::ACCOUNT);
    assert_ne!(koe_account::KEY_ACCOUNT, "account");
}

#[test]
fn needs_a_secret_store_and_never_writes_a_file() {
    let slot = MemorySecret::new(MemoryMode::Unavailable);
    let dir = std::env::temp_dir().join(format!("koe-account-test-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    let before: Vec<_> = std::fs::read_dir(&dir).unwrap().collect();
    assert_eq!(
        InstallationKey::load_or_create(slot.as_ref()).err(),
        Some(KeyError::NoStore)
    );
    assert_eq!(std::fs::read_dir(&dir).unwrap().count(), before.len());
    std::fs::remove_dir_all(&dir).unwrap();
}

#[test]
fn a_store_that_refuses_is_an_error_and_the_key_is_kept() {
    let slot = MemorySecret::new(MemoryMode::Working);
    let key = InstallationKey::load_or_create(slot.as_ref()).unwrap();
    slot.set_mode(MemoryMode::Unreadable);
    assert_eq!(
        InstallationKey::load_or_create(slot.as_ref()).err(),
        Some(KeyError::Unreadable)
    );
    slot.set_mode(MemoryMode::Working);
    assert_eq!(
        InstallationKey::load_or_create(slot.as_ref())
            .unwrap()
            .fingerprint(),
        key.fingerprint()
    );
}

#[test]
fn an_entry_that_is_not_a_key_is_left_as_it_is() {
    let slot = MemorySecret::new(MemoryMode::Working);
    slot.write(b"not a key").unwrap();
    assert_eq!(
        InstallationKey::load_or_create(slot.as_ref()).err(),
        Some(KeyError::Corrupt)
    );
    assert_eq!(slot.stored().as_deref(), Some(&b"not a key"[..]));
}

#[test]
fn signs_the_request_cases() {
    let path = concat!(
        env!("CARGO_MANIFEST_DIR"),
        "/../../../assets/pro/request-cases.json"
    );
    let table: serde_json::Value =
        serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap();
    let cases = table["cases"].as_array().unwrap();
    assert!(!cases.is_empty());
    let slot = MemorySecret::new(MemoryMode::Working);
    let key = InstallationKey::load_or_create(slot.as_ref()).unwrap();
    let spki = key.spki();
    let public = UnparsedPublicKey::new(&ECDSA_P256_SHA256_ASN1, &spki[26..]);
    for case in cases {
        let message = case["string_to_sign"].as_str().unwrap().as_bytes();
        assert_eq!(
            hex(&Sha256::digest(message)),
            case["string_to_sign_sha256"].as_str().unwrap()
        );
        let signature = key.sign(message).unwrap();
        assert_eq!(signature[0], 0x30, "ASN.1 DER: {}", case["name"]);
        public
            .verify(message, &signature)
            .expect("the signature verifies with the SPKI");
    }
}

#[test]
fn the_record_lives_in_its_own_entry_within_the_limit() {
    let slot = MemorySecret::new(MemoryMode::Working);
    let record = AccountRecord::new(slot.clone() as Arc<dyn SecretSlot>);
    assert_eq!(record.read(), Ok(None));
    record.write("{\"version\":1}").unwrap();
    assert_eq!(record.read(), Ok(Some("{\"version\":1}".to_owned())));
    assert_eq!(
        record.write(&"x".repeat(MAX_RECORD + 1)),
        Err(RecordError::TooLarge)
    );
    assert_eq!(
        record.read(),
        Ok(Some("{\"version\":1}".to_owned())),
        "a record too large changes nothing"
    );
    record.delete().unwrap();
    assert_eq!(slot.stored(), None);
    slot.set_mode(MemoryMode::Unavailable);
    assert_eq!(record.read(), Err(RecordError::NoStore));
}

fn hex(bytes: &[u8]) -> String {
    bytes.iter().map(|b| format!("{b:02x}")).collect()
}
