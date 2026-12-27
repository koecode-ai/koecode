//! The real system store (the keychain on macOS, Secret Service on Linux), with an entry of its own for this test and
//! never the app's. Ignored by default, since it needs a session with an unlocked store:
//! `cargo test -p koe-engines --test system_secret_test -- --ignored`.

use koe_engines::{SecretSlot, SystemSecret};

#[test]
#[ignore = "needs the session's secret store"]
fn the_system_store_keeps_reads_and_deletes_a_test_entry() {
    let secret = SystemSecret::new(
        format!("koecode-desktop-test-{}", std::process::id()),
        "client-identity",
    );
    assert_eq!(secret.read().unwrap(), None);
    secret.write(b"test secret").unwrap();
    assert_eq!(secret.read().unwrap().as_deref(), Some(&b"test secret"[..]));
    secret.delete().unwrap();
    assert_eq!(secret.read().unwrap(), None);
    secret.delete().unwrap();
}
