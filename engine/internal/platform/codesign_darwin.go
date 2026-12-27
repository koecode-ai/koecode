// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package platform

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <stdlib.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <bsm/libbsm.h>
#include <Security/Security.h>

static int koe_peer_token(int fd, audit_token_t *tok) {
	socklen_t len = sizeof(*tok);
	return getsockopt(fd, SOL_LOCAL, LOCAL_PEERTOKEN, tok, &len);
}

// koe_check returns 1 when the process named by tok satisfies the code
// requirement req, 0 when it does not, and -1 when it could not be checked.
static int koe_check(const audit_token_t *tok, const char *req) {
	CFDataRef data = CFDataCreate(NULL, (const UInt8 *)tok, sizeof(*tok));
	if (data == NULL) return -1;
	CFStringRef key = kSecGuestAttributeAudit;
	CFDictionaryRef attrs = CFDictionaryCreate(NULL, (const void **)&key, (const void **)&data, 1,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFRelease(data);
	if (attrs == NULL) return -1;
	SecCodeRef code = NULL;
	OSStatus st = SecCodeCopyGuestWithAttributes(NULL, attrs, kSecCSDefaultFlags, &code);
	CFRelease(attrs);
	if (st != errSecSuccess || code == NULL) return -1;

	CFStringRef reqStr = CFStringCreateWithCString(NULL, req, kCFStringEncodingUTF8);
	SecRequirementRef requirement = NULL;
	st = SecRequirementCreateWithString(reqStr, kSecCSDefaultFlags, &requirement);
	CFRelease(reqStr);
	if (st != errSecSuccess) { CFRelease(code); return -1; }

	st = SecCodeCheckValidity(code, kSecCSDefaultFlags, requirement);
	CFRelease(requirement);
	CFRelease(code);
	return st == errSecSuccess ? 1 : 0;
}
*/
import "C"

import "unsafe"

// macAppReleaseRequirement is the code requirement of the KoeCode Mac app.
// From 2.2 it is ai.koecode.mac, signed by Think Big Labs (QS9964F28L); up
// to 2.1 it was ai.koecode.macos, signed by H6EV559C4N, which stays accepted
// while users update from those versions.
const macAppReleaseRequirement = `anchor apple generic and (` +
	`(certificate leaf[subject.OU] = "QS9964F28L" and identifier "ai.koecode.mac") or ` +
	`(certificate leaf[subject.OU] = "H6EV559C4N" and identifier "ai.koecode.macos"))`

// MacAppRequirement is the requirement a local client must satisfy to be the
// Mac app (mac_app): the release one, plus the app's test host in a build
// with the koecode_testapp tag (testapp_on.go). In the requirement language
// `and` binds tighter than `or`, so the test host's clauses stand alone.
const MacAppRequirement = macAppReleaseRequirement + testHostRequirement

func peerAuditToken(fd int) (AuditToken, bool) {
	var tok C.audit_token_t
	if C.koe_peer_token(C.int(fd), &tok) != 0 {
		return AuditToken{}, false
	}
	var out AuditToken
	for i := range out {
		out[i] = uint32(tok.val[i])
	}
	return out, true
}

// CodeSigningRole is RoleMacApp when the peer's audit token names a process
// signed as the KoeCode Mac app, and RoleCLI otherwise (no token, unsigned,
// or another signature).
func CodeSigningRole(cred PeerCred) PeerRole {
	if cred.AuditToken != nil && satisfiesRequirement(*cred.AuditToken, MacAppRequirement) == 1 {
		return RoleMacApp
	}
	return RoleCLI
}

// satisfiesRequirement checks the process named by tok against a code
// requirement: 1 yes, 0 no, -1 could not check (the process is gone, or the
// requirement does not parse).
func satisfiesRequirement(tok AuditToken, requirement string) int {
	var ctok C.audit_token_t
	for i := range tok {
		ctok.val[i] = C.uint(tok[i])
	}
	creq := C.CString(requirement)
	defer C.free(unsafe.Pointer(creq))
	return int(C.koe_check(&ctok, creq))
}
