//! Translation of Android's `SpkiTest.kt` (each case keeps its name, in snake case),
//! plus the file store's own cases.

use std::sync::Arc;

use base64::Engine as _;
use koe_connections::identity::defaults;
use koe_connections::spki::{self, BadPinLength};
use koe_connections::{ClientIdentity, ClientIdentityStore, FileIdentityStore, Pin};

fn identity() -> ClientIdentity {
    ClientIdentity::generate("Pixel").unwrap()
}

#[test]
fn pins_are_read_as_hex_or_base64() {
    let pin = spki::sha256(&identity().certificate_der).unwrap();
    assert_eq!(32, pin.as_bytes().len());
    assert_eq!(Some(pin), Pin::parse(&pin.to_hex()));
    assert_eq!(Some(pin), Pin::parse(&pin.to_hex().to_uppercase()));
    assert_eq!(
        Some(pin),
        Pin::parse(&base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(pin.as_bytes()))
    );
    assert_eq!(
        Some(pin),
        Pin::parse(&base64::engine::general_purpose::STANDARD.encode(pin.as_bytes()))
    );
    assert_eq!(None, Pin::parse("q1w2e3r4t5y6u7i8o9p0"));
    assert_eq!(None, Pin::parse(""));
}

#[test]
fn the_short_fingerprint_is_the_first_eight_bytes() {
    let pin = spki::sha256(&identity().certificate_der).unwrap();
    let short = pin.short_fingerprint();
    assert_eq!(19, short.len());
    assert_eq!(
        hex::encode_upper(&pin.as_bytes()[..8]),
        short.replace(' ', "")
    );
}

#[test]
fn a_pin_has_32_bytes() {
    assert_eq!(Err(BadPinLength(16)), Pin::new(&[0u8; 16]));
    assert!(Pin::new(&[0u8; 32]).is_ok());
}

#[test]
fn the_software_identity_looks_like_the_keystore_one() {
    let identity = identity();
    let (_, cert) = x509_parser::parse_x509_certificate(&identity.certificate_der).unwrap();
    assert_eq!(
        format!("CN={}", defaults::common_name("Pixel")),
        cert.subject().to_string()
    );
    assert_eq!(cert.subject(), cert.issuer());
    // id-ecPublicKey with the P-256 curve.
    let spki = &cert.tbs_certificate.subject_pki;
    assert_eq!("1.2.840.10045.2.1", spki.algorithm.algorithm.to_id_string());
    let curve = spki
        .algorithm
        .parameters
        .as_ref()
        .and_then(|p| p.as_oid().ok())
        .map(|o| o.to_id_string());
    assert_eq!(Some("1.2.840.10045.3.1.7".to_owned()), curve);
    let validity = cert.validity();
    let days = (validity.not_after.timestamp() - validity.not_before.timestamp()) / 86_400;
    assert!(
        (defaults::VALIDITY_DAYS - 1..=defaults::VALIDITY_DAYS + 1).contains(&days),
        "{days} days"
    );
}

#[test]
fn the_identity_store_keeps_one_identity() {
    let dir = tempfile::tempdir().unwrap();
    let store = FileIdentityStore::in_dir(dir.path());
    assert!(!store.exists());
    let first = store.get_or_create().unwrap();
    assert!(Arc::ptr_eq(&first, &store.get_or_create().unwrap()));
    assert!(store.exists());
    // Another store on the same file reads the same identity: it is never regenerated.
    let again = FileIdentityStore::in_dir(dir.path())
        .get_or_create()
        .unwrap();
    assert_eq!(first.certificate_der, again.certificate_der);
    assert_eq!(first.private_key_pkcs8_der, again.private_key_pkcs8_der);
}

#[cfg(unix)]
#[test]
fn the_identity_file_is_only_the_users() {
    use std::os::unix::fs::PermissionsExt as _;
    let dir = tempfile::tempdir().unwrap();
    let store = FileIdentityStore::in_dir(&dir.path().join("data"));
    store.get_or_create().unwrap();
    let mode = std::fs::metadata(store.path())
        .unwrap()
        .permissions()
        .mode();
    assert_eq!(0o600, mode & 0o777);
    assert!(!store.path().with_extension("json.part").exists());
}

#[test]
fn a_deleted_identity_is_created_anew() {
    let dir = tempfile::tempdir().unwrap();
    let store = FileIdentityStore::in_dir(dir.path());
    let first = store.get_or_create().unwrap();
    store.delete().unwrap();
    assert!(!store.exists());
    let second = store.get_or_create().unwrap();
    assert_ne!(first.certificate_der, second.certificate_der);
}

#[test]
fn a_corrupt_identity_file_is_an_error_not_a_new_identity() {
    let dir = tempfile::tempdir().unwrap();
    let store = FileIdentityStore::in_dir(dir.path());
    std::fs::write(store.path(), b"{}").unwrap();
    assert!(store.get_or_create().is_err());
    assert_eq!(b"{}".to_vec(), std::fs::read(store.path()).unwrap());
}

#[test]
fn the_pin_matches_only_its_certificate() {
    let a = identity();
    let b = identity();
    let pin = a.spki_sha256().unwrap();
    assert!(pin.matches(&a.certificate_der));
    assert!(!pin.matches(&b.certificate_der));
    assert!(!pin.matches(b"not a certificate"));
}
