//! The client identity in the system's secret store, over the store's double ([`MemorySecret`]): never the user's
//! keychain or Secret Service.

use std::fs;
use std::path::Path;
use std::sync::Arc;

use base64::Engine as _;
use koe_connections::{ClientIdentity, ClientIdentityStore, FileIdentityStore, IdentityError};
use koe_engines::identity::{DEV_SERVICE, SERVICE};
use koe_engines::{
    IdentityState, IdentityStatus, IdentityStorage, KeyringIdentityStore, MemoryMode, MemorySecret,
    SecretSlot as _,
};

fn store(secret: &Arc<MemorySecret>, dir: &Path) -> KeyringIdentityStore {
    KeyringIdentityStore::new(secret.clone(), dir, "test-desktop")
}

fn spki(identity: &ClientIdentity) -> String {
    identity.spki_sha256().unwrap().to_hex()
}

/// Every file under `dir`, as bytes.
fn all_files(dir: &Path) -> Vec<(String, Vec<u8>)> {
    let mut out = Vec::new();
    for entry in fs::read_dir(dir).unwrap() {
        let path = entry.unwrap().path();
        if path.is_dir() {
            out.extend(all_files(&path));
        } else {
            out.push((path.display().to_string(), fs::read(&path).unwrap()));
        }
    }
    out
}

fn contains(haystack: &[u8], needle: &[u8]) -> bool {
    haystack.windows(needle.len()).any(|w| w == needle)
}

/// The key's bytes, its base64 and the PEM body are in no file of `dir`.
fn assert_key_in_no_file(identity: &ClientIdentity, dir: &Path) {
    let b64 = base64::engine::general_purpose::STANDARD.encode(&identity.private_key_pkcs8_der);
    for (path, bytes) in all_files(dir) {
        assert!(
            !contains(&bytes, &identity.private_key_pkcs8_der),
            "raw key in {path}"
        );
        assert!(!contains(&bytes, b64.as_bytes()), "base64 key in {path}");
        assert!(
            !contains(&bytes, &b64.as_bytes()[..48]),
            "PEM key in {path}"
        );
    }
}

#[cfg(unix)]
fn mode(path: &Path) -> u32 {
    use std::os::unix::fs::PermissionsExt as _;
    fs::metadata(path).unwrap().permissions().mode() & 0o777
}

#[test]
fn a_first_identity_is_made_in_the_secret_store_and_no_file_holds_its_key() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let store = store(&secret, dir.path());
    assert_eq!(
        store.status(),
        IdentityStatus {
            storage: IdentityStorage::Keyring,
            state: IdentityState::None
        }
    );
    assert!(!store.exists());

    let identity = store.get_or_create().unwrap();

    assert!(secret.stored().is_some());
    assert!(!store.old_file().exists());
    assert!(!store.fallback_file().exists());
    assert_key_in_no_file(&identity, dir.path());
    assert_eq!(
        store.status(),
        IdentityStatus {
            storage: IdentityStorage::Keyring,
            state: IdentityState::Ready
        }
    );
    // The same one afterwards, also from a new store over the same entry (the app's next run).
    assert_eq!(spki(&store.get_or_create().unwrap()), spki(&identity));
    assert_eq!(
        spki(&self::store(&secret, dir.path()).get_or_create().unwrap()),
        spki(&identity)
    );
}

#[test]
fn the_old_files_identity_moves_into_the_store_with_the_same_key_and_leaves_the_file() {
    let dir = tempfile::tempdir().unwrap();
    // The identity of the earlier version, in its 0600 file.
    let old = FileIdentityStore::in_dir(dir.path())
        .get_or_create()
        .unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let store = store(&secret, dir.path());
    assert!(store.old_file().exists());
    assert!(store.exists());

    let moved = store.get_or_create().unwrap();

    assert_eq!(moved.certificate_der, old.certificate_der);
    assert_eq!(moved.private_key_pkcs8_der, old.private_key_pkcs8_der);
    assert_eq!(spki(&moved), spki(&old));
    assert!(!store.old_file().exists());
    assert_key_in_no_file(&old, dir.path());
    // The next run reads it from the store.
    assert_eq!(
        spki(&self::store(&secret, dir.path()).get_or_create().unwrap()),
        spki(&old)
    );
}

