//! The theme the interface sends, as the plugin reads it.

#[test]
fn the_theme_reads_as_the_interface_sends_it() {
    use koe_organization::AppTheme;
    for (text, theme) in [
        ("\"system\"", AppTheme::System),
        ("\"light\"", AppTheme::Light),
        ("\"dark\"", AppTheme::Dark),
    ] {
        assert_eq!(serde_json::from_str::<AppTheme>(text).unwrap(), theme);
    }
    assert!(serde_json::from_str::<AppTheme>("\"sepia\"").is_err());
}
