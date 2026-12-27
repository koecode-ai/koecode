//! The desktop's one definition of a loopback host: a host that names the computer it is used on, whatever its
//! textual form. The proxy decides on it, and the window's link rule (`isLoopbackHost` in TypeScript) is the same
//! definition. Both, and the other apps' (the Apple apps' `LoopbackHost`, Android's `Loopback`), are tested against
//! the common table of loopback URL cases (`assets/loopback/url-cases.json`), so they cannot drift apart.
//!
//! It reads the literal name only and never asks DNS: `localhost.evil.com` or `127.0.0.1.nip.io` are not loopback
//! here, whatever they resolve to.

use std::net::Ipv6Addr;

/// Whether `host` names this computer: `localhost` and its subdomains, any address of `127.0.0.0/8` in the forms a
/// browser reads (`127.0.0.2`, `127.1`, `0x7f.1`, `2130706433`), the unspecified addresses `0.0.0.0` and `::`, `::1`
/// and IPv4-mapped loopback (`::ffff:127.0.0.1`). Brackets, a trailing dot, an IPv6 zone and case do not matter.
pub fn is_loopback_host(host: &str) -> bool {
    let mut name = host.to_ascii_lowercase();
    if name.starts_with('[') && name.ends_with(']') && name.len() >= 2 {
        name = name[1..name.len() - 1].to_owned();
    }
    while name.ends_with('.') {
        name.pop();
    }
    if name.is_empty() {
        return false;
    }
    if name == "localhost" || name.ends_with(".localhost") {
        return true;
    }
    if name.contains(':') {
        return is_loopback_ipv6(&name);
    }
    ipv4_number(&name).is_some_and(is_loopback_ipv4)
}

fn is_loopback_ipv4(address: u32) -> bool {
    address >> 24 == 127 || address == 0
}

fn is_loopback_ipv6(host: &str) -> bool {
    // A zone (`::1%lo0`) does not change the address.
    let address = host.split('%').next().unwrap_or(host);
    let Ok(address) = address.parse::<Ipv6Addr>() else {
        return false;
    };
    if address.is_loopback() || address.is_unspecified() {
        return true;
    }
    address
        .to_ipv4_mapped()
        .is_some_and(|v4| is_loopback_ipv4(u32::from(v4)))
}

/// The address `inet_aton` (and a browser's URL parser) reads in `name`: one to four parts separated by dots, each
/// decimal, octal (a leading `0`) or hexadecimal (`0x`), the last one filling the bytes left. `None` when it is not
/// an address (a name with letters, an empty part, a part too large).
fn ipv4_number(name: &str) -> Option<u32> {
    let parts: Vec<&str> = name.split('.').collect();
    if parts.is_empty() || parts.len() > 4 {
        return None;
    }
    let mut numbers = Vec::with_capacity(parts.len());
    for part in &parts {
        numbers.push(ipv4_part(part)?);
    }
    let (last, leading) = numbers.split_last()?;
    if leading.iter().any(|n| *n > 255) {
        return None;
    }
    let free_bits = 8 * (4 - leading.len() as u32);
    if free_bits < 32 && *last >= 1u64 << free_bits {
        return None;
    }
    if *last > u64::from(u32::MAX) {
        return None;
    }
    let mut address: u64 = 0;
    for (i, n) in leading.iter().enumerate() {
        address |= n << (24 - 8 * i as u32);
    }
    Some((address | last) as u32)
}

fn ipv4_part(part: &str) -> Option<u64> {
    let (digits, radix) =
        if let Some(hex) = part.strip_prefix("0x").or_else(|| part.strip_prefix("0X")) {
            (hex, 16)
        } else if part.len() > 1 && part.starts_with('0') {
            (&part[1..], 8)
        } else {
            (part, 10)
        };
    if digits.is_empty() {
        // `0x` alone is 0, as `inet_aton` reads it; an empty part is not an address.
        return (radix == 16).then_some(0);
    }
    if digits.len() > 12 || !digits.chars().all(|c| c.is_digit(radix)) {
        return None;
    }
    u64::from_str_radix(digits, radix).ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The host forms a URL cannot carry; the URL cases every app shares are in `url_cases`.
    #[test]
    fn hosts_as_written() {
        for host in [
            "LocalHost",
            "a.b.localhost.",
            "127.0.0.1.",
            "0x7F000001",
            "0",
            "::1",
            "[::]",
            "[::ffff:7f00:2]",
            "::1%lo0",
            "[localhost]",
        ] {
            assert!(is_loopback_host(host), "{host}");
        }
        for host in [
            "",
            ".",
            "[]",
            "127.0.0.256",
            "localhost-evil.com",
            "[::ffff:192.168.1.10]",
            "1::1::1",
        ] {
            assert!(!is_loopback_host(host), "{host}");
        }
    }

    #[test]
    fn ipv4_forms() {
        assert_eq!(Some(0x7f00_0001), ipv4_number("127.0.0.1"));
        assert_eq!(Some(0x7f00_0001), ipv4_number("127.1"));
        assert_eq!(Some(0x7f00_0001), ipv4_number("0x7f.1"));
        assert_eq!(Some(0x7f00_0001), ipv4_number("2130706433"));
        assert_eq!(Some(0x7f00_0001), ipv4_number("0177.0.0.1"));
        assert_eq!(None, ipv4_number("127.0.0.256"));
        assert_eq!(None, ipv4_number("256.0.0.1"));
        assert_eq!(None, ipv4_number("1.2.3.4.5"));
        assert_eq!(None, ipv4_number("127..1"));
        assert_eq!(None, ipv4_number("evil"));
        assert_eq!(None, ipv4_number("4294967296"));
    }
}