#[test]
fn a_move_cut_short_finishes_on_the_next_run() {
    let dir = tempfile::tempdir().unwrap();
    let old = FileIdentityStore::in_dir(dir.path())
        .get_or_create()
        .unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let first = store(&secret, dir.path());
    first.get_or_create().unwrap();
    // The file is still there with the same identity, as if the removal had not happened.
    fs::write(first.old_file(), old.to_json().unwrap()).unwrap();

    let next = store(&secret, dir.path());
    let identity = next.get_or_create().unwrap();

    assert_eq!(spki(&identity), spki(&old));
    assert!(!next.old_file().exists());
}

#[cfg(unix)]
#[test]
fn without_a_store_the_identity_is_a_0600_file_in_a_0700_folder_and_the_status_says_so() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Unavailable);
    let store = store(&secret, dir.path());
    assert_eq!(
        store.status(),
        IdentityStatus {
            storage: IdentityStorage::File,
            state: IdentityState::None
        }
    );

    let identity = store.get_or_create().unwrap();

    let file = store.fallback_file();
    assert_eq!(mode(&file), 0o600);
    assert_eq!(mode(file.parent().unwrap()), 0o700);
    assert_eq!(
        store.status(),
        IdentityStatus {
            storage: IdentityStorage::File,
            state: IdentityState::Ready
        }
    );
    // Read back on the next run, the same identity.
    let again = self::store(&secret, dir.path());
    assert_eq!(
        again.status(),
        IdentityStatus {
            storage: IdentityStorage::File,
            state: IdentityState::Ready
        }
    );
    assert_eq!(spki(&again.get_or_create().unwrap()), spki(&identity));
}

#[cfg(unix)]
#[test]
fn without_a_store_the_old_file_becomes_the_fallback_with_the_same_identity() {
    let dir = tempfile::tempdir().unwrap();
    let old = FileIdentityStore::in_dir(dir.path())
        .get_or_create()
        .unwrap();
    let secret = MemorySecret::new(MemoryMode::Unavailable);
    let store = store(&secret, dir.path());

    let identity = store.get_or_create().unwrap();

    assert_eq!(spki(&identity), spki(&old));
    assert!(!store.old_file().exists());
    assert_eq!(mode(&store.fallback_file()), 0o600);
    assert_eq!(mode(store.fallback_file().parent().unwrap()), 0o700);
}

#[test]
fn a_store_that_shows_up_later_takes_the_fallback_files_identity() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Unavailable);
    let first = store(&secret, dir.path()).get_or_create().unwrap();
    secret.set_mode(MemoryMode::Working);

    let store = store(&secret, dir.path());
    let identity = store.get_or_create().unwrap();

    assert_eq!(spki(&identity), spki(&first));
    assert!(!store.fallback_file().exists());
    assert_key_in_no_file(&first, dir.path());
}

#[test]
fn an_unreadable_store_is_an_error_and_never_a_new_identity() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let original = store(&secret, dir.path()).get_or_create().unwrap();
    secret.set_mode(MemoryMode::Unreadable);
    let store = store(&secret, dir.path());

    assert_eq!(
        store.status(),
        IdentityStatus {
            storage: IdentityStorage::Keyring,
            state: IdentityState::Unreadable
        }
    );
    assert!(store.exists());
    for _ in 0..2 {
        assert!(store.get_or_create().is_err());
    }
    assert!(!store.old_file().exists());
    assert!(!store.fallback_file().exists());

    // When the store reads again (the user's retry), the same identity is back.
    secret.set_mode(MemoryMode::Working);
    assert_eq!(spki(&store.get_or_create().unwrap()), spki(&original));
}

/// On Linux the Secret Service may not have started yet, or not be there for one run.
#[test]
fn a_store_missing_for_one_run_never_replaces_the_identity_it_holds() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let original = store(&secret, dir.path()).get_or_create().unwrap();

    secret.set_mode(MemoryMode::Unavailable);
    let without = store(&secret, dir.path());
    assert!(without.get_or_create().is_err());
    assert_eq!(
        without.status(),
        IdentityStatus {
            storage: IdentityStorage::Keyring,
            state: IdentityState::Unreadable
        }
    );
    assert!(without.exists());
    assert!(without.delete().is_err(), "the store still holds it");
    assert!(!without.fallback_file().exists());

    secret.set_mode(MemoryMode::Working);
    assert_eq!(
        spki(&store(&secret, dir.path()).get_or_create().unwrap()),
        spki(&original)
    );
}

/// Another keyring, one reset, or the entry deleted by hand.
#[test]
fn an_entry_gone_from_the_store_is_an_error_until_it_is_back_or_the_user_asks_for_another() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let original = store(&secret, dir.path()).get_or_create().unwrap();
    let entry = secret.stored().unwrap();
    let lost = IdentityStatus {
        storage: IdentityStorage::Keyring,
        state: IdentityState::Lost,
    };

    secret.delete().unwrap();
    let without = store(&secret, dir.path());
    for _ in 0..2 {
        assert!(matches!(without.get_or_create(), Err(IdentityError::Lost)));
    }
    assert_eq!(without.status(), lost);
    assert!(without.exists());
    assert!(secret.stored().is_none(), "no other identity was made");

    // The entry is back: the engines know this computer again.
    secret.write(&entry).unwrap();
    assert_eq!(spki(&without.get_or_create().unwrap()), spki(&original));

    // It is not coming back, and the user asks for another.
    secret.delete().unwrap();
    let next = store(&secret, dir.path());
    next.replace_lost().unwrap();
    let other = next.get_or_create().unwrap();
    assert_ne!(spki(&other), spki(&original));
    assert_eq!(
        spki(&store(&secret, dir.path()).get_or_create().unwrap()),
        spki(&other)
    );
}

#[test]
fn only_a_lost_identity_is_replaced() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let original = store(&secret, dir.path()).get_or_create().unwrap();

    for mode in [MemoryMode::Unreadable, MemoryMode::Unavailable] {
        secret.set_mode(mode);
        assert!(store(&secret, dir.path()).replace_lost().is_err());
    }
    secret.set_mode(MemoryMode::Working);
    let store = store(&secret, dir.path());
    store.replace_lost().unwrap();
    assert_eq!(spki(&store.get_or_create().unwrap()), spki(&original));
}

/// An installation from before the mark gets it the first time its identity is read.
#[test]
fn an_identity_already_in_the_store_is_protected_once_read() {
    let made = tempfile::tempdir().unwrap();
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let original = store(&secret, made.path()).get_or_create().unwrap();
    assert_eq!(
        spki(&store(&secret, dir.path()).get_or_create().unwrap()),
        spki(&original)
    );

    secret.set_mode(MemoryMode::Unavailable);
    assert!(store(&secret, dir.path()).get_or_create().is_err());
}

/// The indented JSON of the files already on disk reads the same as the compact one of the store.
#[test]
fn an_indented_file_moves_into_the_store() {
    let dir = tempfile::tempdir().unwrap();
    let identity = ClientIdentity::generate("before").unwrap();
    let json: serde_json::Value = serde_json::from_slice(&identity.to_json().unwrap()).unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let store = store(&secret, dir.path());
    fs::write(store.old_file(), serde_json::to_vec_pretty(&json).unwrap()).unwrap();

    assert_eq!(spki(&store.get_or_create().unwrap()), spki(&identity));
}

#[test]
fn an_unreadable_store_does_not_move_the_old_file_either() {
    let dir = tempfile::tempdir().unwrap();
    let old = FileIdentityStore::in_dir(dir.path())
        .get_or_create()
        .unwrap();
    let secret = MemorySecret::new(MemoryMode::Unreadable);
    let store = store(&secret, dir.path());

    assert!(store.get_or_create().is_err());

    assert!(store.old_file().exists());
    assert!(!store.fallback_file().exists());
    secret.set_mode(MemoryMode::Working);
    assert_eq!(spki(&store.get_or_create().unwrap()), spki(&old));
}

#[test]
fn a_corrupt_entry_is_an_error_and_is_not_replaced() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    secret.write(b"not an identity").unwrap();
    let store = store(&secret, dir.path());

    assert!(store.get_or_create().is_err());

    assert_eq!(secret.stored().as_deref(), Some(&b"not an identity"[..]));
}

#[test]
fn delete_clears_the_store_and_the_files() {
    let dir = tempfile::tempdir().unwrap();
    let secret = MemorySecret::new(MemoryMode::Working);
    let store = store(&secret, dir.path());
    let first = store.get_or_create().unwrap();

    store.delete().unwrap();

    assert!(secret.stored().is_none());
    assert!(!store.exists());
    assert_ne!(spki(&store.get_or_create().unwrap()), spki(&first));
}

#[test]
fn the_installed_apps_entry_is_not_the_one_of_debug_builds() {
    assert_ne!(SERVICE, DEV_SERVICE);
    // Tests are debug builds: without the variable they would use the development entry, never the installed app's.
    if std::env::var_os(koe_engines::identity::SERVICE_ENV).is_none() {
        assert_eq!(koe_engines::identity::service_name(), DEV_SERVICE);
    }
}
